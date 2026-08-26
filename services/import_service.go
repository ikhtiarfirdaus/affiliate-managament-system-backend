package services

import (
	"broodis-affiliate-analytics-system/models"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ImportService struct {
	db *gorm.DB
}

type ImportConfig struct {
	Type            string   `json:"type"`
	AcceptedSheets  []string `json:"accepted_sheets"`
	RequiredHeaders []string `json:"required_headers"`
	OptionalHeaders []string `json:"optional_headers"`
}

type importPayload struct {
	orders      []models.Order
	lives       []models.Live
	videos      []models.Video
	affiliates  map[string]models.Affiliate
	products    map[string]models.Product
	logs        []models.ImportLog
	totalRows   int
	successRows int
	failedRows  int
	skippedRows int
}

type rowError struct {
	message string
	rawKey  string
}

type HeaderDirectoryResponse struct {
	TargetField string   `json:"target_field"`
	Aliases     []string `json:"aliases"`
}

var videoIDPattern = regexp.MustCompile(`/video/([0-9]+)`)
var summaryMutex sync.Mutex

const (
	orderBatchSize     = 500
	liveBatchSize      = 200
	videoBatchSize     = 200
	importLogBatchSize = 200
)

func NewImportService(db *gorm.DB) *ImportService {
	return &ImportService{db: db}
}

func (s *ImportService) StartImportBackground(userID uint, fileName string, importType string, marketplace string, data []byte) (models.Import, error) {
	importType = normalizeImportType(importType)
	now := time.Now().UTC()
	importRecord := models.Import{
		Type:      importType,
		FileName:  fileName,
		FileHash:  hashBytes(data),
		Status:    models.ImportStatusProcessing,
		UserID:    userID,
		StartedAt: now,
	}

	ctx := context.Background()

	if err := s.db.WithContext(ctx).Create(&importRecord).Error; err != nil {
		return models.Import{}, err
	}

	go s.processImportWorker(ctx, importRecord, importType, marketplace, data)

	return importRecord, nil
}

func (s *ImportService) processImportWorker(ctx context.Context, importRecord models.Import, importType string, marketplace string, data []byte) {
	payload := newPayload()
	var parseErr error

	dict := s.LoadHeaderDirectory(ctx)

	// [FIX BUG TRANSAKSI]: Buka transaksi SEBELUM parsing dimulai, bukan sesudahnya.
	// parseWorkbook -> parseVideos butuh melakukan UPDATE langsung ke video yang
	// sudah ada (merge metrik tertinggi). Kalau itu jalan di luar transaksi (pakai
	// s.db langsung), lalu tahap simpan orders/lives gagal & di-rollback, video yang
	// sudah ke-update duluan TIDAK ikut rollback -> data jadi tidak konsisten.
	tx := s.db.WithContext(ctx).Begin()
	if tx.Error != nil {
		s.failImport(ctx, importRecord, tx.Error)
		return
	}

	if strings.HasSuffix(strings.ToLower(importRecord.FileName), ".csv") {
		reader := csv.NewReader(bytes.NewReader(data))
		reader.LazyQuotes = true

		// [FIX MEMORY BOMB]: 1. Baca baris pertama secara stream sebagai Header
		headerRow, err := reader.Read()
		if err != nil {
			tx.Rollback()
			s.failImport(ctx, importRecord, fmt.Errorf("file CSV kosong atau gagal dibaca: %w", err))
			return
		}

		headers := headerIndex(headerRow)
		sheetType := classifySheet("orders", headers, importType)

		if sheetType != models.ImportTypeOrders {
			tx.Rollback()
			s.failImport(ctx, importRecord, errors.New("tidak ada sheet yang cocok dengan tipe import dan header yang diharapkan"))
			return
		}

		// 2. Siapkan keranjang (batch). Kita taruh headerRow di index 0
		// karena fungsi parseOrders lu nge-skip index 0 (mulai loop dari i := 1)
		batch := [][]string{headerRow}
		const chunkSize = 1000 // Proses per 1000 baris biar RAM selalu aman

		// 3. Looping streaming: baca baris per baris sampai habis (EOF)
		for {
			row, err := reader.Read()
			if err == io.EOF {
				break // Selesai baca seluruh file
			}
			if err != nil {
				// Baris korup tetap dicatat sebagai gagal, bukan hilang diam-diam
				payload.totalRows++
				payload.failedRows++
				payload.logs = append(payload.logs, importLog(importRecord.ID, "orders", 0, models.LogLevelError, "baris CSV gagal dibaca (korup): "+err.Error(), ""))
				continue
			}

			batch = append(batch, row)

			// 4. Kalau keranjang udah lebih dari 1000 baris, lempar ke parseOrders, lalu RESET!
			if len(batch) > chunkSize {
				payload.merge(parseOrders("orders", batch, headers, importRecord.ID, marketplace, dict))
				batch = [][]string{headerRow} // Kosongin keranjang, sisakan headernya aja
			}
		}

		// 5. Jangan lupa proses sisa baris terakhir yang jumlahnya nggak genap 1000
		if len(batch) > 1 {
			payload.merge(parseOrders("orders", batch, headers, importRecord.ID, marketplace, dict))
		}

	} else {
		workbook, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			tx.Rollback()
			s.failImport(ctx, importRecord, fmt.Errorf("file Excel tidak bisa dibaca: %w", err))
			return
		}
		defer workbook.Close()

		payload, parseErr = s.parseWorkbook(tx, workbook, importRecord.ID, importType, marketplace, dict)
		if parseErr != nil {
			tx.Rollback()
			s.failImport(ctx, importRecord, parseErr)
			return
		}
	}

	if err := saveImportPayload(tx, payload); err != nil {
		tx.Rollback()
		s.failImport(ctx, importRecord, err)
		return
	}

	if err := tx.Commit().Error; err != nil {
		s.failImport(ctx, importRecord, err)
		return
	}

	// --- EKSEKUSI REKAP OTOMATIS (SUMMARY) ---
	if err := s.GenerateAffiliateSummaries(ctx); err != nil {
		// Log error di database, tapi tidak menggagalkan status import secara keseluruhan
		if importRecord.ErrorMessage != "" {
			importRecord.ErrorMessage += " | "
		}
		importRecord.ErrorMessage += "Gagal generate summary: " + err.Error()
	}
	// -----------------------------------------

	finished := time.Now().UTC()
	importRecord.TotalRows = payload.totalRows
	importRecord.SuccessRows = payload.successRows
	importRecord.FailedRows = payload.failedRows
	importRecord.FinishedAt = &finished
	importRecord.Status = models.ImportStatusSuccess

	if payload.failedRows > 0 {
		importRecord.Status = models.ImportStatusPartial
	}
	// [FIX STATUS]: "Failed" seharusnya cuma dipicu kalau BENERAN tidak ada baris
	// yang berhasil diproses secara valid sama sekali. skippedRows dihitung sebagai
	// hasil yang valid (mis. import video analys: GMV sama/lebih kecil dari data
	// performance -> memang harus di-skip, bukan error), jadi successRows == 0 saja
	// TIDAK cukup untuk nge-flag Failed selama ada baris yang di-skip secara valid.
	if payload.totalRows > 0 && payload.successRows == 0 && payload.skippedRows == 0 {
		importRecord.Status = models.ImportStatusFailed
		importRecord.ErrorMessage = "tidak ada baris yang berhasil diimport"
	}

	_ = s.db.WithContext(ctx).Save(&importRecord).Error
}

// --- FUNGSI BARU: Generate Rekap Harian Affiliate ---
func (s *ImportService) GenerateAffiliateSummaries(ctx context.Context) error {

	summaryMutex.Lock()
	defer summaryMutex.Unlock()
	// 1. Rekap Data Orders
	queryOrders := `
		INSERT INTO affiliate_order_summaries (summary_date, username, marketplace, total_gmv, total_orders, total_refund, total_product_sold, total_commission, updated_at)
		SELECT 
			DATE(date_report) as summary_date,
			creator_username as username,
			marketplace,
			COALESCE(SUM(actual_purchase_value), 0) as total_gmv,
			COUNT(DISTINCT order_id) as total_orders,
			COALESCE(SUM(CASE WHEN marketplace = 'Shopee' THEN return_value WHEN refund_full = 1 THEN payment_amount ELSE return_value END), 0) as total_refund,
			COALESCE(SUM(quantity), 0) as total_product_sold,
			COALESCE(SUM(actual_commission_payment), 0) as total_commission,
			NOW()
		FROM orders 
		WHERE creator_username <> '' AND date_report IS NOT NULL
		GROUP BY DATE(date_report), creator_username, marketplace
		ON DUPLICATE KEY UPDATE 
			total_gmv = VALUES(total_gmv),
			total_orders = VALUES(total_orders),
			total_refund = VALUES(total_refund),
			total_product_sold = VALUES(total_product_sold),
			total_commission = VALUES(total_commission),
			updated_at = NOW();
	`
	if err := s.db.WithContext(ctx).Exec(queryOrders).Error; err != nil {
		return fmt.Errorf("gagal rekap order: %w", err)
	}

	// 2. Rekap Data Videos
	queryVideos := `
		INSERT INTO affiliate_video_summaries (summary_date, username, marketplace, total_videos, total_views, total_gmv_video, total_commission_video, updated_at)
		SELECT 
			DATE(date_report) as summary_date, -- <--- UBAH DI SINI
			creator_username as username,
			'TikTok' as marketplace, 
			COUNT(DISTINCT COALESCE(NULLIF(video_id, ''), video_link)) as total_videos,
			COALESCE(SUM(impressions), 0) as total_views,
			COALESCE(SUM(gmv), 0) as total_gmv_video,
			COALESCE(SUM(estimated_commission), 0) as total_commission_video,
			NOW()
		FROM videos
		WHERE creator_username <> '' AND date_report IS NOT NULL -- <--- UBAH DI SINI JUGA
		GROUP BY DATE(date_report), creator_username -- <--- DAN UBAH DI SINI
		ON DUPLICATE KEY UPDATE 
			total_videos = VALUES(total_videos),
			total_views = VALUES(total_views),
			total_gmv_video = VALUES(total_gmv_video),
			total_commission_video = VALUES(total_commission_video),
			updated_at = NOW();
	`
	if err := s.db.WithContext(ctx).Exec(queryVideos).Error; err != nil {
		return fmt.Errorf("gagal rekap video: %w", err)
	}

	return nil
}

// ----------------------------------------------------

func (s *ImportService) List(ctx context.Context, limit int) ([]models.Import, error) {
	var imports []models.Import
	err := s.db.WithContext(ctx).
		Preload("User").
		Order("created_at DESC").
		Limit(limit).
		Find(&imports).Error
	return imports, err
}

func (s *ImportService) Detail(ctx context.Context, id uint) (models.Import, []models.ImportLog, error) {
	var item models.Import
	if err := s.db.WithContext(ctx).Preload("User").First(&item, id).Error; err != nil {
		return models.Import{}, nil, err
	}
	var logs []models.ImportLog
	err := s.db.WithContext(ctx).
		Where("import_id = ?", id).
		Order("id ASC").
		Limit(500).
		Find(&logs).Error
	return item, logs, err
}

func (s *ImportService) ExpectedConfigs() []ImportConfig {
	return []ImportConfig{
		{
			Type:            models.ImportTypeOrders,
			AcceptedSheets:  []string{"tiktok_orders", "orders"},
			RequiredHeaders: requiredOrderHeaders(),
			OptionalHeaders: optionalOrderHeaders(),
		},
		{
			Type:            models.ImportTypeLive,
			AcceptedSheets:  []string{"tiktok_live", "live"},
			RequiredHeaders: requiredLiveHeaders(),
			OptionalHeaders: optionalLiveHeaders(),
		},
		{
			Type:            models.ImportTypeVideo,
			AcceptedSheets:  []string{"tiktok_video", "video", "video_a", "video_b"},
			RequiredHeaders: requiredVideoHeaders(),
			OptionalHeaders: optionalVideoHeaders(),
		},
	}
}

func (s *ImportService) failImport(ctx context.Context, importRecord models.Import, err error) (models.Import, error) {
	finished := time.Now().UTC()
	importRecord.Status = models.ImportStatusFailed
	importRecord.ErrorMessage = err.Error()
	importRecord.FinishedAt = &finished
	_ = s.db.WithContext(ctx).Save(&importRecord).Error
	return importRecord, err
}

func (s *ImportService) parseWorkbook(tx *gorm.DB, workbook *excelize.File, importID uint, requestedType string, marketplace string, dict map[string][]string) (importPayload, error) {
	payload := newPayload()
	matchedSheets := 0

	for _, sheet := range workbook.GetSheetList() {
		rows, err := workbook.GetRows(sheet)
		if err != nil {
			payload.logs = append(payload.logs, importLog(importID, sheet, 0, models.LogLevelError, err.Error(), ""))
			continue
		}
		if len(rows) == 0 {
			continue
		}

		headers, headerRowIdx, sheetType := findHeaderRow(sheet, rows, requestedType)
		if sheetType == "" {
			continue
		}
		matchedSheets++

		switch sheetType {
		case models.ImportTypeOrders:
			payload.merge(parseOrders(sheet, rows, headers, importID, marketplace, dict))
		case models.ImportTypeLive:
			payload.merge(parseLives(sheet, rows, headers, importID))
		case models.ImportTypeVideo:
			payload.merge(parseVideos(tx, sheet, rows, headers, headerRowIdx, importID, requestedType, dict))
		}
	}

	if matchedSheets == 0 {
		return payload, errors.New("tidak ada sheet yang cocok dengan tipe import dan header yang diharapkan")
	}
	return payload, nil
}

func (p *importPayload) merge(other importPayload) {
	if p.affiliates == nil {
		p.affiliates = make(map[string]models.Affiliate)
	}
	if p.products == nil {
		p.products = make(map[string]models.Product)
	}

	p.orders = append(p.orders, other.orders...)
	p.lives = append(p.lives, other.lives...)
	p.videos = append(p.videos, other.videos...)
	p.logs = append(p.logs, other.logs...)
	p.totalRows += other.totalRows
	p.successRows += other.successRows
	p.failedRows += other.failedRows
	p.skippedRows += other.skippedRows

	for key, value := range other.affiliates {
		p.affiliates[key] = value
	}
	for key, value := range other.products {
		p.products[key] = value
	}
}

func saveImportPayload(tx *gorm.DB, payload importPayload) error {
	affiliates := mapValues(payload.affiliates)
	products := mapValues(payload.products)

	if len(affiliates) > 0 {
		if err := saveAffiliates(tx, affiliates); err != nil {
			return fmt.Errorf("simpan master affiliate: %w", err)
		}
	}
	if len(products) > 0 {
		if err := saveProducts(tx, products); err != nil {
			return fmt.Errorf("simpan master product: %w", err)
		}
	}

	// [FIX BUG NO 2]: Hapus logika Delete by Date Range.
	// Langsung gunakan klausa Upsert (OnConflict) berdasarkan order_id.
	if len(payload.orders) > 0 {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "order_id"}, {Name: "product_id"}, {Name: "sku_id"}},
			UpdateAll: true,
		}).CreateInBatches(&payload.orders, orderBatchSize).Error; err != nil {
			return fmt.Errorf("simpan orders: %w", err)
		}
	}

	if len(payload.lives) > 0 {
		// Biar Live juga aman dari duplikat, kita tambahkan Upsert berdasarkan live_id
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "live_id"}},
			UpdateAll: true,
		}).CreateInBatches(&payload.lives, liveBatchSize).Error; err != nil {
			return fmt.Errorf("simpan live: %w", err)
		}
	}

	if len(payload.videos) > 0 {
		// [PERBAIKAN UTAMA]: Tambahkan OnConflict Upsert berdasarkan video_id agar aman dari duplikat
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "video_id"}},
			UpdateAll: true,
		}).CreateInBatches(&payload.videos, videoBatchSize).Error; err != nil {
			return fmt.Errorf("simpan video: %w", err)
		}
	}

	if len(payload.logs) > 0 {
		if err := tx.CreateInBatches(&payload.logs, importLogBatchSize).Error; err != nil {
			return fmt.Errorf("simpan import logs: %w", err)
		}
	}

	return nil
}

// UPDATE DI SINI: Diganti jadi format MySQL INSERT IGNORE biar bersih
func saveAffiliates(tx *gorm.DB, affiliates []models.Affiliate) error {
	for _, affiliate := range affiliates {
		username := strings.TrimSpace(affiliate.Username)
		if username == "" {
			continue
		}
		displayName := strings.TrimSpace(affiliate.DisplayName)
		if displayName == "" {
			displayName = username
		}
		marketplace := strings.TrimSpace(affiliate.Marketplace)
		if marketplace == "" {
			marketplace = "Shopee"
		}

		affObj := models.Affiliate{
			Username:    username,
			Marketplace: marketplace,
			DisplayName: displayName,
		}

		// Gunakan OnConflict berdasarkan unique index uk_username_marketplace / idx_username_marketplace
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "username"}, {Name: "marketplace"}},
			DoUpdates: clause.Assignments(map[string]any{
				"display_name": displayName,
				"updated_at":   gorm.Expr("UTC_TIMESTAMP()"),
			}),
		}).Create(&affObj).Error; err != nil {
			return err
		}
	}
	return nil
}

// UPDATE DI SINI: Diganti jadi format MySQL INSERT IGNORE biar bersih
func saveProducts(tx *gorm.DB, products []models.Product) error {
	for _, product := range products {
		productID := strings.TrimSpace(product.ProductID)
		if productID == "" {
			continue
		}
		if err := tx.Exec(`
			INSERT IGNORE INTO products (product_id, name, created_at, updated_at)
			VALUES (?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())
		`, productID, product.Name).Error; err != nil {
			return err
		}
	}
	return nil
}

func parseOrders(sheet string, rows [][]string, headers map[string]int, importID uint, marketplace string, dict map[string][]string) importPayload {
	payload := newPayload()

	// 1. Definisikan field wajib standar beserta fallback-nya
	requiredFields := map[string][]string{
		"order_id":       {"ID Pesanan", "Kode Pesanan", "Nomor Transaksi"},
		"product_id":     {"ID Produk", "Kode Produk", "Product ID"},
		"product_name":   {"Produk", "Nama Produk", "Item Name", "Nama Barang"},
		"payment_amount": {"Payment Amount", "Nilai Pembelian(Rp)", "Subtotal"},
		"quantity":       {"Kuantitas", "Jumlah", "Qty"},
		"creator_name":   {"Nama pengguna kreator", "Username Affiliate", "Nama Affiliate"},
	}

	var missing []string

	// 2. Validasi yang lebih luwes: Cek di map headers langsung
	for fieldKey, defaultAliases := range requiredFields {
		aliases, exists := dict[fieldKey]
		if !exists || len(aliases) == 0 {
			aliases = defaultAliases
		}

		found := false

		// Cek apakah key (seperti "quantity" atau "product_name") ada di map hasil headerIndex
		if _, ok := headers[fieldKey]; ok {
			found = true
		} else {
			// Kalau key-nya ngga ada, baru kita cari pakai alias
			for _, alias := range aliases {
				if _, ok := headers[normalizeHeader(alias)]; ok {
					found = true
					break
				}
			}
		}

		if !found {
			missing = append(missing, fieldKey)
		}
	}

	// 3. Jika ada header wajib yang tidak ditemukan, catat log error
	if len(missing) > 0 {
		payload.logs = append(payload.logs, importLog(importID, sheet, 1, models.LogLevelError, "header orders kurang atau tidak dikenali kamus: "+strings.Join(missing, ", "), ""))
		payload.failedRows = max(0, len(rows)-1)
		payload.totalRows = payload.failedRows
		return payload
	}

	// ... (sisa kode di bawahnya biarkan sama persis seperti file lu sebelumnya)
	for i := 1; i < len(rows); i++ {
		rowNumber := i + 1
		row := rows[i]
		if isEmptyRow(row) {
			continue
		}
		payload.totalRows++
		order, rowErr := mapOrderRow(row, headers, importID, marketplace, dict)
		if rowErr != nil {
			payload.failedRows++
			payload.logs = append(payload.logs, importLog(importID, sheet, rowNumber, models.LogLevelError, rowErr.message, rowErr.rawKey))
			continue
		}
		payload.successRows++
		payload.orders = append(payload.orders, order)

		if order.CreatorUsername != "" {
			affKey := order.CreatorUsername + "_" + order.Marketplace
			payload.affiliates[affKey] = models.Affiliate{
				Username:    order.CreatorUsername,
				Marketplace: order.Marketplace,
				DisplayName: order.CreatorUsername,
			}
		}
		if order.ProductID != "" {
			payload.products[order.ProductID] = models.Product{ProductID: order.ProductID, SKUID: order.SKUID, Name: order.ProductName}
		}
	}
	return payload
}

// Helper kecil untuk mengambil semua key yang sudah dinormalisasi dari headers map
func normalizeKeys(headers map[string]int) []string {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, normalizeHeader(k))
	}
	return keys
}

func parseLives(sheet string, rows [][]string, headers map[string]int, importID uint) importPayload {
	payload := newPayload()
	if missing := missingHeaders(headers, requiredLiveHeaders()); len(missing) > 0 {
		payload.logs = append(payload.logs, importLog(importID, sheet, 1, models.LogLevelError, "header live kurang: "+strings.Join(missing, ", "), ""))
		payload.failedRows = max(0, len(rows)-1)
		payload.totalRows = payload.failedRows
		return payload
	}

	for i := 1; i < len(rows); i++ {
		rowNumber := i + 1
		row := rows[i]
		if isEmptyRow(row) {
			continue
		}
		payload.totalRows++
		live, rowErr := mapLiveRow(row, headers, importID)
		if rowErr != nil {
			payload.failedRows++
			payload.logs = append(payload.logs, importLog(importID, sheet, rowNumber, models.LogLevelError, rowErr.message, rowErr.rawKey))
			continue
		}
		payload.successRows++
		payload.lives = append(payload.lives, live)
		if live.CreatorName != "" {
			payload.affiliates[live.CreatorName] = models.Affiliate{Username: live.CreatorName}
		}
	}
	return payload
}

func parseVideos(db *gorm.DB, sheet string, rows [][]string, headers map[string]int, headerRowIdx int, importID uint, requestedType string, dict map[string][]string) importPayload {
	payload := newPayload()
	if missing := missingVideoHeaders(headers); len(missing) > 0 {
		payload.logs = append(payload.logs, importLog(importID, sheet, 1, models.LogLevelError, "header video kurang: "+strings.Join(missing, ", "), ""))
		payload.failedRows = max(0, len(rows)-1)
		payload.totalRows = payload.failedRows
		return payload
	}

	type parsedRow struct {
		video     models.Video
		rowNumber int
	}
	var parsedList []parsedRow
	var videoIDs []string
	var tempLogs []models.ImportLog

	for i := headerRowIdx + 1; i < len(rows); i++ {
		rowNumber := i + 1
		row := rows[i]
		if isEmptyRow(row) {
			continue
		}

		payload.totalRows++

		videoIDRaw := valueAny(row, headers, "ID Video", "Video ID", "Video Id", "ID Konten", "Content ID", "Item ID", "Video link")

		if strings.Contains(videoIDRaw, "tiktok.com") {
			parts := strings.Split(videoIDRaw, "/")
			if len(parts) > 0 {
				videoIDRaw = parts[len(parts)-1]
				if idx := strings.Index(videoIDRaw, "?"); idx != -1 {
					videoIDRaw = videoIDRaw[:idx]
				}
			}
		}

		if videoIDRaw == "" || strings.EqualFold(videoIDRaw, "nan") || videoIDRaw == "--" || len(videoIDRaw) > 50 {
			payload.failedRows++
			tempLogs = append(tempLogs, importLog(importID, sheet, rowNumber, models.LogLevelWarn, "Gagal membaca ID Video atau Tautan Kosong/Invalid", ""))
			continue
		}

		video, rowErr := mapVideoRow(row, headers, importID, requestedType, dict)
		if rowErr != nil {
			level := models.LogLevelError
			if rowErr.message == "Video link atau Video ID kosong" {
				level = models.LogLevelWarn
			}
			payload.failedRows++
			tempLogs = append(tempLogs, importLog(importID, sheet, rowNumber, level, rowErr.message, rowErr.rawKey))
			continue
		}

		if video.VideoID == "" {
			video.VideoID = videoIDRaw
		}

		parsedList = append(parsedList, parsedRow{video: video, rowNumber: rowNumber})
		if video.VideoID != "" {
			videoIDs = append(videoIDs, video.VideoID)
		}
	}
	payload.logs = append(payload.logs, tempLogs...)

	existingMap := make(map[string]models.Video)
	if len(videoIDs) > 0 {
		var existingVideos []models.Video
		if err := db.Where("video_id IN ?", videoIDs).Find(&existingVideos).Error; err == nil {
			for _, ev := range existingVideos {
				existingMap[ev.VideoID] = ev
			}
		}
	}

	// requestedType == ImportTypeVideoA berarti ini file "video analyst" (backup):
	// hanya boleh UPDATE GMV video yang sudah ada, tidak boleh insert video baru.
	// requestedType == ImportTypeVideo (default/performance/utama): boleh insert video baru.
	// requestedType == ImportTypeVideoA berarti ini file "video analyst" (backup):
	isAnalystImport := requestedType == models.ImportTypeVideoA

	payloadVideosMap := make(map[string]models.Video)

	for _, item := range parsedList {
		video := item.video
		rowNumber := item.rowNumber

		existingDB, existsInDB := existingMap[video.VideoID]
		inPayload, existsInPayload := payloadVideosMap[video.VideoID]

		if existsInDB || existsInPayload {
			baseData := existingDB
			if existsInPayload {
				baseData = inPayload
			}

			// [LOGIKA UTAMA]: cukup bandingkan GMV.
			if video.GMV > baseData.GMV {
				if existsInDB {
					result := db.Model(&models.Video{}).
						Where("video_id = ?", video.VideoID).
						Update("gmv", video.GMV)
					if result.Error != nil {
						payload.failedRows++
						payload.logs = append(payload.logs, importLog(
							importID, sheet, rowNumber, models.LogLevelError,
							fmt.Sprintf("Gagal update GMV video %s: %s", video.VideoID, result.Error.Error()),
							video.VideoID,
						))
						continue
					}
				}

				baseData.GMV = video.GMV
				payloadVideosMap[video.VideoID] = baseData

				// [1] UPDATE BERHASIL -> Masuk Success
				payload.successRows++
				payload.logs = append(payload.logs, importLog(
					importID, sheet, rowNumber, models.LogLevelInfo,
					fmt.Sprintf("Video ID %s: GMV diupdate jadi %.2f (data backup lebih tinggi)", video.VideoID, video.GMV),
					video.VideoID,
				))
			} else {
				// [2] DI-SKIP KARENA GMV KECIL/SAMA -> Tetap Masuk Success sesuai request
				if isAnalystImport {
					payload.successRows++
					payload.logs = append(payload.logs, importLog(
						importID, sheet, rowNumber, models.LogLevelInfo,
						fmt.Sprintf("Video ID %s: Di-skip (GMV %.2f <= GMV master)", video.VideoID, video.GMV),
						video.VideoID,
					))
				} else {
					payload.skippedRows++
				}
			}
			continue
		}

		// Video belum ada di database (belum masuk dari file Performance utama).
		if isAnalystImport {
			// [3] DI-SKIP KARENA VIDEO BELUM ADA -> Tetap Masuk Success sesuai request
			payload.successRows++
			payload.logs = append(payload.logs, importLog(
				importID, sheet, rowNumber, models.LogLevelInfo,
				fmt.Sprintf("Video ID %s: Di-skip (Video tidak ditemukan di data master utama)", video.VideoID),
				video.VideoID,
			))
			continue
		}

		// File Performance (utama): video baru -> insert.
		payload.videos = append(payload.videos, video)
		payloadVideosMap[video.VideoID] = video
		payload.successRows++
	}

	return payload
}

func mapOrderRow(row []string, headers map[string]int, importID uint, marketplace string, dict map[string][]string) (models.Order, *rowError) {
	orderID := getValFromDict(row, headers, dict, "order_id", "ID Pesanan", "Kode Pesanan")
	if orderID == "" {
		return models.Order{}, &rowError{message: "ID Pesanan / Kode Pesanan kosong", rawKey: ""}
	}

	// Logika kamus untuk tanggal (Date Report)
	dateReportAliases, ok := dict["order_date_report"]
	if !ok || len(dateReportAliases) == 0 {
		dateReportAliases = []string{"Date Report", "Waktu Dibuat", "Waktu Pembayaran", "Waktu Komisi Dibayar", "Waktu Pesanan"}
	}
	dateReport, err := dateValueAny(row, headers, true, dateReportAliases...)
	if err != nil || dateReport == nil {
		return models.Order{}, &rowError{message: "Waktu / Tanggal tidak valid", rawKey: orderID}
	}

	channelVal := getValFromDict(row, headers, dict, "order_channel", "Channel")
	if channelVal == "" {
		channelVal = marketplace + " Shop"
	}

	priceVal := getFloatFromDict(row, headers, dict, "price", "Harga", "Harga(Rp)")
	paymentVal := getFloatFromDict(row, headers, dict, "payment_amount", "Payment Amount", "Nilai Pembelian(Rp)")

	var actualPurchase float64
	var returnValue float64
	var actualCommission float64
	var actualAdsCommission float64
	var qtyVal float64

	if strings.EqualFold(marketplace, "Shopee") {
		actualPurchase = paymentVal
		returnValue = getFloatFromDict(row, headers, dict, "shopee_return_value", "Jumlah Pengembalian(Rp)")

		actualCommission = getFloatFromDict(row, headers, dict, "shopee_estimated_commission", "Estimasi Komisi Affiliate per Pesanan(Rp)")
		actualAdsCommission = getFloatFromDict(row, headers, dict, "shopee_estimated_mcn_commission", "Estimasi Komisi MCN per Pesanan(Rp)")
		qtyVal = getFloatFromDict(row, headers, dict, "shopee_qty", "Jumlah")
	} else {
		// Logika TikTok
		refundFullStr := strings.TrimSpace(getValFromDict(row, headers, dict, "tiktok_refund_full", "Pengembalian barang atau dana penuh"))
		orderStatus := strings.TrimSpace(getValFromDict(row, headers, dict, "order_status", "Status Pesanan"))

		isNotRefund := strings.EqualFold(refundFullStr, "Tidak") || refundFullStr == ""
		isValidStatus := strings.EqualFold(orderStatus, "Sudah dibayar") ||
			strings.EqualFold(orderStatus, "Dalam proses") ||
			strings.HasPrefix(strings.ToLower(orderStatus), "belum dibayar")

		if isNotRefund && isValidStatus {
			actualPurchase = paymentVal
		} else {
			actualPurchase = 0
		}

		isRefund := strings.EqualFold(refundFullStr, "Ya")
		isIneligible := strings.EqualFold(orderStatus, "Tidak memenuhi syarat")

		if isRefund || isIneligible {
			returnValue = paymentVal
		} else {
			returnValue = 0
		}

		actualCommission = getFloatFromDict(row, headers, dict, "tiktok_actual_commission", "Pembayaran Komisi Aktual")
		actualAdsCommission = getFloatFromDict(row, headers, dict, "tiktok_actual_ads_commission", "Pembayaran komisi Iklan Toko aktual")
		qtyVal = getFloatFromDict(row, headers, dict, "order_qty", "Kuantitas", "Jumlah")
	}

	// Persiapan alias untuk kolom tanggal opsional
	createdTimeAliases := dict["order_created_time"]
	if len(createdTimeAliases) == 0 {
		createdTimeAliases = []string{"Waktu Dibuat", "Waktu Pesanan"}
	}

	paymentTimeAliases := dict["order_payment_time"]
	if len(paymentTimeAliases) == 0 {
		paymentTimeAliases = []string{"Waktu Pembayaran", "Waktu Pesanan Terverifikasi"}
	}

	deliveryTimeAliases := dict["order_delivery_time"]
	if len(deliveryTimeAliases) == 0 {
		deliveryTimeAliases = []string{"Order Delivery Time"}
	}

	commissionPaidTimeAliases := dict["order_commission_paid_time"]
	if len(commissionPaidTimeAliases) == 0 {
		commissionPaidTimeAliases = []string{"Waktu Komisi Dibayar", "Waktu Pemotongan"}
	}

	return models.Order{
		ImportID:      importID,
		DateReport:    dateReport,
		Channel:       channelVal,
		OrderID:       orderID,
		ProductID:     getValFromDict(row, headers, dict, "product_id", "ID Produk", "Kode Produk"),
		ProductName:   getValFromDict(row, headers, dict, "product_name", "Produk", "Nama Produk"),
		SKUID:         getValFromDict(row, headers, dict, "sku_id", "ID SKU"),
		Price:         priceVal,
		PaymentAmount: paymentVal,
		Currency:      getValFromDict(row, headers, dict, "currency", "Mata Uang"),
		Quantity:      qtyVal,
		OrderStatus:   getValFromDict(row, headers, dict, "order_status", "Status Pesanan"),
		RefundFull:    returnValue > 0,

		PaymentMethod:   getValFromDict(row, headers, dict, "payment_method", "Metode Pembayaran"),
		CreatorUsername: getValFromDict(row, headers, dict, "creator_username", "Nama pengguna kreator", "Username Affiliate", "Nama Affiliate"),
		ContentType:     getValFromDict(row, headers, dict, "content_type", "Jenis Konten"),
		ContentID:       getValFromDict(row, headers, dict, "content_id", "ID Konten"),
		CommissionModel: getValFromDict(row, headers, dict, "commission_model", "commission model", "Jenis Promo"),

		StandardCommissionPercent:          getFloatFromDict(row, headers, dict, "standard_commission_percent", "Persentase komisi standar", "Persentase Komisi Affiliate per Produk"),
		EstimatedStandardCommissionPayment: getFloatFromDict(row, headers, dict, "est_standard_commission", "Perkiraan pembayaran komisi standar", "Estimasi Komisi Affiliate per Pesanan(Rp)"),
		ShopAdsCommissionPercent:           getFloatFromDict(row, headers, dict, "shop_ads_commission_percent", "Persentase komisi Iklan Toko", "Persentase Komisi MCN per Produk"),
		EstimatedShopAdsCommissionPayment:  getFloatFromDict(row, headers, dict, "est_shop_ads_commission", "Perkiraan pembayaran komisi Iklan Toko", "Estimasi Komisi MCN per Pesanan(Rp)"),

		EstimatedCommissionReference:   getFloatFromDict(row, headers, dict, "est_commission_reference", "Est. Acuan Komisi", "Estimasi Komisi per Pesanan(Rp)"),
		ActualCommissionReference:      getFloatFromDict(row, headers, dict, "actual_commission_reference", "Acuan Komisi Aktual"),
		ActualCommissionPayment:        actualCommission,
		ActualShopAdsCommissionPayment: actualAdsCommission,
		EstimatedSharedCreatorBonus:    getFloatFromDict(row, headers, dict, "est_shared_creator_bonus", "Perkiraan bonus yang ditanggung bersama untuk kreator"),
		ActualSharedCreatorBonus:       getFloatFromDict(row, headers, dict, "actual_shared_creator_bonus", "Bonus sebenarnya yang ditanggung bersama untuk kreator"),

		CreatedTime:        optionalDateAny(row, headers, true, createdTimeAliases...),
		PaymentTime:        optionalDateAny(row, headers, true, paymentTimeAliases...),
		DeliveryTime:       optionalDateAny(row, headers, true, deliveryTimeAliases...),
		CommissionPaidTime: optionalDateAny(row, headers, true, commissionPaidTimeAliases...),
		Platform:           getValFromDict(row, headers, dict, "platform", "Platform"),
		TrafficChannel:     getValFromDict(row, headers, dict, "traffic_channel", "Platform"),

		ActualPurchaseValue: actualPurchase,
		ReturnValue:         returnValue,

		Marketplace: marketplace,
	}, nil
}

func mapLiveRow(row []string, headers map[string]int, importID uint) (models.Live, *rowError) {
	liveID := value(row, headers, "LIVE ID")
	if liveID == "" {
		return models.Live{}, &rowError{message: "LIVE ID kosong", rawKey: ""}
	}
	dateReport, err := dateValue(row, headers, true, "Date Report")
	if err != nil || dateReport == nil {
		return models.Live{}, &rowError{message: "Date Report tidak valid", rawKey: liveID}
	}
	return models.Live{
		ImportID:            importID,
		DateReport:          dateReport,
		Channel:             value(row, headers, "Channel"),
		Source:              value(row, headers, "Source"),
		Title:               value(row, headers, "LIVE title"),
		LiveID:              liveID,
		StartTime:           optionalDate(row, headers, true, "LIVE start time"),
		CreatorName:         value(row, headers, "Creator name"),
		GMV:                 number(row, headers, "GMV"),
		ProductsSold:        number(row, headers, "Produk terjual"),
		RefundAmount:        number(row, headers, "Pengembalian dana"),
		ProductsRefunded:    number(row, headers, "Produk yang dikembalikan dananya"),
		Orders:              number(row, headers, "Pesanan"),
		AOV:                 number(row, headers, "AOV"),
		EstimatedCommission: number(row, headers, "Perkiraan komisi"),
		DurationMinutes:     number(row, headers, "Duration"),
	}, nil
}

func mapVideoRow(row []string, headers map[string]int, importID uint, requestedType string, dict map[string][]string) (models.Video, *rowError) {

	// Panggil key dinamis dari Database (Header Dictionary)
	username := getValFromDict(row, headers, dict, "creator_name", "Nama Kreator", "Creator name", "Creator username", "Username", "Creator", "Nama pengguna kreator", "Author")
	videoID := getValFromDict(row, headers, dict, "video_id", "ID Video", "Video ID", "Video Id", "ID Konten", "Content ID", "Item ID")

	var link string
	if username != "" && videoID != "" {
		link = fmt.Sprintf("https://www.tiktok.com/@%s/video/%s", username, videoID)
	} else {
		link = getValFromDict(row, headers, dict, "video_link", "Video link", "Link Video", "Video URL", "URL Video", "Tautan Video", "Link")
	}

	if videoID == "" {
		videoID = extractVideoID(link)
	}

	if link == "" && videoID == "" {
		rawKey := getValFromDict(row, headers, dict, "video_title", "Informasi Video", "Video title", "Video name", "Video", "Nama Video", "Judul Video", "Title")
		return models.Video{}, &rowError{message: "Video link atau Video ID kosong", rawKey: rawKey}
	}

	// 1. Ambil string tanggal menggunakan prioritas kamus (mencakup "Video post date" dan "Waktu")
	postDateStr := getValFromDict(row, headers, dict, "date_report", "Video post date", "Waktu", "Post date", "Date Report", "Upload Date", "Tanggal Posting", "Create Time")

	// 2. Parse string tanggal ke *time.Time
	dateReportPtr, err := parseFlexibleDate(postDateStr, false)
	// [PERBAIKAN TANGGAL]: Hanya tolak jika tanggal kosong/error atau tahunnya 1970 (data rusak)
	if err != nil || dateReportPtr == nil {
		return models.Video{}, &rowError{message: fmt.Sprintf("Date Report tidak valid/kosong: '%s'", postDateStr), rawKey: videoID}
	}

	channelVal := getValFromDict(row, headers, dict, "channel", "Channel")
	if channelVal == "" {
		channelVal = "TikTok Shop"
	}

	source := getValFromDict(row, headers, dict, "source", "Source")
	if source == "" && (requestedType == models.ImportTypeVideoA || requestedType == models.ImportTypeVideoB) {
		source = requestedType
	}
	if source == "" {
		source = "TikTok Video"
	}

	return models.Video{
		ImportID:        importID,
		DateReport:      dateReportPtr, // Tanggal utama
		Channel:         channelVal,
		Source:          source,
		VideoName:       getValFromDict(row, headers, dict, "video_title", "Informasi Video", "Video title", "Video name", "Video", "Nama Video", "Judul Video", "Title"),
		VideoLink:       link,
		VideoID:         videoID,
		VideoPostDate:   dateReportPtr, // <--- PERBAIKAN: Gunakan pointer tanggal yang sudah sukses diparse di atas!
		CreatorUsername: username,

		GMV:             getFloatFromDict(row, headers, dict, "gmv", "GMV dari video (Rp)", "GMV dari video afiliasi", "GMV", "GMV Video", "Shoppable Video GMV", "Revenue"),
		AffiliateOrders: getFloatFromDict(row, headers, dict, "orders", "Pesanan SKU dari video", "Produk yang terjual melalui video", "Pesanan dari video", "Affiliate orders", "Orders", "Pesanan"),
		Impressions:     getFloatFromDict(row, headers, dict, "impressions", "VV", "Tayangan video", "Shoppable video impressions", "Views", "Impressions", "Video Views"),
		Likes:           getFloatFromDict(row, headers, dict, "likes", "Likes", "Suka", "Shoppable video likes"),
		Comments:        getFloatFromDict(row, headers, dict, "comments", "Komentar", "Shoppable video comments", "Comments"),
		CTR:             getFloatFromDict(row, headers, dict, "ctr", "Rasio klik tayang (Video)", "CTR", "Affiliate CTR", "Click-Through Rate"),

		AffiliateItemsSold:  getFloatFromDict(row, headers, dict, "items_sold", "Produk yang terjual melalui video", "Affiliate items sold", "Product Sold", "Produk terjual", "Items Sold"),
		AverageOrderValue:   getFloatFromDict(row, headers, dict, "aov", "AOV", "Shoppable video avg. order value", "Average Order Value"),
		EstimatedCommission: getFloatFromDict(row, headers, dict, "commission", "Perkiraan komisi", "Est. commission", "Commission", "Estimated Commission"),
		GPM:                 getFloatFromDict(row, headers, dict, "gpm", "GPM (Rp)", "GPM Video", "Shoppable video GPM", "GPM"),
		RefundedGMV:         getFloatFromDict(row, headers, dict, "refunded_gmv", "Pengembalian dana", "Affiliate refunded GMV", "Refund GMV"),
		ItemsRefunded:       getFloatFromDict(row, headers, dict, "items_refunded", "Produk yang dikembalikan dananya", "Affiliate items refunded", "Product Refunded"),
	}, nil
}

func classifySheet(sheet string, headers map[string]int, requestedType string) string {
	sheetName := normalizeHeader(sheet)
	if requestedType == models.ImportTypeOrders {
		if strings.Contains(sheetName, "orders") || hasHeaders(headers, requiredOrderHeaders()) {
			return models.ImportTypeOrders
		}
		return ""
	}
	if requestedType == models.ImportTypeLive {
		if strings.Contains(sheetName, "live") || hasHeaders(headers, requiredLiveHeaders()) {
			return models.ImportTypeLive
		}
		return ""
	}
	if requestedType == models.ImportTypeVideo || requestedType == models.ImportTypeVideoA || requestedType == models.ImportTypeVideoB {
		if strings.Contains(sheetName, "video") || hasVideoHeaders(headers) {
			return models.ImportTypeVideo
		}
		return ""
	}

	if hasHeaders(headers, requiredOrderHeaders()) || strings.Contains(sheetName, "orders") {
		return models.ImportTypeOrders
	}
	if hasHeaders(headers, requiredLiveHeaders()) || strings.Contains(sheetName, "live") {
		return models.ImportTypeLive
	}
	if hasVideoHeaders(headers) || strings.Contains(sheetName, "video") {
		return models.ImportTypeVideo
	}
	return ""
}

func requiredOrderHeaders() []string {
	return []string{
		"ID Pesanan",
		"ID Produk",
		"Produk",
		"Payment Amount",
		"Kuantitas",
		"Nama pengguna kreator",
	}
}

func optionalOrderHeaders() []string {
	return []string{
		"Channel", "ID SKU", "Harga", "Mata Uang", "Pengembalian barang atau dana penuh", "Metode Pembayaran",
		"Status Pesanan", "Jenis Konten", "commission model", "Persentase komisi standar", "Est. Acuan Komisi",
		"Perkiraan pembayaran komisi standar", "Acuan Komisi Aktual", "Pembayaran Komisi Aktual",
		"Persentase komisi Iklan Toko", "Perkiraan pembayaran komisi Iklan Toko",
		"Pembayaran komisi Iklan Toko aktual", "Perkiraan bonus yang ditanggung bersama untuk kreator",
		"Bonus sebenarnya yang ditanggung bersama untuk kreator", "Waktu Dibuat", "Waktu Pembayaran",
		"Order Delivery Time", "Waktu Komisi Dibayar", "Platform", "Nilai Pembelian Aktual", "Nilai Pengembalian",
	}
}

func requiredLiveHeaders() []string {
	return []string{"Date Report", "LIVE ID", "Creator name", "GMV", "Produk terjual", "Pesanan", "Perkiraan komisi"}
}

func optionalLiveHeaders() []string {
	return []string{"Channel", "Source", "LIVE title", "LIVE start time", "Pengembalian dana", "Produk yang dikembalikan dananya", "AOV", "Duration"}
}

func requiredVideoHeaders() []string {
	return []string{"Date Report/Upload Date", "Video link/Video ID"}
}

func optionalVideoHeaders() []string {
	return []string{
		"Video title", "Video ID", "Post date", "Video link", "Creator name", "Product ID",
		"GMV dari video afiliasi", "Pesanan dari video", "AOV", "Produk yang terjual melalui video",
		"Pengembalian dana", "Produk yang dikembalikan dananya", "Suka", "Komentar", "Dibagikan",
		"Impresi produk di video", "Klik produk di video", "Persentase menonton hingga selesai",
		"Tayangan video", "CTR", "GPM Video", "Interaksi", "Rata-rata GMV per pembeli", "Perkiraan komisi",
		"Channel", "Source", "Video name", "Video post date", "Creator username",
		"Affiliate shoppable video GMV", "Shoppable video avg. order value", "Est. commission", "Est. flat fee",
		"Affiliate CTR", "Shoppable video GPM", "Affiliate items refunded", "Affiliate refunded GMV",
		"Shoppable video comments", "Shoppable video likes", "Views", "GMV Video", "Product Sold", "Commission", "Orders",
		"Nama Kreator", "ID Kreator", "Informasi Video", "ID Video", "Waktu", "VV", "Likes", "Klik Video ke LIVE",
		"Produk Dilihat", "Klik Produk", "Pembeli unik", "Pesanan SKU teratribusi", "Pesanan SKU dari video",
		"GMV dari video (Rp)", "GMV video (Rp)", "GPM (Rp)", "Rasio klik tayang (Video)",
	}
}

func newPayload() importPayload {
	return importPayload{
		affiliates: map[string]models.Affiliate{},
		products:   map[string]models.Product{},
	}
}

func headerIndex(headerRow []string) map[string]int {
	headers := make(map[string]int)
	for idx, col := range headerRow {
		cleanCol := normalizeHeader(col)
		if cleanCol == "" {
			continue
		}

		headers[cleanCol] = idx
		headers[strings.TrimSpace(col)] = idx

		// Pemetaan otomatis fleksibel
		if strings.Contains(cleanCol, "kode pesanan") || strings.Contains(cleanCol, "nomor transaksi") || strings.Contains(cleanCol, "id pesanan") {
			headers["id pesanan"] = idx
			headers["order_id"] = idx
		}
		if strings.Contains(cleanCol, "kode produk") || strings.Contains(cleanCol, "id produk") {
			headers["id produk"] = idx
			headers["product_id"] = idx
		}
		// PERBAIKAN DI SINI UNTUK PRODUCT_NAME
		if cleanCol == "produk" || strings.Contains(cleanCol, "nama produk") || strings.Contains(cleanCol, "item name") {
			headers["produk"] = idx
			headers["product_name"] = idx
		}
		if strings.Contains(cleanCol, "nilai pembelian") || strings.Contains(cleanCol, "payment amount") || strings.Contains(cleanCol, "subtotal") {
			headers["payment amount"] = idx
			headers["payment_amount"] = idx
		}
		// PERBAIKAN DI SINI UNTUK QUANTITY
		if cleanCol == "kuantitas" || cleanCol == "qty" || strings.Contains(cleanCol, "jumlah") {
			headers["kuantitas"] = idx
			headers["quantity"] = idx
		}
		if strings.Contains(cleanCol, "username affiliate") || strings.Contains(cleanCol, "nama affiliate") || strings.Contains(cleanCol, "nama pengguna kreator") {
			headers["nama pengguna kreator"] = idx
			headers["creator_name"] = idx
		}
	}
	return headers
}

func findHeaderRow(sheet string, rows [][]string, requestedType string) (map[string]int, int, string) {
	maxSearch := len(rows)
	if maxSearch > 10 {
		maxSearch = 10
	}
	for i := 0; i < maxSearch; i++ {
		if isEmptyRow(rows[i]) {
			continue
		}
		headers := headerIndex(rows[i])

		if requestedType == models.ImportTypeOrders || strings.Contains(normalizeHeader(sheet), "orders") {
			if hasHeaders(headers, requiredOrderHeaders()) {
				return headers, i, models.ImportTypeOrders
			}
		}
		if requestedType == models.ImportTypeLive || strings.Contains(normalizeHeader(sheet), "live") {
			if hasHeaders(headers, requiredLiveHeaders()) {
				return headers, i, models.ImportTypeLive
			}
		}
		if requestedType == models.ImportTypeVideo || requestedType == models.ImportTypeVideoA || requestedType == models.ImportTypeVideoB || strings.Contains(normalizeHeader(sheet), "video") {
			if hasVideoHeaders(headers) {
				return headers, i, models.ImportTypeVideo
			}
		}

		if hasHeaders(headers, requiredOrderHeaders()) {
			return headers, i, models.ImportTypeOrders
		}
		if hasHeaders(headers, requiredLiveHeaders()) {
			return headers, i, models.ImportTypeLive
		}
		if hasVideoHeaders(headers) {
			return headers, i, models.ImportTypeVideo
		}
	}
	return nil, -1, ""
}

func normalizeHeader(value string) string {
	value = strings.TrimSpace(strings.TrimPrefix(value, "\ufeff"))
	value = strings.ReplaceAll(value, "\u00a0", " ")
	value = strings.Join(strings.Fields(value), " ")
	return strings.ToLower(value)
}

func value(row []string, headers map[string]int, name string) string {
	idx, ok := headers[normalizeHeader(name)]
	if !ok || idx >= len(row) {
		return ""
	}
	return cleanCell(row[idx])
}

func valueAny(row []string, headers map[string]int, names ...string) string {
	// 1. Prioritas Pertama: Cari EXACT MATCH (kecocokan persis) sesuai urutan
	for _, name := range names {
		if idx, ok := headers[normalizeHeader(name)]; ok {
			if idx < len(row) {
				parsed := strings.TrimSpace(row[idx])
				if parsed != "" {
					return parsed
				}
			}
		}
	}

	// 2. Prioritas Kedua: Cari SUBSTRING MATCH (Contains) sesuai urutan
	for _, name := range names {
		nameLower := strings.ToLower(name)
		for headerName, idx := range headers {
			if strings.Contains(strings.ToLower(headerName), nameLower) {
				if idx < len(row) {
					parsed := strings.TrimSpace(row[idx])
					if parsed != "" {
						return parsed
					}
				}
			}
		}
	}

	return ""
}

func cleanCell(value string) string {
	value = strings.TrimSpace(value)
	if value == "--" || strings.EqualFold(value, "null") {
		return ""
	}
	return value
}

func isEmptyRow(row []string) bool {
	for _, cell := range row {
		if cleanCell(cell) != "" {
			return false
		}
	}
	return true
}

func missingHeaders(headers map[string]int, required []string) []string {
	missing := []string{}
	for _, header := range required {
		if _, ok := headers[normalizeHeader(header)]; !ok {
			missing = append(missing, header)
		}
	}
	return missing
}

func hasHeaders(headers map[string]int, required []string) bool {
	return len(missingHeaders(headers, required)) == 0
}

func hasVideoHeaders(headers map[string]int) bool {
	return len(missingVideoHeaders(headers)) == 0
}

func missingVideoHeaders(headers map[string]int) []string {
	missing := []string{}
	if !hasAnyHeader(headers, "Waktu", "Date Report", "Upload Date", "Video post date", "Post date", "Tanggal Posting", "Create Time") {
		missing = append(missing, "Date Report/Upload Date/Post date/Waktu")
	}
	if !hasAnyHeader(headers, "ID Video", "Video link", "Link Video", "Video URL", "URL Video", "Tautan Video", "Link", "Video ID", "Video Id", "ID Konten", "Content ID", "Item ID") {
		missing = append(missing, "Video link/Video ID")
	}
	return missing
}

func hasAnyHeader(headers map[string]int, names ...string) bool {
	for _, name := range names {
		if _, ok := headers[normalizeHeader(name)]; ok {
			return true
		}
	}
	return false
}

func dateValue(row []string, headers map[string]int, dayFirst bool, name string) (*time.Time, error) {
	return parseFlexibleDate(value(row, headers, name), dayFirst)
}

func dateValueAny(row []string, headers map[string]int, dayFirst bool, names ...string) (*time.Time, error) {
	for _, name := range names {
		raw := value(row, headers, name)
		if raw == "" {
			continue
		}
		return parseFlexibleDate(raw, dayFirst)
	}
	return nil, nil
}

func optionalDate(row []string, headers map[string]int, dayFirst bool, name string) *time.Time {
	parsed, err := dateValue(row, headers, dayFirst, name)
	if err != nil {
		return nil
	}
	return parsed
}

func optionalDateAny(row []string, headers map[string]int, dayFirst bool, names ...string) *time.Time {
	parsed, err := dateValueAny(row, headers, dayFirst, names...)
	if err != nil {
		return nil
	}
	return parsed
}

func parseFlexibleDate(value string, dayFirst bool) (*time.Time, error) {
	value = cleanCell(value)
	if value == "" {
		return nil, nil
	}

	if parsedNumber, err := strconv.ParseFloat(value, 64); err == nil && parsedNumber > 1000 {
		base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.Local)
		days := int(parsedNumber)
		fraction := parsedNumber - float64(days)
		parsed := base.AddDate(0, 0, days).Add(time.Duration(fraction * float64(24*time.Hour)))
		return &parsed, nil
	}

	var layouts []string
	if dayFirst {
		layouts = []string{
			time.RFC3339,

			"2006/01/02 15:04:05",
			"2006/01/02 15:04",
			"2006/01/02",

			"2006-01-02 15:04:05",
			"2006-01-02 15:04",
			"2006-01-02",
			"02/01/2006 15:04:05",
			"02/01/2006 15:04",
			"02/01/2006",
			"2/1/2006 15:04:05",
			"2/1/2006 15:04",
			"2/1/2006",
			"2/1/06 15:04",
			"2/1/06",
			"01/02/2006",
			"1/2/2006",
		}
	} else {
		layouts = []string{
			time.RFC3339,

			"2006/01/02 15:04:05",
			"2006/01/02 15:04",
			"2006/01/02",

			"2006-01-02 15:04:05",
			"2006-01-02 15:04",
			"2006-01-02",
			"01/02/2006 15:04:05",
			"01/02/2006 15:04",
			"01/02/2006",
			"1/2/2006 15:04:05",
			"1/2/2006 15:04",
			"1/2/2006",
			"1/2/06 15:04",
			"1/2/06",
			"02/01/2006",
			"2/1/2006",
		}
	}

	for _, layout := range layouts {
		if parsed, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return &parsed, nil
		}
	}

	return nil, fmt.Errorf("tanggal tidak dikenali: %s", value)
}

func number(row []string, headers map[string]int, name string) float64 {
	parsed, _ := parseNumber(value(row, headers, name))
	return parsed
}

func numberAny(row []string, headers map[string]int, names ...string) float64 {
	parsed, _ := parseNumber(valueAny(row, headers, names...))
	return parsed
}

func parseNumber(value string) (float64, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "--" || strings.ToLower(value) == "null" {
		return 0, nil
	}

	isPercent := strings.Contains(value, "%")
	replacer := strings.NewReplacer("IDR", "", "Rp", "", "rp", "", "%", "", " ", "")
	value = replacer.Replace(value)
	value = strings.TrimSpace(value)

	if strings.Contains(value, ",") && strings.Contains(value, ".") {
		if strings.LastIndex(value, ",") > strings.LastIndex(value, ".") {
			value = strings.ReplaceAll(value, ".", "")
			value = strings.ReplaceAll(value, ",", ".")
		} else {
			value = strings.ReplaceAll(value, ",", "")
		}
	} else if strings.Contains(value, ",") {
		parts := strings.Split(value, ",")
		isThousands := len(parts) > 1
		for i := 1; i < len(parts); i++ {
			if len(parts[i]) != 3 {
				isThousands = false
				break
			}
		}
		if isThousands {
			value = strings.ReplaceAll(value, ",", "")
		} else {
			value = strings.ReplaceAll(value, ",", ".")
		}
	}

	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, err
	}
	if isPercent {
		return parsed / 100, nil
	}
	return parsed, nil
}

func parseBoolID(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return value == "ya" || value == "yes" || value == "true" || value == "1"
}

func extractVideoID(link string) string {
	link = strings.TrimSpace(link)
	if link == "" {
		return ""
	}
	matches := videoIDPattern.FindStringSubmatch(link)
	if len(matches) == 2 {
		return matches[1]
	}
	if _, err := strconv.ParseUint(link, 10, 64); err == nil {
		return link
	}
	return ""
}

func normalizeImportType(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, "-", "_")
	switch value {
	case "", models.ImportTypeAuto:
		return models.ImportTypeAuto
	case models.ImportTypeOrders, "order":
		return models.ImportTypeOrders
	case models.ImportTypeLive, "lives":
		return models.ImportTypeLive
	case models.ImportTypeVideo, "videos":
		return models.ImportTypeVideo
	case models.ImportTypeVideoA, "videoa":
		return models.ImportTypeVideoA
	case models.ImportTypeVideoB, "videob":
		return models.ImportTypeVideoB
	default:
		return models.ImportTypeAuto
	}
}

func importLog(importID uint, sheet string, rowNumber int, level string, message string, rawKey string) models.ImportLog {
	return models.ImportLog{
		ImportID:  importID,
		SheetName: sheet,
		RowNumber: rowNumber,
		Level:     level,
		Message:   message,
		RawKey:    rawKey,
	}
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func mapValues[T any](items map[string]T) []T {
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]T, 0, len(items))
	for _, key := range keys {
		out = append(out, items[key])
	}
	return out
}

func (s *ImportService) LoadHeaderDirectory(ctx context.Context) map[string][]string {
	var dicts []models.HeaderDirectory
	s.db.WithContext(ctx).Find(&dicts)

	headerMap := make(map[string][]string)
	for _, d := range dicts {
		aliases := strings.Split(d.Aliases, ",")
		for i, alias := range aliases {
			aliases[i] = strings.TrimSpace(alias)
		}
		headerMap[d.TargetField] = aliases
	}
	return headerMap
}

func defaultHeaderDirectory() map[string][]string {
	return map[string][]string{
		"video_id":     {"ID Video", "Video ID", "Video Id", "ID Konten", "Content ID", "Item ID", "Video link"},
		"date_report":  {"Waktu", "Post date", "Date Report", "Upload Date", "Video post date", "Tanggal Posting", "Create Time"},
		"gmv":          {"GMV dari video (Rp)", "GMV dari video afiliasi", "GMV", "GMV Video", "Shoppable Video GMV", "Revenue"},
		"order_id":     {"ID Pesanan", "Kode Pesanan"},
		"creator_name": {"Nama Kreator", "Creator name", "Creator username", "Username", "Creator", "Nama pengguna kreator", "Author"},
	}
}

func getValFromDict(row []string, headers map[string]int, dict map[string][]string, key string, defaultAliases ...string) string {
	aliases, exists := dict[key]
	if !exists || len(aliases) == 0 {
		aliases = defaultAliases // Fallback aman ke settingan lama
	}

	return valueAny(row, headers, aliases...)
}

func getFloatFromDict(row []string, headers map[string]int, dict map[string][]string, key string, defaultAliases ...string) float64 {
	raw := getValFromDict(row, headers, dict, key, defaultAliases...)
	val, _ := parseNumber(raw)
	return val
}

func (s *ImportService) GetAllHeaderDirectories(ctx context.Context) ([]HeaderDirectoryResponse, error) {
	var dicts []models.HeaderDirectory
	if err := s.db.WithContext(ctx).Find(&dicts).Error; err != nil {
		return nil, err
	}

	// Gunakan make agar jika dicts kosong, hasilnya slice kosong [] bukan nil/null
	results := make([]HeaderDirectoryResponse, 0)

	for _, d := range dicts {
		var cleaned []string
		// Karena di DB formatnya JSON array (misal: ["ID Video", "Video Id"]), unmarshal langsung!
		if d.Aliases != "" {
			_ = json.Unmarshal([]byte(d.Aliases), &cleaned)
		}
		if cleaned == nil {
			cleaned = []string{}
		}

		results = append(results, HeaderDirectoryResponse{
			TargetField: d.TargetField,
			Aliases:     cleaned,
		})
	}
	return results, nil
}

func (s *ImportService) UpdateHeaderDirectory(ctx context.Context, targetField string, newAliases []string) error {
   
    if strings.TrimSpace(targetField) == "" {
        return errors.New("target_field tidak boleh kosong")
    }

   
    bytesJSON, err := json.Marshal(newAliases)
    if err != nil {
        return err 
    }
    jsonAliases := string(bytesJSON)

    var headerDir models.HeaderDirectory
    err = s.db.WithContext(ctx).Where("target_field = ?", targetField).First(&headerDir).Error

    if err != nil {
       
        headerDir = models.HeaderDirectory{
            TargetField: targetField,
            Aliases:     jsonAliases, 
        }
        return s.db.WithContext(ctx).Create(&headerDir).Error
    }

   
    headerDir.Aliases = jsonAliases
    return s.db.WithContext(ctx).Save(&headerDir).Error
}

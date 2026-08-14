package services

import (
	"broodis-affiliate-analytics-system/models"
	"broodis-affiliate-analytics-system/utils"
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type DashboardService struct {
	db *gorm.DB
}

type DashboardSummary struct {
	GMV                 float64 `json:"gmv"`
	OrderGMV            float64 `json:"order_gmv"`
	LiveGMV             float64 `json:"live_gmv"`
	VideoGMV            float64 `json:"video_gmv"`
	Refund              float64 `json:"refund"`
	Commission          float64 `json:"commission"`
	EstimatedCommission float64 `json:"estimated_commission"`
	AdsCommission       float64 `json:"ads_commission"`
	Affiliates          int64   `json:"affiliates"`       // Tetap dipertahankan untuk backward compatibility
	OrderAffiliates     int64   `json:"order_affiliates"` // Khusus afiliasi dari orders
	VideoAffiliates     int64   `json:"video_affiliates"` // Khusus afiliasi dari videos
	LiveAffiliates      int64   `json:"live_affiliates"`  // Khusus afiliasi dari lives
	Orders              int64   `json:"orders"`
	Videos              int64   `json:"videos"`
	Lives               int64   `json:"lives"`
	ProductSold         float64 `json:"product_sold"`
	Products            int64   `json:"products"`
}

type AffiliateMetric struct {
	Affiliate   string  `gorm:"column:affiliate" json:"affiliate"`
	Marketplace string  `gorm:"column:marketplace" json:"marketplace"`
	GMV         float64 `gorm:"column:gmv" json:"gmv"`
	Orders      int64   `gorm:"column:orders" json:"orders"`
	ProductSold float64 `gorm:"column:product_sold" json:"product_sold"`
	Refund      float64 `gorm:"column:refund" json:"refund"`
	Commission  float64 `gorm:"column:commission" json:"commission"`
	Tier        string  `gorm:"-" json:"tier"`
}

type VideoMetric struct {
	VideoID     string     `gorm:"column:video_id" json:"video_id"`
	VideoName   string     `gorm:"column:video_name" json:"video_name"`
	UploadDate  *time.Time `gorm:"column:upload_date" json:"upload_date,omitempty"`
	Username    string     `gorm:"column:username" json:"username"`
	GMV         float64    `gorm:"column:gmv" json:"gmv"`
	Orders      float64    `gorm:"column:orders" json:"orders"`
	ProductSold float64    `gorm:"column:product_sold" json:"product_sold"`
	Commission  float64    `gorm:"column:commission" json:"commission"`
	Impressions float64    `gorm:"column:impressions" json:"impressions"`
	CTR         float64    `gorm:"column:ctr" json:"ctr"`
	LinkVideo   string     `gorm:"column:link_video" json:"link_video"`
}

type LiveMetric struct {
	LiveID          string     `gorm:"column:live_id" json:"live_id"`
	Title           string     `gorm:"column:title" json:"title"`
	Creator         string     `gorm:"column:creator" json:"creator"`
	StartTime       *time.Time `gorm:"column:start_time" json:"start_time,omitempty"`
	GMV             float64    `gorm:"column:gmv" json:"gmv"`
	Orders          float64    `gorm:"column:orders" json:"orders"`
	ProductSold     float64    `gorm:"column:product_sold" json:"product_sold"`
	DurationMinutes float64    `gorm:"column:duration_minutes" json:"duration_minutes"`
	Commission      float64    `gorm:"column:commission" json:"commission"`
}

type ProductMetric struct {
	ProductID   string  `gorm:"column:product_id" json:"product_id"`
	ProductName string  `gorm:"column:product_name" json:"product_name"`
	GMV         float64 `gorm:"column:gmv" json:"gmv"`
	Orders      int64   `gorm:"column:orders" json:"orders"`
	ProductSold float64 `gorm:"column:product_sold" json:"product_sold"`
	Commission  float64 `gorm:"column:commission" json:"commission"`
}

type TierSummary struct {
	Period       string            `json:"period"`
	Rows         []AffiliateMetric `json:"rows"`
	Distribution []TierBucket      `json:"distribution"`
}

type TierBucket struct {
	Tier       string  `json:"tier"`
	Affiliates int64   `json:"affiliates"`
	GMV        float64 `json:"gmv"`
}

type GMVRefundChartPoint struct {
	Date   string  `gorm:"column:chart_date" json:"date"`
	GMV    float64 `gorm:"column:total_gmv" json:"gmv"`
	Refund float64 `gorm:"column:total_refund" json:"refund"`
}

type GMVRefundChartResponse struct {
	TotalGMV    float64               `json:"total_gmv"`
	TotalRefund float64               `json:"total_refund"`
	Data        []GMVRefundChartPoint `json:"data"`
}

func NewDashboardService(db *gorm.DB) *DashboardService {
	return &DashboardService{db: db}
}

func (s *DashboardService) Summary(ctx context.Context, filter utils.DateFilter) (DashboardSummary, error) {
	var metrics struct {
		GMV                 float64 `gorm:"column:gmv"`
		Refund              float64 `gorm:"column:refund"`
		Commission          float64 `gorm:"column:commission"`
		EstimatedCommission float64 `gorm:"column:estimated_commission"`
		AdsCommission       float64 `gorm:"column:ads_commission"`
		ProductSold         float64 `gorm:"column:product_sold"`
	}

	baseQuery := s.db.WithContext(ctx).Model(&models.Order{})
	baseQuery = utils.ApplyDateFilter(baseQuery, "date_report", filter)
	baseQuery = utils.ApplyAffiliateFilter(baseQuery, "creator_username", filter)
	baseQuery = utils.ApplyMarketplaceFilter(baseQuery, filter)

	if err := baseQuery.Select(`
		COALESCE(SUM(actual_purchase_value), 0) AS gmv,
		COALESCE(SUM(return_value), 0) AS refund,
		COALESCE(SUM(actual_commission_payment), 0) AS commission,
		COALESCE(SUM(CASE WHEN actual_commission_payment > 0 THEN actual_commission_payment ELSE estimated_standard_commission_payment END), 0) AS estimated_commission,
		COALESCE(SUM(actual_shop_ads_commission_payment), 0) AS ads_commission,
		COALESCE(SUM(quantity), 0) AS product_sold
	`).Scan(&metrics).Error; err != nil {
		return DashboardSummary{}, err
	}

	var counts struct {
		Orders          int64 `gorm:"column:orders"`
		OrderAffiliates int64 `gorm:"column:order_affiliates"`
		Products        int64 `gorm:"column:products"`
	}

	// Buat subquery khusus untuk menghitung kombinasi unik (creator_username + marketplace)
	// agar persis sama dengan baris yang muncul di tabel Top Affiliates
	subQuery := s.db.WithContext(ctx).Model(&models.Order{}).
		Where("creator_username <> ''").
		Scopes(
			func(db *gorm.DB) *gorm.DB { return utils.ApplyDateFilter(db, "date_report", filter) },
			func(db *gorm.DB) *gorm.DB { return utils.ApplyAffiliateFilter(db, "creator_username", filter) },
			func(db *gorm.DB) *gorm.DB { return utils.ApplyMarketplaceFilter(db, filter) },
		).
		Select("creator_username, marketplace").
		Group("creator_username, marketplace")

	var orderAffiliatesCount int64
	if err := s.db.WithContext(ctx).Table("(?) as sub", subQuery).Count(&orderAffiliatesCount).Error; err != nil {
		return DashboardSummary{}, err
	}

	countQuery := s.db.WithContext(ctx).Model(&models.Order{})
	countQuery = utils.ApplyDateFilter(countQuery, "date_report", filter)
	countQuery = utils.ApplyAffiliateFilter(countQuery, "creator_username", filter)
	countQuery = utils.ApplyMarketplaceFilter(countQuery, filter)

	if err := countQuery.Select(`
		COUNT(DISTINCT order_id) AS orders,
		COUNT(DISTINCT NULLIF(product_id, '')) AS products
	`).Scan(&counts).Error; err != nil {
		return DashboardSummary{}, err
	}

	counts.OrderAffiliates = orderAffiliatesCount

	var liveGMV, videoGMV float64
	var liveCount, videoCount int64
	var liveAffiliates, videoAffiliates int64
	var err error

	if filter.Marketplace == "" || strings.EqualFold(filter.Marketplace, "TikTok") {
		liveGMV, liveCount, liveAffiliates, err = s.scalarGMVCountAndAffiliates(ctx, &models.Live{}, "gmv", "live_id", "creator_name", filter)
		if err != nil {
			return DashboardSummary{}, err
		}
		videoGMV, videoCount, videoAffiliates, err = s.scalarGMVCountAndAffiliates(ctx, &models.Video{}, "gmv", "video_id", "creator_username", filter)
		if err != nil {
			return DashboardSummary{}, err
		}
	} else {
		liveGMV, videoGMV = 0, 0
		liveCount, videoCount = 0, 0
		liveAffiliates, videoAffiliates = 0, 0
	}

	return DashboardSummary{
		GMV:                 metrics.GMV,
		OrderGMV:            metrics.GMV,
		LiveGMV:             liveGMV,
		VideoGMV:            videoGMV,
		Refund:              metrics.Refund,
		Commission:          metrics.Commission,
		EstimatedCommission: metrics.EstimatedCommission,
		AdsCommission:       metrics.AdsCommission,
		Affiliates:          counts.OrderAffiliates,
		OrderAffiliates:     counts.OrderAffiliates,
		VideoAffiliates:     videoAffiliates,
		LiveAffiliates:      liveAffiliates,
		Orders:              counts.Orders,
		Videos:              videoCount,
		Lives:               liveCount,
		ProductSold:         metrics.ProductSold,
		Products:            counts.Products,
	}, nil
}

func (s *DashboardService) Affiliates(
	ctx context.Context,
	filter utils.DateFilter,
	period string,
	limit int,
) ([]AffiliateMetric, error) {

	if filter.DateFrom == nil {
		now := time.Now()
		firstDay := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		filter.DateFrom = &firstDay
	}
	if filter.DateTo == nil {
		now := time.Now()
		filter.DateTo = &now
	}

	where, args := orderWhere("date_report", "creator_username", filter)

	var limitClause string
	if limit > 0 {
		limitClause = fmt.Sprintf("LIMIT %d", limit)
	}

	query := fmt.Sprintf(`
		SELECT
			creator_username AS affiliate,
			marketplace AS marketplace,
			COALESCE(SUM(actual_purchase_value), 0) AS gmv,
			COUNT(DISTINCT order_id) AS orders,
			COALESCE(SUM(quantity), 0) AS product_sold,
			COALESCE(
				SUM(
					CASE
						WHEN marketplace = 'Shopee' THEN return_value
						WHEN refund_full = 1 THEN payment_amount
						ELSE return_value
					END
				),
				0
			) AS refund,
			COALESCE(SUM(actual_commission_payment), 0) AS commission
		FROM orders USE INDEX (idx_report_creator)
		WHERE creator_username <> ''
			AND %s
		GROUP BY creator_username, marketplace
		ORDER BY gmv DESC
		%s
	`, where, limitClause)

	var rows []AffiliateMetric

	if err := s.db.WithContext(ctx).
		Raw(query, args...).
		Scan(&rows).Error; err != nil {
		return nil, err
	}

	resolver, err := s.tierResolver(ctx, period)
	if err != nil {
		return nil, err
	}

	for i := range rows {
		rows[i].Tier = resolver(rows[i].GMV)
	}

	return rows, nil
}

func (s *DashboardService) Videos(
	ctx context.Context,
	filter utils.DateFilter,
	limit int,
) ([]VideoMetric, error) {

	if filter.Marketplace != "" && !strings.EqualFold(filter.Marketplace, "TikTok") {
		return []VideoMetric{}, nil
	}

	where, args := dateWhere("date_report", "creator_username", filter)

	var limitClause string
	if limit > 0 {
		limitClause = fmt.Sprintf("LIMIT %d", limit)
	}

	query := fmt.Sprintf(`
		SELECT
			COALESCE(MAX(NULLIF(video_id, '')), MAX(video_link)) AS video_id,
			MAX(video_name) AS video_name,
			MAX(video_post_date) AS upload_date,
			MAX(creator_username) AS username,
			COALESCE(SUM(gmv), 0) AS gmv,
			COALESCE(SUM(affiliate_orders), 0) AS orders,
			COALESCE(SUM(affiliate_items_sold), 0) AS product_sold,
			COALESCE(SUM(estimated_commission), 0) AS commission,
			COALESCE(SUM(impressions), 0) AS impressions,
			COALESCE(AVG(NULLIF(ctr, 0)), 0) AS ctr,
			MAX(video_link) AS link_video
		FROM videos
		WHERE %s
		GROUP BY COALESCE(NULLIF(video_id, ''), video_link)
		ORDER BY gmv DESC
		%s
	`, where, limitClause)

	var rows []VideoMetric

	err := s.db.WithContext(ctx).
		Raw(query, args...).
		Scan(&rows).Error

	return rows, err
}

func (s *DashboardService) Lives(ctx context.Context, filter utils.DateFilter, limit int) ([]LiveMetric, error) {
	if filter.Marketplace != "" && !strings.EqualFold(filter.Marketplace, "TikTok") {
		return []LiveMetric{}, nil
	}

	where, args := dateWhere("date_report", "creator_name", filter)

	var limitClause string
	if limit > 0 {
		limitClause = fmt.Sprintf("LIMIT %d", limit)
	}

	query := fmt.Sprintf(`
		SELECT
			live_id,
			MAX(title) AS title,
			MAX(creator_name) AS creator,
			MAX(start_time) AS start_time,
			COALESCE(SUM(gmv), 0) AS gmv,
			COALESCE(SUM(orders), 0) AS orders,
			COALESCE(SUM(products_sold), 0) AS product_sold,
			COALESCE(SUM(duration_minutes), 0) AS duration_minutes,
			COALESCE(SUM(estimated_commission), 0) AS commission
		FROM lives
		WHERE live_id <> '' AND %s
		GROUP BY live_id
		ORDER BY gmv DESC
		%s
	`, where, limitClause)

	var rows []LiveMetric
	err := s.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error
	return rows, err
}

func (s *DashboardService) Products(ctx context.Context, filter utils.DateFilter, limit int) ([]ProductMetric, error) {
	where, args := orderWhere("date_report", "creator_username", filter)

	var limitClause string
	if limit > 0 {
		limitClause = fmt.Sprintf("LIMIT %d", limit)
	}

	query := fmt.Sprintf(`
		SELECT
			product_id,
			MAX(product_name) AS product_name,
			COALESCE(SUM(payment_amount), 0) AS gmv,
			COUNT(DISTINCT order_id) AS orders,
			COALESCE(SUM(quantity), 0) AS product_sold,
			COALESCE(SUM(CASE WHEN actual_commission_payment > 0 THEN actual_commission_payment ELSE estimated_standard_commission_payment END), 0) AS commission
		FROM orders
		WHERE product_id <> '' AND %s
		GROUP BY product_id
		ORDER BY gmv DESC
		%s
	`, where, limitClause)

	var rows []ProductMetric
	err := s.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error
	return rows, err
}

func (s *DashboardService) Tiers(ctx context.Context, filter utils.DateFilter, period string, limit int) (TierSummary, error) {
	period = normalizePeriod(period)

	fetchLimit := limit
	if fetchLimit <= 0 {
		fetchLimit = 999999
	}

	rows, err := s.Affiliates(ctx, filter, period, fetchLimit)
	if err != nil {
		return TierSummary{}, err
	}

	buckets := map[string]*TierBucket{}
	for _, row := range rows {
		bucket, ok := buckets[row.Tier]
		if !ok {
			bucket = &TierBucket{Tier: row.Tier}
			buckets[row.Tier] = bucket
		}
		bucket.Affiliates++
		bucket.GMV += row.GMV
	}

	distribution := make([]TierBucket, 0, len(buckets))
	for _, bucket := range buckets {
		distribution = append(distribution, *bucket)
	}

	return TierSummary{Period: period, Rows: rows, Distribution: distribution}, nil
}

func (s *DashboardService) scalarGMVCountAndAffiliates(ctx context.Context, model any, sumColumn string, countColumn string, affiliateColumn string, filter utils.DateFilter) (float64, int64, int64, error) {
	var result struct {
		GMV        float64 `gorm:"column:gmv"`
		Count      float64 `gorm:"column:item_count"`
		Affiliates int64   `gorm:"column:affiliates"`
	}

	if filter.Marketplace != "" && !strings.EqualFold(filter.Marketplace, "TikTok") {
		return 0, 0, 0, nil
	}

	query := s.db.WithContext(ctx).Model(model)
	query = utils.ApplyDateFilter(query, "date_report", filter)
	query = utils.ApplyAffiliateFilter(query, affiliateColumn, filter)

	err := query.Select(fmt.Sprintf(
		"COALESCE(SUM(%s), 0) AS gmv, COUNT(DISTINCT NULLIF(%s, '')) AS item_count, COUNT(DISTINCT NULLIF(%s, '')) AS affiliates",
		sumColumn, countColumn, affiliateColumn,
	)).Scan(&result).Error

	return result.GMV, int64(result.Count), result.Affiliates, err
}

func (s *DashboardService) tierResolver(ctx context.Context, period string) (func(float64) string, error) {
	period = normalizePeriod(period)
	var tiers []models.TierConfig
	if err := s.db.WithContext(ctx).
		Where("period = ?", period).
		Order("sort_order ASC, min_gmv DESC").
		Find(&tiers).Error; err != nil {
		return nil, err
	}
	return func(gmv float64) string {
		for _, tier := range tiers {
			if gmv >= tier.MinGMV && (tier.MaxGMV == nil || gmv <= *tier.MaxGMV) {
				return tier.Name
			}
		}
		return "Uncategorized"
	}, nil
}

func dateWhere(column string, affiliateColumn string, filter utils.DateFilter) (string, []any) {
	clauses := []string{"1 = 1"}
	args := []any{}
	if filter.DateFrom != nil {
		clauses = append(clauses, column+" >= ?")
		args = append(args, *filter.DateFrom)
	}
	if filter.DateTo != nil {
		clauses = append(clauses, column+" < ?")
		args = append(args, filter.DateTo.Add(24*time.Hour))
	}
	if filter.AffiliateUsername != "" && affiliateColumn != "" {
		clauses = append(clauses, affiliateColumn+" = ?")
		args = append(args, filter.AffiliateUsername)
	}
	return strings.Join(clauses, " AND "), args
}

func orderWhere(column string, affiliateColumn string, filter utils.DateFilter) (string, []any) {
	where, args := dateWhere(column, affiliateColumn, filter)

	if strings.TrimSpace(filter.Marketplace) != "" {
		where += " AND marketplace = ?"
		args = append(args, strings.TrimSpace(filter.Marketplace))
	}
	return where, args
}

func normalizePeriod(period string) string {
	switch strings.ToLower(strings.TrimSpace(period)) {
	case models.TierPeriodMonthly:
		return models.TierPeriodMonthly
	case "quarterly":
		return "quarterly"
	default:
		return models.TierPeriodWeekly
	}
}

func (s *DashboardService) GMVRefundChart(ctx context.Context, filter utils.DateFilter) (GMVRefundChartResponse, error) {
	where, args := orderWhere("date_report", "creator_username", filter)

	query := fmt.Sprintf(`
		SELECT 
			DATE_FORMAT(date_report, '%%Y-%%m-%%d') AS chart_date,
			COALESCE(SUM(actual_purchase_value), 0) AS total_gmv,
			COALESCE(SUM(return_value), 0) AS total_refund
		FROM orders
		WHERE %s
		GROUP BY DATE_FORMAT(date_report, '%%Y-%%m-%%d')
		ORDER BY chart_date ASC;
	`, where)

	var points []GMVRefundChartPoint
	if err := s.db.WithContext(ctx).Raw(query, args...).Scan(&points).Error; err != nil {
		return GMVRefundChartResponse{}, err
	}

	var totalGMV, totalRefund float64
	for _, p := range points {
		totalGMV += p.GMV
		totalRefund += p.Refund
	}

	return GMVRefundChartResponse{
		TotalGMV:    totalGMV,
		TotalRefund: totalRefund,
		Data:        points,
	}, nil
}

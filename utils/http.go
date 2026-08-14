package utils

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Response struct {
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

type DateFilter struct {
	DateFrom          *time.Time
	DateTo            *time.Time
	DashboardPeriod   string
	AffiliateUsername string
	Marketplace       string // <--- [UPDATE KITA]: Tambahan untuk filter Shopee/TikTok
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Response{Data: data})
}

func Created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, Response{Data: data})
}

func Error(c *gin.Context, status int, message string) {
	c.JSON(status, Response{Error: message})
}

func BindJSON(c *gin.Context, target any) bool {
	if err := c.ShouldBindJSON(target); err != nil {
		Error(c, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

func ParseDateFilter(c *gin.Context) (DateFilter, error) {
	from, err := parseDateQuery(c.Query("date_from"))
	if err != nil {
		return DateFilter{}, errors.New("format tanggal gunakan YYYY-MM-DD")
	}
	to, err := parseDateQuery(c.Query("date_to"))
	if err != nil {
		return DateFilter{}, errors.New("format tanggal gunakan YYYY-MM-DD")
	}
	period, err := parseDashboardPeriod(c.Query("dashboard_period"))
	if err != nil {
		return DateFilter{}, err
	}
	affiliateUsername := parseAffiliateUsername(
		c.Query("affiliate_username"),
		c.Query("username"),
		c.Query("affiliate"),
	)

	// [UPDATE KITA]: Tangkap query marketplace
	marketplace := strings.TrimSpace(c.Query("marketplace"))
	if strings.ToLower(marketplace) == "all" {
		marketplace = "" // Kosongin biar nampilin data gabungan
	}

	return normalizeDateFilter(DateFilter{
		DateFrom:          from,
		DateTo:            to,
		DashboardPeriod:   period,
		AffiliateUsername: affiliateUsername,
		Marketplace:       marketplace, // <--- [UPDATE KITA]: Masukin ke struct
	}), nil
}

func ApplyDateFilter(db *gorm.DB, column string, filter DateFilter) *gorm.DB {
	if filter.DateFrom != nil {
		db = db.Where(column+" >= ?", *filter.DateFrom)
	}
	if filter.DateTo != nil {
		to := filter.DateTo.Add(24 * time.Hour)
		db = db.Where(column+" < ?", to)
	}
	return db
}

func ApplyAffiliateFilter(db *gorm.DB, column string, filter DateFilter) *gorm.DB {
	if filter.AffiliateUsername == "" || column == "" {
		return db
	}
	return db.Where("LOWER("+column+") = LOWER(?)", filter.AffiliateUsername)
}

func ParseLimit(c *gin.Context, fallback int, max int) int {
	raw := strings.TrimSpace(c.Query("limit"))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return fallback
	}
	if value > max {
		return max
	}
	return value
}

func AuthUserID(c *gin.Context) uint {
	value, ok := c.Get("user_id")
	if !ok {
		return 0
	}
	id, _ := value.(uint)
	return id
}

func AuthRole(c *gin.Context) string {
	value, ok := c.Get("role")
	if !ok {
		return ""
	}
	role, _ := value.(string)
	return role
}

func parseDateQuery(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	layouts := []string{"2006-01-02", "02/01/2006", "1/2/2006", "1/2/06"}
	for _, layout := range layouts {
		parsed, err := time.ParseInLocation(layout, value, time.Local)
		if err == nil {
			return &parsed, nil
		}
	}
	return nil, &time.ParseError{Value: value, Layout: "2006-01-02", LayoutElem: "supported date", ValueElem: value}
}

func parseDashboardPeriod(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "":
		return "", nil
	case "daily", "day", "harian":
		return "daily", nil
	case "weekly", "week", "mingguan":
		return "weekly", nil
	case "monthly", "month", "bulanan":
		return "monthly", nil
	default:
		return "", errors.New("dashboard_period gunakan daily, weekly, atau monthly")
	}
}

func parseAffiliateUsername(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		value = strings.TrimPrefix(value, "@")
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func normalizeDateFilter(filter DateFilter) DateFilter {
	if filter.DashboardPeriod == "" {
		return filter
	}

	anchor := filter.DateFrom
	if anchor == nil {
		anchor = filter.DateTo
	}
	if anchor == nil {
		return filter
	}

	date := startOfDay(*anchor)
	filter.DateFrom = &date

	switch filter.DashboardPeriod {
	case "daily":
		filter.DateTo = &date
	case "weekly":
		end := date.AddDate(0, 0, 6)
		filter.DateTo = &end
	case "monthly":
		start := time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, date.Location())
		end := start.AddDate(0, 1, -1)
		filter.DateFrom = &start
		filter.DateTo = &end
	}

	return filter
}

func startOfDay(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, value.Location())
}

// [UPDATE KITA]: Fungsi pembantu baru buat GORM
func ApplyMarketplaceFilter(db *gorm.DB, filter DateFilter) *gorm.DB {
	println("[DEBUG MARKETPLACE HIT]:", filter.Marketplace)
	if filter.Marketplace == "" {
		return db // Kalau kosong, biarin aja biar nampilin semua data gabungan
	}
	// Pakai LOWER biar aman misal nulisnya "shopee", "Shopee", atau "SHOPEE"
	return db.Where("LOWER(marketplace) = LOWER(?)", filter.Marketplace)
}

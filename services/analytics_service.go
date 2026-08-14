package services

import (
	"broodis-affiliate-analytics-system/utils"
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

type AnalyticsService struct {
	db *gorm.DB
}

func NewAnalyticsService(db *gorm.DB) *AnalyticsService {
	return &AnalyticsService{db: db}
}

// ------------------------------------------------------------------
// 1. TREND MULTI-GRANULARITY
// ------------------------------------------------------------------

type TrendPoint struct {
	Bucket     string  `gorm:"column:bucket" json:"bucket"`
	GMV        float64 `gorm:"column:gmv" json:"gmv"`
	Refund     float64 `gorm:"column:refund" json:"refund"`
	Commission float64 `gorm:"column:commission" json:"commission"`
	Orders     int64   `gorm:"column:orders" json:"orders"`
}

func (s *AnalyticsService) Trend(ctx context.Context, filter utils.DateFilter, granularity string) ([]TrendPoint, error) {
	where, args := orderWhere("date_report", "creator_username", filter)

	var format string
	switch strings.ToLower(strings.TrimSpace(granularity)) {
	case "week":
		format = "DATE_FORMAT(DATE_SUB(date_report, INTERVAL WEEKDAY(date_report) DAY), '%Y-%m-%d')"
	case "month":
		format = "DATE_FORMAT(date_report, '%Y-%m')"
	default:
		format = "DATE_FORMAT(date_report, '%Y-%m-%d')"
	}

	query := fmt.Sprintf(`
		SELECT
			%s AS bucket,
			COALESCE(SUM(actual_purchase_value), 0) AS gmv,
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
			COALESCE(SUM(actual_commission_payment), 0) AS commission,
			COUNT(DISTINCT order_id) AS orders
		FROM orders
		WHERE creator_username <> '' AND %s
		GROUP BY bucket
		ORDER BY bucket ASC
	`, format, where)

	var rows []TrendPoint
	err := s.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error
	return rows, err
}

// ------------------------------------------------------------------
// 2. VIDEO FUNNEL
// ------------------------------------------------------------------

type VideoFunnelMetric struct {
	Username         string  `gorm:"column:username" json:"username"`
	Impressions      float64 `gorm:"column:impressions" json:"impressions"`
	AvgCTR           float64 `gorm:"column:avg_ctr" json:"avg_ctr"`
	Orders           float64 `gorm:"column:orders" json:"orders"`
	GMV              float64 `gorm:"column:gmv" json:"gmv"`
	ConversionRate   float64 `gorm:"-" json:"conversion_rate"`
	GMVPerImpression float64 `gorm:"-" json:"gmv_per_impression"`
}

func (s *AnalyticsService) VideoFunnel(ctx context.Context, filter utils.DateFilter, limit int) ([]VideoFunnelMetric, error) {
	if filter.Marketplace != "" && !strings.EqualFold(filter.Marketplace, "TikTok") {
		return []VideoFunnelMetric{}, nil
	}

	where, args := dateWhere("date_report", "creator_username", filter)

	var limitClause string
	if limit > 0 {
		limitClause = fmt.Sprintf("LIMIT %d", limit)
	}

	query := fmt.Sprintf(`
		SELECT
			creator_username AS username,
			COALESCE(SUM(impressions), 0) AS impressions,
			COALESCE(AVG(NULLIF(ctr, 0)), 0) AS avg_ctr,
			COALESCE(SUM(affiliate_orders), 0) AS orders,
			COALESCE(SUM(gmv), 0) AS gmv
		FROM videos
		WHERE creator_username <> '' AND %s
		GROUP BY creator_username
		ORDER BY gmv DESC
		%s
	`, where, limitClause)

	var rows []VideoFunnelMetric
	if err := s.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}

	for i := range rows {
		if rows[i].Impressions > 0 {
			rows[i].ConversionRate = rows[i].Orders / rows[i].Impressions
			rows[i].GMVPerImpression = rows[i].GMV / rows[i].Impressions
		}
	}

	return rows, nil
}

// ------------------------------------------------------------------
// 3. MARKETPLACE COMPARISON
// ------------------------------------------------------------------

type MarketplaceMetric struct {
	Marketplace      string  `gorm:"column:marketplace" json:"marketplace"`
	GMV              float64 `gorm:"column:gmv" json:"gmv"`
	Refund           float64 `gorm:"column:refund" json:"refund"`
	Commission       float64 `gorm:"column:commission" json:"commission"`
	Affiliates       int64   `gorm:"column:affiliates" json:"affiliates"`
	Orders           int64   `gorm:"column:orders" json:"orders"`
	RefundRate       float64 `gorm:"-" json:"refund_rate"`
	EffectiveComRate float64 `gorm:"-" json:"effective_commission_rate"`
}

func (s *AnalyticsService) MarketplaceComparison(ctx context.Context, filter utils.DateFilter) ([]MarketplaceMetric, error) {
	compareFilter := filter
	compareFilter.Marketplace = ""

	where, args := orderWhere("date_report", "creator_username", compareFilter)

	query := fmt.Sprintf(`
		SELECT
			marketplace,
			COALESCE(SUM(actual_purchase_value), 0) AS gmv,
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
			COALESCE(SUM(actual_commission_payment), 0) AS commission,
			COUNT(DISTINCT creator_username) AS affiliates,
			COUNT(DISTINCT order_id) AS orders
		FROM orders
		WHERE creator_username <> '' AND marketplace <> '' AND %s
		GROUP BY marketplace
		ORDER BY gmv DESC
	`, where)

	var rows []MarketplaceMetric
	if err := s.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}

	for i := range rows {
		if rows[i].GMV > 0 {
			rows[i].RefundRate = rows[i].Refund / rows[i].GMV
			rows[i].EffectiveComRate = rows[i].Commission / rows[i].GMV
		}
	}

	return rows, nil
}

// ------------------------------------------------------------------
// 4. AFFILIATE COHORT
// ------------------------------------------------------------------

type CohortSummary struct {
	NewAffiliates       int64   `json:"new_affiliates"`
	ReturningAffiliates int64   `json:"returning_affiliates"`
	NewGMV              float64 `json:"new_gmv"`
	ReturningGMV        float64 `json:"returning_gmv"`
}

func (s *AnalyticsService) AffiliateCohort(ctx context.Context, filter utils.DateFilter) (CohortSummary, error) {
	if filter.DateFrom == nil {
		return CohortSummary{}, fmt.Errorf("date_from wajib diisi untuk analisis cohort")
	}

	periodWhere, args := orderWhere("date_report", "creator_username", filter)

	// [FIX KUNCI]: Grouping sekarang pakai kombinasi (creator_username + marketplace)
	// persis seperti subQuery di DashboardService.Summary biar angkanya 100% klop!
	query := fmt.Sprintf(`
		WITH active_affiliates AS (
			SELECT DISTINCT creator_username, marketplace
			FROM orders
			WHERE creator_username <> '' AND %s
		),
		first_order AS (
			SELECT creator_username, marketplace, MIN(date_report) AS first_date
			FROM orders
			WHERE creator_username <> ''
			GROUP BY creator_username, marketplace
		),
		period_gmv AS (
			SELECT creator_username, marketplace, COALESCE(SUM(actual_purchase_value), 0) AS gmv
			FROM orders
			WHERE creator_username <> '' AND %s
			GROUP BY creator_username, marketplace
		)
		SELECT
			SUM(CASE WHEN fo.first_date >= ? THEN 1 ELSE 0 END) AS new_affiliates,
			SUM(CASE WHEN fo.first_date < ? THEN 1 ELSE 0 END) AS returning_affiliates,
			COALESCE(SUM(CASE WHEN fo.first_date >= ? THEN pg.gmv ELSE 0 END), 0) AS new_gmv,
			COALESCE(SUM(CASE WHEN fo.first_date < ? THEN pg.gmv ELSE 0 END), 0) AS returning_gmv
		FROM active_affiliates aa
		JOIN first_order fo ON fo.creator_username = aa.creator_username AND fo.marketplace = aa.marketplace
		JOIN period_gmv pg ON pg.creator_username = aa.creator_username AND pg.marketplace = aa.marketplace
	`, periodWhere, periodWhere)

	var allArgs []any
	allArgs = append(allArgs, args...) // untuk active_affiliates
	allArgs = append(allArgs, args...) // untuk period_gmv
	allArgs = append(allArgs, *filter.DateFrom, *filter.DateFrom, *filter.DateFrom, *filter.DateFrom)

	var result CohortSummary
	err := s.db.WithContext(ctx).Raw(query, allArgs...).Scan(&result).Error
	return result, err
}

// ------------------------------------------------------------------
// 5. REFUND BREAKDOWN
// ------------------------------------------------------------------

type RefundMetric struct {
	Affiliate   string  `gorm:"column:affiliate" json:"affiliate"`
	Marketplace string  `gorm:"column:marketplace" json:"marketplace"`
	GMV         float64 `gorm:"column:gmv" json:"gmv"`
	Refund      float64 `gorm:"column:refund" json:"refund"`
	RefundRate  float64 `gorm:"-" json:"refund_rate"`
}

func (s *AnalyticsService) RefundBreakdown(ctx context.Context, filter utils.DateFilter, minGMV float64, limit int) ([]RefundMetric, error) {
	where, args := orderWhere("date_report", "creator_username", filter)

	var limitClause string
	if limit > 0 {
		limitClause = fmt.Sprintf("LIMIT %d", limit)
	}

	query := fmt.Sprintf(`
		SELECT affiliate, marketplace, gmv, refund
		FROM (
			SELECT
				creator_username AS affiliate,
				marketplace,
				COALESCE(SUM(actual_purchase_value), 0) AS gmv,
				COALESCE(
					SUM(
						CASE
							WHEN marketplace = 'Shopee' THEN return_value
							WHEN refund_full = 1 THEN payment_amount
							ELSE return_value
						END
					),
					0
				) AS refund
			FROM orders
			WHERE creator_username <> '' AND %s
			GROUP BY creator_username, marketplace
		) AS sub
		WHERE gmv >= ?
		ORDER BY (refund / NULLIF(gmv, 0)) DESC
		%s
	`, where, limitClause)

	args = append(args, minGMV)

	var rows []RefundMetric
	if err := s.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}

	for i := range rows {
		if rows[i].GMV > 0 {
			rows[i].RefundRate = rows[i].Refund / rows[i].GMV
		}
	}

	return rows, nil
}

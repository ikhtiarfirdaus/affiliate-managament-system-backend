package models

import "time"

type AffiliateOrderSummary struct {
	ID               uint      `gorm:"primaryKey"`
	SummaryDate      time.Time `gorm:"type:date;uniqueIndex:idx_unique_order_summary"`
	Username         string    `gorm:"type:varchar(255);uniqueIndex:idx_unique_order_summary"`
	Marketplace      string    `gorm:"type:varchar(50);uniqueIndex:idx_unique_order_summary"`
	Period           string    `gorm:"type:varchar(20)"`
	TotalGMV         float64   `gorm:"type:decimal(15,2)"`
	TotalOrders      int64
	TotalRefund      float64 `gorm:"type:decimal(15,2)"`
	TotalProductSold int64
	TotalCommission  float64 `gorm:"type:decimal(15,2)"`
	UpdatedAt        time.Time
}

type AffiliateVideoSummary struct {
	ID                   uint      `gorm:"primaryKey" json:"id"`
	SummaryDate          time.Time `gorm:"type:date;uniqueIndex:idx_unique_video_summary" json:"summary_date"`
	Username             string    `gorm:"type:varchar(255);not null;uniqueIndex:idx_unique_video_summary" json:"username"`
	Marketplace          string    `gorm:"type:varchar(50);not null;uniqueIndex:idx_unique_video_summary" json:"marketplace"`
	Period               string    `gorm:"type:varchar(20);not null;uniqueIndex:idx_unique_video_summary" json:"period"`
	TotalVideos          int       `gorm:"default:0" json:"total_videos"`
	TotalViews           int       `gorm:"default:0" json:"total_views"`
	TotalGMVVideo        float64   `gorm:"type:decimal(15,2);default:0" json:"total_gmv_video"`
	TotalCommissionVideo float64   `gorm:"type:decimal(15,2);default:0" json:"total_commission_video"`
	UpdatedAt            time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

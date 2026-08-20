package models

import "time"

const (
	RoleAdmin   = "admin"
	RoleAnalyst = "analyst"
	RoleManager = "manager"

	ImportTypeAuto   = "auto"
	ImportTypeOrders = "orders"
	ImportTypeLive   = "live"
	ImportTypeVideo  = "video"
	ImportTypeVideoA = "video_a"
	ImportTypeVideoB = "video_b"

	ImportStatusProcessing = "processing"
	ImportStatusSuccess    = "success"
	ImportStatusPartial    = "partial_failed"
	ImportStatusFailed     = "failed"

	LogLevelInfo  = "info"
	LogLevelWarn  = "warn"
	LogLevelError = "error"

	TierPeriodWeekly  = "weekly"
	TierPeriodMonthly = "monthly"
)

type User struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Name         string    `gorm:"size:160;not null" json:"name"`
	Email        string    `gorm:"size:200;not null;uniqueIndex" json:"email"`
	PasswordHash string    `gorm:"size:255;not null" json:"-"`
	Role         string    `gorm:"size:40;not null;index" json:"role"`
	Active       bool      `gorm:"not null;default:true" json:"active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Affiliate struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// [UPDATE DI SINI]: Tambahkan nama index yang sama persis dengan yang ada di Marketplace
	Username    string    `gorm:"size:160;not null;uniqueIndex:idx_username_marketplace" json:"username"`
	DisplayName string    `gorm:"size:200" json:"display_name"`
	Marketplace string    `gorm:"type:varchar(50);not null;uniqueIndex:idx_username_marketplace;default:'Shopee'" json:"marketplace"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Product struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ProductID string    `gorm:"size:80;not null;uniqueIndex" json:"product_id"`
	SKUID     string    `gorm:"size:80;index" json:"sku_id"`
	Name      string    `gorm:"size:700" json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Import struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	Type         string     `gorm:"size:40;not null;index" json:"type"`
	FileName     string     `gorm:"size:255;not null" json:"file_name"`
	FileHash     string     `gorm:"size:96;index" json:"file_hash"`
	Status       string     `gorm:"size:40;not null;index" json:"status"`
	TotalRows    int        `json:"total_rows"`
	SuccessRows  int        `json:"success_rows"`
	FailedRows   int        `json:"failed_rows"`
	ErrorMessage string     `gorm:"type:longtext" json:"error_message,omitempty"`
	UserID       uint       `gorm:"not null;index" json:"user_id"`
	User         User       `json:"user,omitempty"`
	StartedAt    time.Time  `gorm:"not null" json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type ImportLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ImportID  uint      `gorm:"not null;index" json:"import_id"`
	Import    Import    `json:"-"`
	SheetName string    `gorm:"size:160;index" json:"sheet_name"`
	RowNumber int       `json:"row_number"`
	Level     string    `gorm:"size:20;not null;index" json:"level"`
	Message   string    `gorm:"type:longtext;not null" json:"message"`
	RawKey    string    `gorm:"size:220" json:"raw_key,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Order struct {
	ID                                 uint       `gorm:"primaryKey" json:"id"`
	ImportID                           uint       `gorm:"not null;index" json:"import_id"`
	DateReport                         *time.Time `gorm:"type:date;index:idx_report_creator" json:"date_report,omitempty"`
	Channel                            string     `gorm:"size:80;index" json:"channel"`
	OrderID                            string     `gorm:"size:80;not null;uniqueIndex:idx_order_item" json:"order_id"`
	ProductID                          string     `gorm:"size:80;uniqueIndex:idx_order_item" json:"product_id"`
	ProductName                        string     `gorm:"size:700" json:"product_name"`
	SKUID                              string     `gorm:"size:80;uniqueIndex:idx_order_item" json:"sku_id"`
	Price                              float64    `gorm:"type:decimal(18,2)" json:"price"`
	PaymentAmount                      float64    `gorm:"type:decimal(18,2);index" json:"payment_amount"`
	Currency                           string     `gorm:"size:10" json:"currency"`
	Quantity                           float64    `gorm:"type:decimal(18,2)" json:"quantity"`
	RefundFull                         bool       `gorm:"index" json:"refund_full"`
	PaymentMethod                      string     `gorm:"size:120" json:"payment_method"`
	OrderStatus                        string     `gorm:"size:120;index" json:"order_status"`
	CreatorUsername                    string     `gorm:"size:160;index" json:"creator_username"`
	ContentType                        string     `gorm:"size:80;index" json:"content_type"`
	ContentID                          string     `gorm:"size:120;index" json:"content_id"`
	CommissionModel                    string     `gorm:"size:120" json:"commission_model"`
	StandardCommissionPercent          float64    `gorm:"type:decimal(10,4)" json:"standard_commission_percent"`
	EstimatedCommissionReference       float64    `gorm:"type:decimal(18,2)" json:"estimated_commission_reference"`
	EstimatedStandardCommissionPayment float64    `gorm:"type:decimal(18,2)" json:"estimated_standard_commission_payment"`
	ActualCommissionReference          float64    `gorm:"type:decimal(18,2)" json:"actual_commission_reference"`
	ActualCommissionPayment            float64    `gorm:"type:decimal(18,2)" json:"actual_commission_payment"`
	ShopAdsCommissionPercent           float64    `gorm:"type:decimal(10,4)" json:"shop_ads_commission_percent"`
	EstimatedShopAdsCommissionPayment  float64    `gorm:"type:decimal(18,2)" json:"estimated_shop_ads_commission_payment"`
	ActualShopAdsCommissionPayment     float64    `gorm:"type:decimal(18,2)" json:"actual_shop_ads_commission_payment"`
	EstimatedSharedCreatorBonus        float64    `gorm:"type:decimal(18,2)" json:"estimated_shared_creator_bonus"`
	ActualSharedCreatorBonus           float64    `gorm:"type:decimal(18,2)" json:"actual_shared_creator_bonus"`
	CreatedTime                        *time.Time `json:"created_time,omitempty"`
	PaymentTime                        *time.Time `json:"payment_time,omitempty"`
	DeliveryTime                       *time.Time `json:"delivery_time,omitempty"`
	CommissionPaidTime                 *time.Time `json:"commission_paid_time,omitempty"`
	Platform                           string     `gorm:"size:80" json:"platform"`
	ActualPurchaseValue                float64    `gorm:"type:decimal(18,2)" json:"actual_purchase_value"`
	ReturnValue                        float64    `gorm:"type:decimal(18,2)" json:"return_value"`
	Marketplace                        string     `gorm:"column:marketplace;type:varchar(50);not null"`
	TrafficChannel                     string     `gorm:"column:traffic_channel;type:varchar(100)"`
	CreatedAt                          time.Time  `json:"created_at"`
	UpdatedAt                          time.Time  `json:"updated_at"`
}

type Live struct {
	ID                  uint       `gorm:"primaryKey" json:"id"`
	ImportID            uint       `gorm:"not null;index" json:"import_id"`
	DateReport          *time.Time `gorm:"type:date;index" json:"date_report,omitempty"`
	Channel             string     `gorm:"size:80;index" json:"channel"`
	Source              string     `gorm:"size:120;index" json:"source"`
	Title               string     `gorm:"size:700" json:"title"`
	LiveID              string     `gorm:"size:120;not null;index" json:"live_id"`
	StartTime           *time.Time `gorm:"index" json:"start_time,omitempty"`
	CreatorName         string     `gorm:"size:160;index" json:"creator_name"`
	GMV                 float64    `gorm:"type:decimal(18,2)" json:"gmv"`
	ProductsSold        float64    `gorm:"type:decimal(18,2)" json:"products_sold"`
	RefundAmount        float64    `gorm:"type:decimal(18,2)" json:"refund_amount"`
	ProductsRefunded    float64    `gorm:"type:decimal(18,2)" json:"products_refunded"`
	Orders              float64    `gorm:"type:decimal(18,2)" json:"orders"`
	AOV                 float64    `gorm:"type:decimal(18,2)" json:"aov"`
	EstimatedCommission float64    `gorm:"type:decimal(18,2)" json:"estimated_commission"`
	DurationMinutes     float64    `gorm:"type:decimal(18,2)" json:"duration_minutes"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type Video struct {
	ID                  uint       `gorm:"primaryKey" json:"id"`
	ImportID            uint       `gorm:"not null;index" json:"import_id"`
	DateReport          *time.Time `gorm:"type:date;index:idx_creator_date" json:"date_report,omitempty"`
	Channel             string     `gorm:"size:80;index" json:"channel"`
	Source              string     `gorm:"size:120;index" json:"source"`
	VideoName           string     `gorm:"type:text" json:"video_name"`
	VideoLink           string     `gorm:"type:text" json:"video_link"`
	VideoID             string     `gorm:"size:120;uniqueIndex" json:"video_id"`
	VideoPostDate       *time.Time `gorm:"type:date;index" json:"video_post_date,omitempty"`
	CreatorUsername     string     `gorm:"size:160;index:idx_creator_date" json:"creator_username"`
	GMV                 float64    `gorm:"type:decimal(18,2)" json:"gmv"`
	AffiliateItemsSold  float64    `gorm:"type:decimal(18,2)" json:"affiliate_items_sold"`
	ShoppableVideoGMV   float64    `gorm:"type:decimal(18,2)" json:"shoppable_video_gmv"`
	AverageOrderValue   float64    `gorm:"type:decimal(18,2)" json:"average_order_value"`
	EstimatedCommission float64    `gorm:"type:decimal(18,2)" json:"estimated_commission"`
	EstimatedFlatFee    float64    `gorm:"type:decimal(18,2)" json:"estimated_flat_fee"`
	AffiliateOrders     float64    `gorm:"type:decimal(18,2)" json:"affiliate_orders"`
	Impressions         float64    `gorm:"type:decimal(18,2)" json:"impressions"`
	CTR                 float64    `gorm:"type:decimal(10,4)" json:"ctr"`
	GPM                 float64    `gorm:"type:decimal(18,2)" json:"gpm"`
	ItemsRefunded       float64    `gorm:"type:decimal(18,2)" json:"items_refunded"`
	RefundedGMV         float64    `gorm:"type:decimal(18,2)" json:"refunded_gmv"`
	Comments            float64    `gorm:"type:decimal(18,2)" json:"comments"`
	Likes               float64    `gorm:"type:decimal(18,2)" json:"likes"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type TierConfig struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Period    string    `gorm:"size:20;not null;uniqueIndex:ux_tier_period_name" json:"period"`
	Name      string    `gorm:"size:80;not null;uniqueIndex:ux_tier_period_name" json:"name"`
	MinGMV    float64   `gorm:"type:decimal(18,2);not null" json:"min_gmv"`
	MaxGMV    *float64  `gorm:"type:decimal(18,2)" json:"max_gmv,omitempty"`
	SortOrder int       `gorm:"not null;default:0" json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Setting struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Key       string    `gorm:"column:key;size:120;not null;uniqueIndex" json:"key"`
	Value     string    `gorm:"type:longtext" json:"value"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

package router

import (
	"broodis-affiliate-analytics-system/config"
	"broodis-affiliate-analytics-system/handlers"
	"broodis-affiliate-analytics-system/middleware"
	"broodis-affiliate-analytics-system/services"
	"broodis-affiliate-analytics-system/utils"
	"net/http"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func New(db *gorm.DB, cfg config.Config) *gin.Engine {
	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.StaticFile("/openapi.yaml", "docs/openapi.yaml")
	r.Use(cors.New(cors.Config{
		// cfg.AllowedOrigins comes from ALLOWED_ORIGINS env (config.go),
		// defaulting to http://localhost:5173,http://localhost:3000.
		// Swagger editor is appended separately since it's a fixed dev tool
		// origin, not something that belongs in ALLOWED_ORIGINS.
		AllowOrigins:     append([]string{"https://editor.swagger.io"}, cfg.AllowedOrigins...),
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	}))

	// Inisialisasi Services
	authService := services.NewAuthService(db, cfg)
	importService := services.NewImportService(db)
	dashboardService := services.NewDashboardService(db)
	settingsService := services.NewSettingsService(db)
	analyticsService := services.NewAnalyticsService(db)

	// Inisialisasi Handlers
	authHandler := handlers.NewAuthHandler(authService)
	importHandler := handlers.NewImportHandler(importService, cfg)
	dashboardHandler := handlers.NewDashboardHandler(dashboardService)
	settingsHandler := handlers.NewSettingsHandler(settingsService)
	analyticsHandler := handlers.NewAnalyticsHandler(analyticsService)
	headerHandler := handlers.NewHeaderHandler(importService) // <-- Tambahan baru

	r.GET("/healthz", func(c *gin.Context) {
		sqlDB, err := db.DB()
		if err != nil || sqlDB.PingContext(c.Request.Context()) != nil {
			utils.Error(c, http.StatusServiceUnavailable, "database tidak siap")
			return
		}
		utils.OK(c, gin.H{"status": "ok"})
	})

	v1 := r.Group("/api/v1")
	v1.POST("/auth/login", authHandler.Login)

	secured := v1.Group("")
	secured.Use(middleware.Auth(authService))
	secured.GET("/me", authHandler.Me)
	secured.POST("/auth/logout", authHandler.Logout)

	secured.POST("/imports", middleware.RequireRoles("admin", "analyst"), importHandler.Upload)
	secured.GET("/imports", importHandler.List)
	secured.GET("/imports/:id", importHandler.Detail)

	secured.GET("/dashboard/summary", dashboardHandler.Summary)
	secured.GET("/dashboard/affiliates", dashboardHandler.Affiliates)
	secured.GET("/dashboard/videos", dashboardHandler.Videos)
	secured.GET("/dashboard/lives", dashboardHandler.Lives)
	secured.GET("/dashboard/tiers", dashboardHandler.Tiers)

	// Endpoint Analytics Existing (Dashboard Service)
	secured.GET("/analytics/top-affiliates", dashboardHandler.TopAffiliates)
	secured.GET("/analytics/top-videos", dashboardHandler.TopVideos)
	secured.GET("/analytics/top-lives", dashboardHandler.TopLives)
	secured.GET("/analytics/top-products", dashboardHandler.TopProducts)
	secured.GET("/analytics/gmv", dashboardHandler.GMVRefundChart)

	// Endpoint Analytics Lanjutan (Analytics Service) <-- Tambahan baru
	secured.GET("/analytics/trend", analyticsHandler.GetTrend)
	secured.GET("/analytics/video-funnel", analyticsHandler.GetVideoFunnel)
	secured.GET("/analytics/marketplace", analyticsHandler.GetMarketplaceComparison)
	secured.GET("/analytics/cohort", analyticsHandler.GetAffiliateCohort)
	secured.GET("/analytics/refund-breakdown", analyticsHandler.GetRefundBreakdown)

	secured.GET("/settings/tiers", settingsHandler.ListTiers)
	secured.PUT("/settings/tiers", middleware.RequireRoles("admin"), settingsHandler.ReplaceTiers)
	secured.GET("/settings/import-config", importHandler.ImportConfig)

	secured.GET("/headers", headerHandler.GetHeaders)
	secured.PUT("/headers/setting", middleware.RequireRoles("admin"), headerHandler.UpdateHeaders)

	return r
}

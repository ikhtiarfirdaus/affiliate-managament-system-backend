package handlers

import (
	"broodis-affiliate-analytics-system/services"
	"broodis-affiliate-analytics-system/utils"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type AnalyticsHandler struct {
	analyticsService *services.AnalyticsService
}

func NewAnalyticsHandler(analyticsService *services.AnalyticsService) *AnalyticsHandler {
	return &AnalyticsHandler{
		analyticsService: analyticsService,
	}
}

// Helper filter yang disamakan persis dengan standard DashboardHandler
func (h *AnalyticsHandler) filter(c *gin.Context) (utils.DateFilter, bool) {
	filter, err := utils.ParseDateFilter(c)
	if err != nil {
		utils.Error(c, http.StatusBadRequest, "format tanggal gunakan YYYY-MM-DD: "+err.Error())
		return utils.DateFilter{}, false
	}
	return filter, true
}

// GET /api/v1/analytics/trend
func (h *AnalyticsHandler) GetTrend(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}
	granularity := c.DefaultQuery("granularity", "day")

	data, err := h.analyticsService.Trend(c.Request.Context(), filter, granularity)
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, "Gagal mengambil data trend: "+err.Error())
		return
	}

	utils.OK(c, data)
}

// GET /api/v1/analytics/video-funnel
func (h *AnalyticsHandler) GetVideoFunnel(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}

	limit, err := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if err != nil {
		limit = 10
	}

	data, err := h.analyticsService.VideoFunnel(c.Request.Context(), filter, limit)
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, "Gagal mengambil data video funnel: "+err.Error())
		return
	}

	utils.OK(c, data)
}

// GET /api/v1/analytics/marketplace
func (h *AnalyticsHandler) GetMarketplaceComparison(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}

	data, err := h.analyticsService.MarketplaceComparison(c.Request.Context(), filter)
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, "Gagal mengambil data perbandingan marketplace: "+err.Error())
		return
	}

	utils.OK(c, data)
}

// GET /api/v1/analytics/cohort
func (h *AnalyticsHandler) GetAffiliateCohort(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}

	data, err := h.analyticsService.AffiliateCohort(c.Request.Context(), filter)
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}

	utils.OK(c, data)
}

// GET /api/v1/analytics/refund-breakdown
func (h *AnalyticsHandler) GetRefundBreakdown(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}

	limit, err := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if err != nil {
		limit = 10
	}

	minGMV, err := strconv.ParseFloat(c.DefaultQuery("min_gmv", "1000000"), 64)
	if err != nil {
		minGMV = 1000000
	}

	data, err := h.analyticsService.RefundBreakdown(c.Request.Context(), filter, minGMV, limit)
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, "Gagal mengambil data refund breakdown: "+err.Error())
		return
	}

	utils.OK(c, data)
}

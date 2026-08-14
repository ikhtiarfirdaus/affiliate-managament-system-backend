package handlers

import (
	"broodis-affiliate-analytics-system/services"
	"broodis-affiliate-analytics-system/utils"
	"net/http"

	"github.com/gin-gonic/gin"
)

type DashboardHandler struct {
	dashboard *services.DashboardService
}

func NewDashboardHandler(dashboard *services.DashboardService) *DashboardHandler {
	return &DashboardHandler{dashboard: dashboard}
}

func (h *DashboardHandler) Summary(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}
	result, err := h.dashboard.Summary(c.Request.Context(), filter)
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	utils.OK(c, result)
}

func (h *DashboardHandler) Affiliates(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}

	result, err := h.dashboard.Affiliates(
		c.Request.Context(),
		filter,
		c.DefaultQuery("period", "weekly"),
		0, // 0 = ambil semua affiliate sesuai filter
	)

	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}

	utils.OK(c, result)
}

func (h *DashboardHandler) Videos(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}

	result, err := h.dashboard.Videos(
		c.Request.Context(),
		filter,
		0, // 0 = ambil semua data
	)

	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}

	utils.OK(c, result)
}

func (h *DashboardHandler) Lives(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}
	result, err := h.dashboard.Lives(c.Request.Context(), filter, utils.ParseLimit(c, 50, 200))
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	utils.OK(c, result)
}

func (h *DashboardHandler) Tiers(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}
	result, err := h.dashboard.Tiers(c.Request.Context(), filter, c.DefaultQuery("period", "weekly"), utils.ParseLimit(c, 100, 500))
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	utils.OK(c, result)
}

func (h *DashboardHandler) TopAffiliates(c *gin.Context) {
	h.Affiliates(c)
}

func (h *DashboardHandler) TopVideos(c *gin.Context) {
	h.Videos(c)
}

func (h *DashboardHandler) TopLives(c *gin.Context) {
	h.Lives(c)
}

func (h *DashboardHandler) TopProducts(c *gin.Context) {
	filter, ok := h.filter(c)
	if !ok {
		return
	}
	result, err := h.dashboard.Products(c.Request.Context(), filter, utils.ParseLimit(c, 50, 200))
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	utils.OK(c, result)
}

func (h *DashboardHandler) filter(c *gin.Context) (utils.DateFilter, bool) {
	filter, err := utils.ParseDateFilter(c)
	if err != nil {
		utils.Error(c, http.StatusBadRequest, "format tanggal gunakan YYYY-MM-DD")
		return utils.DateFilter{}, false
	}
	return filter, true
}

func (h *DashboardHandler) GMVRefundChart(c *gin.Context) {
	// 👉 Kirim parameter c ke utils.ParseDateFilter dan tangkap error-nya
	filter, err := utils.ParseDateFilter(c)
	if err != nil {
		utils.Error(c, http.StatusBadRequest, "format filter tanggal tidak valid: "+err.Error())
		return
	}

	result, err := h.dashboard.GMVRefundChart(c.Request.Context(), filter)
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}

	utils.OK(c, result)
}

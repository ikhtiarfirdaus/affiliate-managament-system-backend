package handlers

import (
	"broodis-affiliate-analytics-system/models"
	"broodis-affiliate-analytics-system/services"
	"broodis-affiliate-analytics-system/utils"
	"net/http"

	"github.com/gin-gonic/gin"
)

type SettingsHandler struct {
	settings *services.SettingsService
}

type replaceTiersRequest struct {
	Tiers []models.TierConfig `json:"tiers" binding:"required"`
}

func NewSettingsHandler(settings *services.SettingsService) *SettingsHandler {
	return &SettingsHandler{settings: settings}
}

func (h *SettingsHandler) ListTiers(c *gin.Context) {
	rows, err := h.settings.ListTiers(c.Request.Context())
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	utils.OK(c, rows)
}

func (h *SettingsHandler) ReplaceTiers(c *gin.Context) {
	var req replaceTiersRequest
	if !utils.BindJSON(c, &req) {
		return
	}
	rows, err := h.settings.ReplaceTiers(c.Request.Context(), req.Tiers)
	if err != nil {
		utils.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	utils.OK(c, rows)
}

func (h *SettingsHandler) Health(c *gin.Context) {
	utils.OK(c, gin.H{"status": "ok"})
}

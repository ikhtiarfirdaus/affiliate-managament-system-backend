package handlers

import (
	"broodis-affiliate-analytics-system/services"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type HeaderHandler struct {
	importService *services.ImportService
}

func NewHeaderHandler(importService *services.ImportService) *HeaderHandler {
	return &HeaderHandler{importService: importService}
}

func (h *HeaderHandler) GetHeaders(c *gin.Context) {
	headers, err := h.importService.GetAllHeaderDirectories(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, headers)
}

func (h *HeaderHandler) UpdateHeaders(c *gin.Context) {
	var req struct {
		TargetField string      `json:"target_field"` // Tangkap dari body JSON
		Aliases     interface{} `json:"aliases"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "format request tidak valid"})
		return
	}

	if req.TargetField == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "target_field wajib diisi"})
		return
	}

	var aliasSlice []string
	switch v := req.Aliases.(type) {
	case string:
		raw := strings.Split(v, ",")
		for _, r := range raw {
			if t := strings.TrimSpace(r); t != "" {
				aliasSlice = append(aliasSlice, t)
			}
		}
	case []interface{}:
		for _, item := range v {
			if str, ok := item.(string); ok {
				if t := strings.TrimSpace(str); t != "" {
					aliasSlice = append(aliasSlice, t)
				}
			}
		}
	case []string:
		for _, str := range v {
			if t := strings.TrimSpace(str); t != "" {
				aliasSlice = append(aliasSlice, t)
			}
		}
	}

	// Panggil service update dengan targetField yang valid dari body
	err := h.importService.UpdateHeaderDirectory(c.Request.Context(), req.TargetField, aliasSlice)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "berhasil memperbarui header dictionary"})
}

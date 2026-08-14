package handlers

import (
	"broodis-affiliate-analytics-system/config"
	"broodis-affiliate-analytics-system/services"
	"broodis-affiliate-analytics-system/utils"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type ImportHandler struct {
	imports *services.ImportService
	cfg     config.Config
}

func NewImportHandler(imports *services.ImportService, cfg config.Config) *ImportHandler {
	return &ImportHandler{imports: imports, cfg: cfg}
}

func (h *ImportHandler) Upload(c *gin.Context) {
	maxBytes := h.cfg.UploadMaxMB * 1024 * 1024
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)

	file, err := c.FormFile("file")
	if err != nil {
		utils.Error(c, http.StatusBadRequest, "file Excel/CSV wajib diupload pada field 'file'")
		return
	}
	if file.Size > maxBytes {
		utils.Error(c, http.StatusBadRequest, "ukuran file melebihi batas upload")
		return
	}

	src, err := file.Open()
	if err != nil {
		utils.Error(c, http.StatusBadRequest, "file tidak bisa dibuka")
		return
	}
	defer src.Close()

	data, err := io.ReadAll(src)
	if err != nil {
		utils.Error(c, http.StatusBadRequest, "file tidak bisa dibaca")
		return
	}

	importType := c.DefaultPostForm("type", "auto")
	// [UPDATE KITA]: Tangkap pilihan marketplace dari frontend (default ke TikTok biar aman buat data lama)
	marketplace := c.DefaultPostForm("source", "TikTok")

	// [UPDATE KITA]: Passing parameter marketplace ke service
	result, err := h.imports.StartImportBackground(utils.AuthUserID(c), file.Filename, importType, marketplace, data)
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}

	c.JSON(http.StatusAccepted, gin.H{
		"message": "File berhasil diunggah dan sedang diproses di latar belakang.",
		"data":    result,
	})
}

func (h *ImportHandler) List(c *gin.Context) {
	result, err := h.imports.List(c.Request.Context(), utils.ParseLimit(c, 50, 200))
	if err != nil {
		utils.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	utils.OK(c, result)
}

func (h *ImportHandler) Detail(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		utils.Error(c, http.StatusBadRequest, "id import tidak valid")
		return
	}
	item, logs, err := h.imports.Detail(c.Request.Context(), uint(id))
	if err != nil {
		utils.Error(c, http.StatusNotFound, "import tidak ditemukan")
		return
	}
	utils.OK(c, gin.H{
		"import": item,
		"logs":   logs,
	})
}

func (h *ImportHandler) ImportConfig(c *gin.Context) {
	utils.OK(c, h.imports.ExpectedConfigs())
}

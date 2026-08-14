package handlers

import (
	"broodis-affiliate-analytics-system/services"
	"broodis-affiliate-analytics-system/utils"
	"net/http"

	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	auth *services.AuthService
}

type loginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

func NewAuthHandler(auth *services.AuthService) *AuthHandler {
	return &AuthHandler{auth: auth}
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if !utils.BindJSON(c, &req) {
		return
	}
	result, err := h.auth.Login(req.Email, req.Password)
	if err != nil {
		utils.Error(c, http.StatusUnauthorized, err.Error())
		return
	}
	utils.OK(c, result)
}

func (h *AuthHandler) Logout(c *gin.Context) {
	utils.OK(c, gin.H{"message": "logout berhasil!"})
}

func (h *AuthHandler) Me(c *gin.Context) {
	user, err := h.auth.Me(utils.AuthUserID(c))
	if err != nil {
		utils.Error(c, http.StatusNotFound, "user tidak ditemukan")
		return
	}
	utils.OK(c, user)
}

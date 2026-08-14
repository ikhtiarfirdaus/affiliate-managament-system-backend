package middleware

import (
	"broodis-affiliate-analytics-system/models"
	"broodis-affiliate-analytics-system/services"
	"broodis-affiliate-analytics-system/utils"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func Auth(auth *services.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			utils.Error(c, http.StatusUnauthorized, "authorization bearer token wajib diisi")
			c.Abort()
			return
		}
		claims, err := auth.ParseToken(strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			log.Printf("JWT Parse Error: %v", err)
			utils.Error(c, http.StatusUnauthorized, "token tidak valid atau sudah kadaluwarsa")
			c.Abort()
			return
		}
		parseID, err := strconv.ParseUint(claims.Subject, 10, 64)
		if err != nil {
			utils.Error(c, http.StatusUnauthorized, "subject token tidak valid")
			c.Abort()
			return
		}
		c.Set("user_id", uint(parseID))
		c.Set("role", claims.Role)
		c.Set("email", claims.Email)
		c.Next()
	}
}

func RequireRoles(roles ...string) gin.HandlerFunc {
	allowed := map[string]bool{models.RoleAdmin: false}
	for _, role := range roles {
		allowed[role] = true
	}
	allowed[models.RoleAdmin] = true

	return func(c *gin.Context) {
		role := utils.AuthRole(c)
		if !allowed[role] {
			utils.Error(c, http.StatusForbidden, "role tidak punya akses ke endpoint ini")
			c.Abort()
			return
		}
		c.Next()
	}
}

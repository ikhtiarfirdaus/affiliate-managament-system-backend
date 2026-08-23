package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv         string
	Port           string
	DatabaseURL    string
	DBHost         string
	DBPort         string
	DBUser         string
	DBPassword     string
	DBName         string
	JWTSecret      string
	JWTIssuer      string
	TokenTTL       time.Duration
	AutoMigrate    bool
	SeedData       bool
	SeedAdminName  string
	SeedAdminEmail string
	SeedAdminPass  string
	UploadMaxMB    int64
	AllowedOrigins []string
}

func Load() Config {
	return Config{
		AppEnv:         getEnv("APP_ENV", "development"),
		Port:           getEnv("PORT", "8083"),
		DatabaseURL:    os.Getenv("DATABASE_URL"),
		DBHost:         getEnv("DB_HOST", "localhost"),
		DBPort:         getEnv("DB_PORT", "3306"), // Default port MySQL
		DBUser:         getEnv("DB_USER", "root"), // Default user lokal MySQL
		DBPassword:     getEnv("DB_PASSWORD", ""), // Default password MySQL lokal (kosong)
		DBName:         getEnv("DB_NAME", "broodis_affiliate_analytics"),
		JWTSecret:      getEnv("JWT_SECRET", "change-this-secret-before-production"),
		JWTIssuer:      getEnv("JWT_ISSUER", "broodis-affiliate-analytics"),
		TokenTTL:       time.Duration(getInt("JWT_TTL_HOURS", 24)) * time.Hour,
		AutoMigrate:    getBool("AUTO_MIGRATE", true),
		SeedData:       getBool("SEED_DATA", true),
		SeedAdminName:  getEnv("SEED_ADMIN_NAME", "Ikhtiar"),
		SeedAdminEmail: getEnv("SEED_ADMIN_EMAIL", "adminbroodis@gmail.com"),
		SeedAdminPass:  getEnv("SEED_ADMIN_PASSWORD", "Yar2515!"),
		UploadMaxMB:    int64(getInt("UPLOAD_MAX_MB", 50)),
		AllowedOrigins: splitCSV(getEnv("ALLOWED_ORIGINS", "http://localhost:5173,http://localhost:3000,https://refinish-outwit-squint.ngrok-free.dev,https://affiliate-managament-system-fronten.vercel.app")),
	}
}

// Berubah menjadi MySQLDSN
func (c Config) MySQLDSN() string {
	if strings.TrimSpace(c.DatabaseURL) != "" {
		return c.DatabaseURL
	}
	return c.mysqlDSNForDatabase(c.DBName)
}

// Berubah untuk koneksi inisial MySQL (tanpa spesifik nama database, dipakai saat bikin database dari kodingan)
func (c Config) MySQLMasterDSN() string {
	return c.mysqlDSNForDatabase("")
}

// DSN Generator dengan format standar driver mysql GORM
func (c Config) mysqlDSNForDatabase(database string) string {
	// Format: user:password@tcp(host:port)/dbname?charset=utf8mb4&parseTime=True&loc=Local
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		c.DBUser,
		c.DBPassword,
		c.DBHost,
		c.DBPort,
		database,
	)
}

func getEnv(key string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func getBool(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

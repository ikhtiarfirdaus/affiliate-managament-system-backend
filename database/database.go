package database

import (
	"broodis-affiliate-analytics-system/config"
	"broodis-affiliate-analytics-system/models"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/mysql" // Driver MySQL
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newGormLogger builds a logger with a slow-query threshold.
func newGormLogger() logger.Interface {
	return logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             1500 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
		},
	)
}

func Connect(cfg config.Config) (*gorm.DB, error) {
	if strings.TrimSpace(cfg.DatabaseURL) == "" {
		if err := ensureDatabase(cfg); err != nil {
			return nil, err
		}
	}

	// Pakai cfg.MySQLDSN() dan mysql.Open
	db, err := gorm.Open(mysql.Open(cfg.MySQLDSN()), &gorm.Config{
		Logger: newGormLogger(),
		NowFunc: func() time.Time {
			return time.Now().UTC()
		},
	})
	if err != nil {
		return nil, fmt.Errorf("connect mysql: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("sql db handle: %w", err)
	}
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	return db, nil
}

func ensureDatabase(cfg config.Config) error {
	// Koneksi awal tanpa menyebutkan spesifik database (lewat MySQLMasterDSN)
	db, err := gorm.Open(mysql.Open(cfg.MySQLMasterDSN()), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return fmt.Errorf("connect master database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("master db handle: %w", err)
	}
	defer sqlDB.Close()

	// Query MySQL untuk membuat database secara aman jika belum ada
	stmt := fmt.Sprintf("CREATE DATABASE IF NOT EXISTS `%s`", cfg.DBName)
	if err := db.Exec(stmt).Error; err != nil {
		return fmt.Errorf("ensure database %s: %w", cfg.DBName, err)
	}
	return nil
}

func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(
		&models.User{},
		&models.Affiliate{},
		&models.Product{},
		&models.Import{},
		&models.ImportLog{},
		&models.Order{},
		&models.Live{},
		&models.Video{},
		&models.TierConfig{},
		&models.Setting{},
		&models.AffiliateOrderSummary{},
		&models.AffiliateVideoSummary{},
		&models.HeaderDirectory{},
	); err != nil {
		return err
	}
	return ensureSchemaCompatibility(db)
}

func ensureSchemaCompatibility(db *gorm.DB) error {
	// Kebutuhan ALTER TABLE manual untuk SQL Server (NVARCHAR MAX) dihapus
	// karena GORM di MySQL sudah otomatis menghandle tipe string menjadi varchar/text
	// berdasarkan struct tags.
	return nil
}

func SeedDefaults(db *gorm.DB, cfg config.Config) error {
	if err := seedAdmin(db, cfg); err != nil {
		return err
	}
	if err := seedTierConfigs(db); err != nil {
		return err
	}
	return seedSettings(db)
}

func seedAdmin(db *gorm.DB, cfg config.Config) error {
	var count int64
	if err := db.Model(&models.User{}).Where("email = ?", cfg.SeedAdminEmail).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(cfg.SeedAdminPass), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	user := models.User{
		Name:         cfg.SeedAdminName,
		Email:        cfg.SeedAdminEmail,
		PasswordHash: string(hash),
		Role:         models.RoleAdmin,
		Active:       true,
	}
	if err := db.Create(&user).Error; err != nil {
		return err
	}
	log.Printf("seeded admin user: %s", cfg.SeedAdminEmail)
	return nil
}

func seedTierConfigs(db *gorm.DB) error {
	defaults := []models.TierConfig{
		{Period: models.TierPeriodWeekly, Name: "Top", MinGMV: 10000000, MaxGMV: nil, SortOrder: 1},
		{Period: models.TierPeriodWeekly, Name: "Mid", MinGMV: 5000000, MaxGMV: floatPtr(9999999.99), SortOrder: 2},
		{Period: models.TierPeriodWeekly, Name: "Micro", MinGMV: 2000000, MaxGMV: floatPtr(4999999.99), SortOrder: 3},
		{Period: models.TierPeriodWeekly, Name: "Nano", MinGMV: 0, MaxGMV: floatPtr(1999999.99), SortOrder: 4},
		{Period: models.TierPeriodMonthly, Name: "Top", MinGMV: 100000000, MaxGMV: nil, SortOrder: 1},
		{Period: models.TierPeriodMonthly, Name: "Mid", MinGMV: 50000000, MaxGMV: floatPtr(99999999.99), SortOrder: 2},
		{Period: models.TierPeriodMonthly, Name: "Micro", MinGMV: 20000000, MaxGMV: floatPtr(49999999.99), SortOrder: 3},
		{Period: models.TierPeriodMonthly, Name: "Nano", MinGMV: 0, MaxGMV: floatPtr(19999999.99), SortOrder: 4},
	}

	for _, item := range defaults {
		var count int64
		if err := db.Model(&models.TierConfig{}).
			Where("period = ? AND name = ?", item.Period, item.Name).
			Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			if err := db.Create(&item).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func seedSettings(db *gorm.DB) error {
	defaults := []models.Setting{
		{Key: "import.allowed_extensions", Value: ".xlsx,.xlsm"},
		{Key: "dashboard.default_period", Value: "weekly"},
	}
	for _, item := range defaults {
		var count int64
		// MySQL menggunakan backtick (`) untuk column name yang merupakan reserved keyword seperti key
		if err := db.Model(&models.Setting{}).Where("`key` = ?", item.Key).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			if err := db.Create(&item).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func floatPtr(value float64) *float64 {
	return &value
}

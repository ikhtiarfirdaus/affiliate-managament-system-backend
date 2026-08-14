package services

import (
	"broodis-affiliate-analytics-system/models"
	"context"

	"gorm.io/gorm"
)

type SettingsService struct {
	db *gorm.DB
}

func NewSettingsService(db *gorm.DB) *SettingsService {
	return &SettingsService{db: db}
}

func (s *SettingsService) ListTiers(ctx context.Context) ([]models.TierConfig, error) {
	var rows []models.TierConfig
	err := s.db.WithContext(ctx).Order("period ASC, sort_order ASC").Find(&rows).Error
	return rows, err
}

func (s *SettingsService) ReplaceTiers(ctx context.Context, rows []models.TierConfig) ([]models.TierConfig, error) {
	returned := []models.TierConfig{}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i := range rows {
			rows[i].ID = 0
			if rows[i].SortOrder == 0 {
				rows[i].SortOrder = i + 1
			}
		}
		if err := tx.Where("1 = 1").Delete(&models.TierConfig{}).Error; err != nil {
			return err
		}
		if len(rows) > 0 {
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		return tx.Order("period ASC, sort_order ASC").Find(&returned).Error
	})
	return returned, err
}

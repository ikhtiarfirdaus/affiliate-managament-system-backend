package models

import "time"

type HeaderDirectory struct {
	ID          uint      `gorm:"primaryKey"`
	TargetField string    `gorm:"type:varchar(100);uniqueIndex" json:"target_field"`
	Aliases     string    `gorm:"type:text" json:"aliases"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

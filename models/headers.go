package models

type HeaderDirectory struct {
	ID          uint   `gorm:"primaryKey"`
	TargetField string `gorm:"type:varchar(100);uniqueIndex" json:"target_field"`
	Aliases     string `gorm:"type:text" json:"aliases"`
}

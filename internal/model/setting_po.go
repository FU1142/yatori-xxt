package model

import "time"

type SettingPO struct {
	Key       string    `gorm:"primaryKey;column:key"`
	Value     string    `gorm:"not null;default:'';column:value"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (SettingPO) TableName() string {
	return "settings"
}

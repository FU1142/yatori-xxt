package model

import "github.com/yatori-dev/yatori-xxt/internal/config"

type SettingPO struct {
	ID               int `gorm:"primaryKey;autoIncrement:false;check:id = 1"`
	ActiveID         string
	config.AppConfig `gorm:"embedded"`
}

func (SettingPO) TableName() string { return "settings" }

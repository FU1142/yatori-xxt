package model

import (
	"net/http"
	"time"
)

type AccountPO struct {
	Cookies        []CookiePO `gorm:"foreignKey:AccountID;constraint:OnDelete:CASCADE" json:"-"`
	ID             string     `gorm:"primaryKey;column:id" json:"id"`
	AccountType    string     `gorm:"not null;column:account_type" json:"accountType"`
	Account        string     `gorm:"not null;index;column:account" json:"account"`
	Password       string     `gorm:"not null;default:'';column:password" json:"-"`
	PlatformUserID string     `gorm:"not null;default:'';column:platform_user_id" json:"-"`

	SessionUpdatedAt *time.Time `gorm:"column:session_updated_at" json:"-"`
	Name             string     `gorm:"column:name" json:"name"`
	AvatarURL        string     `gorm:"column:avatar_url" json:"avatarUrl"`
	SchoolName       string     `gorm:"column:school_name" json:"schoolName"`

	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updatedAt"`
}

func (AccountPO) TableName() string {
	return "accounts"
}

type CookiePO struct {
	AccountID string `gorm:"primaryKey"`
	Position  int    `gorm:"primaryKey;autoIncrement:false"`
	Name      string
	Value     string
	Domain    string
	Path      string
	Expires   time.Time
	MaxAge    int
	Secure    bool
	HTTPOnly  bool
	SameSite  http.SameSite
}

func (CookiePO) TableName() string { return "cookies" }

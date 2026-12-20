package model

import "time"

type AccountPO struct {
	ID                string     `gorm:"primaryKey;column:id" json:"id"`
	AccountType       string     `gorm:"not null;index:idx_accounts_type_platform_user,priority:1;column:account_type" json:"accountType"`
	Account           string     `gorm:"not null;index;column:account" json:"account"`
	Password          string     `gorm:"not null;default:'';column:password" json:"-"`
	PlatformUserID    string     `gorm:"not null;default:'';column:platform_user_id" json:"-"`
	SessionCookies    string     `gorm:"not null;default:'';column:session_cookies" json:"-"`
	SessionUpdatedAt  *time.Time `gorm:"column:session_updated_at" json:"-"`
	Name              string     `gorm:"column:name" json:"name"`
	AvatarURL         string     `gorm:"column:avatar_url" json:"avatarUrl"`
	SchoolName        string     `gorm:"column:school_name" json:"schoolName"`
	CoursesCustomJSON string     `gorm:"column:courses_custom_json" json:"coursesCustomJson"`
	CreatedAt         time.Time  `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt         time.Time  `gorm:"column:updated_at" json:"updatedAt"`
}

func (AccountPO) TableName() string {
	return "accounts"
}

package web

import "gorm.io/gorm"

var (
	GlobalDB        *gorm.DB
	UserActivityMap = make(map[string]*Activity)
)

// GetUserActivity 获取用户活动实例
func GetUserActivity(user UserPO) *Activity {
	return UserActivityMap[user.Uid]
}

// PutUserActivity 保存用户活动实例
func PutUserActivity(user UserPO, act *Activity) {
	UserActivityMap[user.Uid] = act
}

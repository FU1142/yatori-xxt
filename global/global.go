package global

import (
	"yatori-go-console/entity/pojo"
	"yatori-go-console/web/activity"

	"gorm.io/gorm"
)

var GlobalDB *gorm.DB //数据库挂载

var AccountTypeStr = map[string]string{
	"XUEXITONG": "学习通",
}

// key的值为uuid
var UserActivityMap = make(map[string]*activity.Activity) //

// 获取UserActivity
func GetUserActivity(user pojo.UserPO) *activity.Activity {
	return UserActivityMap[user.Uid]
}

// 添加UserActivity
func PutUserActivity(user pojo.UserPO, activity *activity.Activity) {
	UserActivityMap[user.Uid] = activity
}

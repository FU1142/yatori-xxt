package web

import (
	"errors"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// SqliteInit 初始化 Sqlite
func SqliteInit() (*gorm.DB, error) {
	db, err := gorm.Open(sqlite.Open("yatori.db"), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	if err = db.AutoMigrate(&UserPO{}); err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)
	return db, nil
}

// InsertUser 插入用户
func InsertUser(db *gorm.DB, user *UserPO) error {
	if err := db.Create(&user).Error; err != nil {
		return errors.New("插入数据失败: " + err.Error())
	}
	return nil
}

// DeleteUser 删除指定条件用户
func DeleteUser(db *gorm.DB, cond *UserPO) error {
	det := db.Model(&UserPO{})
	if cond.Uid != "" {
		det = det.Where("uid = ?", cond.Uid)
	}
	if cond.AccountType != "" {
		det = det.Where("account_type = ?", cond.AccountType)
	}
	if cond.Account != "" {
		det = det.Where("account = ?", cond.Account)
	}
	if err := det.Delete(&UserPO{}).Error; err != nil {
		return errors.New("删除用户失败: " + err.Error())
	}
	return nil
}

// QueryUsers 分页查询学习通用户
func QueryUsers(db *gorm.DB, page, pageSize int) ([]UserPO, int64, error) {
	var users []UserPO
	var total int64

	if err := db.Model(&UserPO{}).Where("account_type = ?", "XUEXITONG").Count(&total).Error; err != nil {
		return nil, 0, errors.New("统计用户总数失败: " + err.Error())
	}

	offset := (page - 1) * pageSize
	if err := db.
		Where("account_type = ?", "XUEXITONG").
		Limit(pageSize).
		Offset(offset).
		Order("uid ASC").
		Find(&users).Error; err != nil {
		return nil, 0, errors.New("查询用户失败: " + err.Error())
	}

	return users, total, nil
}

// QueryUser 查询单个用户
func QueryUser(db *gorm.DB, cond UserPO) (*UserPO, error) {
	var user UserPO
	query := db.Model(&UserPO{})

	if cond.Uid != "" {
		query = query.Where("uid = ?", cond.Uid)
	}
	if cond.AccountType != "" {
		query = query.Where("account_type = ?", cond.AccountType)
	}
	if cond.Account != "" {
		query = query.Where("account = ?", cond.Account)
	}
	if cond.Password != "" {
		query = query.Where("password = ?", cond.Password)
	}

	if err := query.First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("用户不存在")
		}
		return nil, errors.New("查询用户失败: " + err.Error())
	}

	return &user, nil
}

// UpdateUser 修改指定 UID 用户信息
func UpdateUser(db *gorm.DB, uid string, updateData map[string]interface{}) error {
	if uid == "" {
		return errors.New("更新失败: UID 不能为空")
	}
	if err := db.Model(&UserPO{}).
		Where("uid = ?", uid).
		Updates(updateData).Error; err != nil {
		return errors.New("更新用户失败: " + err.Error())
	}
	return nil
}

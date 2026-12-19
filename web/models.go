package web

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"yatori-go-console/config"
)

// UserPO 用户实体类
type UserPO struct {
	Uid            string `gorm:"not null;primaryKey" json:"uid"`
	AccountType    string `gorm:"not null;column:account_type" json:"accountType"`
	Account        string `gorm:"not null;column:account" json:"account"`
	Password       string `gorm:"not null;column:password" json:"password"`
	UserConfigJson string `gorm:"not null;column:user_config_json" json:"userConfigJson"`
}

type StringArray []string

func (s StringArray) Value() (driver.Value, error) {
	return json.Marshal(s)
}

func (s *StringArray) Scan(value interface{}) error {
	bytes, ok := value.([]byte)
	if !ok {
		return fmt.Errorf("value is not []byte: %T", value)
	}
	return json.Unmarshal(bytes, s)
}

// UserConfigTurnEntity 用户配置信息json转实体
func (po *UserPO) UserConfigTurnEntity() config.User {
	user := config.User{}
	if err := json.Unmarshal([]byte(po.UserConfigJson), &user); err != nil {
		panic(err)
	}
	return user
}

type Response struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

type AddAccountRequest struct {
	AccountType string `json:"accountType"`
	Account     string `json:"account"`
	Password    string `json:"password"`
}

type DeleteAccountRequest struct {
	Uid         string `json:"uid"`
	AccountType string `json:"accountType"`
	Account     string `json:"account"`
	Password    string `json:"password"`
}

type AccountLoginCheckRequest struct {
	Uid         string `json:"uid"`
	AccountType string `json:"accountType"`
	Account     string `json:"account"`
	Password    string `json:"password"`
}

type CourseInformResponse struct {
	CourseId   string  `json:"courseId"`
	CourseName string  `json:"courseName"`
	Instructor string  `json:"instructor"`
	Progress   float32 `json:"progress"`
}

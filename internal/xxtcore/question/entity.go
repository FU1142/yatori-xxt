package question

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

type Question struct {
	Md5     string      `gorm:"column:md5" json:"md5"`
	Type    string      `gorm:"column:type" json:"type"`
	Content string      `gorm:"column:content" json:"content"`
	Options StringArray `gorm:"column:options" json:"options"`
	Answers StringArray `gorm:"column:answers;type:TEXT" json:"answers"`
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

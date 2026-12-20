package model

import "time"

type TaskPointCompletionPO struct {
	TaskID    string    `gorm:"primaryKey;column:task_id"`
	PointHash string    `gorm:"primaryKey;column:point_hash"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func (TaskPointCompletionPO) TableName() string { return "task_point_completions" }

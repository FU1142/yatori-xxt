package model

import "time"

const (
	TaskStatusPending  = "pending"
	TaskStatusRunning  = "running"
	TaskStatusStopping = "stopping"
	TaskStatusStopped  = "stopped"
	TaskStatusSuccess  = "success"
	TaskStatusFailed   = "failed"
)

type TaskPO struct {
	ID                       string     `gorm:"primaryKey;column:id" json:"id"`
	AccountID                string     `gorm:"not null;index;column:account_id" json:"accountId"`
	Status                   string     `gorm:"not null;index;column:status" json:"status"`
	AutoResume               bool       `gorm:"not null;column:auto_resume" json:"autoResume"`
	ManuallyStopped          bool       `gorm:"not null;default:false;column:manually_stopped" json:"-"`
	ConfigSnapshotJSON       string     `gorm:"not null;column:config_snapshot_json" json:"-"`
	StartedAt                *time.Time `gorm:"column:started_at" json:"startedAt"`
	StoppedAt                *time.Time `gorm:"column:stopped_at" json:"stoppedAt"`
	TargetsPendingValidation bool       `gorm:"not null;default:false" json:"-"`
	ErrorMessage             string     `gorm:"column:error_message" json:"errorMessage"`
	ProgressSnapshotJSON     string     `gorm:"column:progress_snapshot_json" json:"-"`
	ProgressSummaryJSON      string     `gorm:"not null;default:'';column:progress_summary_json" json:"-"`
	TaskKind                 string     `gorm:"not null;default:'';column:task_kind" json:"-"`
	CourseNamesJSON          string     `gorm:"not null;default:'[]';column:course_names_json" json:"-"`
	CourseIdentifiersJSON    string     `gorm:"not null;default:'[]';column:course_identifiers_json" json:"-"`
	UnitCheckpointJSON       string     `gorm:"not null;default:'';column:unit_checkpoint_json" json:"-"`
	MetricsRecorded          bool       `gorm:"not null;default:false;column:metrics_recorded" json:"-"`
	TaskPointsEnabled        bool       `gorm:"not null;default:false;column:task_points_enabled" json:"-"`
	CompletedTaskPoints      int64      `gorm:"not null;default:0;column:completed_task_points" json:"-"`
	ActiveMilliseconds       int64      `gorm:"not null;default:0;column:active_milliseconds" json:"-"`
	MetricsActiveSince       *time.Time `gorm:"column:metrics_active_since" json:"-"`
	CreatedAt                time.Time  `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt                time.Time  `gorm:"column:updated_at" json:"updatedAt"`
}

func (TaskPO) TableName() string {
	return "tasks"
}

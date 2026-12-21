package task

import (
	"encoding/json"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"log"
	"slices"
	"strings"
)

func SetTaskMetadata(task *model.TaskPO, user config.User) {
	if task == nil {
		return
	}
	task.TaskKind = strings.TrimSpace(user.TaskKind)
	selection := taskMetadataSelection(user)
	task.CourseNamesJSON, task.CourseIdentifiersJSON = encodeCourseMetadata(selection.keys, selection.names)
}

func taskMetadataSelection(user config.User) taskCourseSelection {
	selection := fallbackTaskCourseSelection(user)
	for _, target := range user.TaskTargets {
		if key := strings.TrimSpace(target.ClassID); key != "" {
			selection.keys[key] = struct{}{}
		}
	}
	return selection
}

func encodeCourseMetadata(keys map[string]struct{}, names map[string]string) (string, string) {
	courseNames := (taskCourseSelection{names: names}).CourseNames()
	if courseNames == nil {
		courseNames = []string{}
	}
	courseNames = slices.Compact(courseNames)
	identifiers := make([]string, 0, len(keys))
	for key := range keys {
		if key = strings.TrimSpace(key); key != "" {
			identifiers = append(identifiers, key)
		}
	}
	slices.Sort(identifiers)
	identifiers = slices.Compact(identifiers)
	namesJSON, _ := json.Marshal(courseNames)
	identifiersJSON, _ := json.Marshal(identifiers)
	return string(namesJSON), string(identifiersJSON)
}

func courseMetadataFromProgress(courses map[string]courseUnitProgress) (map[string]struct{}, map[string]string) {
	keys := make(map[string]struct{}, len(courses))
	names := make(map[string]string, len(courses))
	for key, course := range courses {
		keys[key] = struct{}{}
		names[key] = course.CourseName
	}
	return keys, names
}

func (m *Manager) BackfillTaskMetadata() error {
	if m == nil || m.db == nil {
		return nil
	}
	lastID := ""
	for {
		var tasks []model.TaskPO
		query := m.db.Select("id", "config_snapshot_json", "progress_snapshot_json", "progress_summary_json", "task_kind", "course_names_json", "course_identifiers_json").
			Where("task_kind = '' OR course_names_json = '[]' OR course_identifiers_json = '[]' OR (progress_summary_json = '' AND progress_snapshot_json <> '')")
		if lastID != "" {
			query = query.Where("id > ?", lastID)
		}
		if err := query.Order("id ASC").Limit(8).Find(&tasks).Error; err != nil {
			return err
		}
		if len(tasks) == 0 {
			return nil
		}
		for _, row := range tasks {
			updates := map[string]any{}
			var snapshot struct {
				ProgressView
				CourseUnits map[string]struct {
					CourseName string `json:"courseName"`
				} `json:"courseUnits"`
			}
			hasSnapshot := row.ProgressSnapshotJSON != ""
			if hasSnapshot {
				if err := json.Unmarshal([]byte(row.ProgressSnapshotJSON), &snapshot); err != nil {
					log.Printf("任务 %s 进度损坏，跳过进度回填: %v", row.ID, err)
					hasSnapshot = false
					snapshot.CourseUnits = nil
					snapshot.CurrentCourse = ""
				}
			}
			if row.TaskKind == "" || row.CourseNamesJSON == "[]" || row.CourseIdentifiersJSON == "[]" {
				user, err := m.taskConfig(row)
				if err != nil {
					log.Printf("任务 %s 配置损坏，跳过配置回填: %v", row.ID, err)
				} else if row.TaskKind == "" {
					updates["task_kind"] = strings.TrimSpace(user.TaskKind)
				}
				selection := taskMetadataSelection(user)
				for key, course := range snapshot.CourseUnits {
					selection.keys[key] = struct{}{}
					if course.CourseName != "" {
						selection.names[key] = course.CourseName
					}
				}
				names, ids := encodeCourseMetadata(selection.keys, selection.names)
				if names == "[]" && snapshot.CurrentCourse != "" {
					names, _ = encodeCourseMetadata(nil, map[string]string{"": snapshot.CurrentCourse})
				}
				if row.CourseNamesJSON == "[]" && names != "[]" {
					updates["course_names_json"] = names
				}
				if row.CourseIdentifiersJSON == "[]" && ids != "[]" {
					updates["course_identifiers_json"] = ids
				}
			}
			if row.ProgressSummaryJSON == "" && hasSnapshot {
				data, err := json.Marshal(snapshot.ProgressView)
				if err != nil {
					return fmt.Errorf("回填任务 %s 进度摘要: %w", row.ID, err)
				}
				updates["progress_summary_json"] = string(data)
			}
			if len(updates) > 0 {
				if err := m.db.Model(&model.TaskPO{}).Where("id = ?", row.ID).UpdateColumns(updates).Error; err != nil {
					return fmt.Errorf("回填任务 %s 元数据: %w", row.ID, err)
				}
			}
		}
		lastID = tasks[len(tasks)-1].ID
	}
}

func isSupportedTaskKind(kind string) bool {
	switch strings.TrimSpace(kind) {
	case config.TaskKindTaskPoints, config.TaskKindWorks, config.TaskKindExams:
		return true
	default:
		return false
	}
}

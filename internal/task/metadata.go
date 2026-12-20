package task

import (
	"encoding/json"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/model"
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
	nameSet := map[string]struct{}{}
	identifiers := make([]string, 0, len(keys))
	for key := range keys {
		if key = strings.TrimSpace(key); key != "" {
			identifiers = append(identifiers, key)
		}
	}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" && !isInternalCourseID(name) {
			nameSet[name] = struct{}{}
		}
	}
	courseNames := make([]string, 0, len(nameSet))
	for name := range nameSet {
		courseNames = append(courseNames, name)
	}
	slices.Sort(courseNames)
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
			metadataChanged := false
			if row.TaskKind == "" || row.CourseNamesJSON == "[]" || row.CourseIdentifiersJSON == "[]" {
				var user config.User
				_ = json.Unmarshal([]byte(row.ConfigSnapshotJSON), &user)
				configMetadata := model.TaskPO{}
				SetTaskMetadata(&configMetadata, user)
				if row.TaskKind == "" {
					row.TaskKind = configMetadata.TaskKind
					metadataChanged = true
				}
				selection := taskMetadataSelection(user)
				keys, names := selection.keys, selection.names
				var snapshot struct {
					ProgressView
					CourseUnits map[string]struct {
						CourseName string `json:"courseName"`
					} `json:"courseUnits"`
				}
				if json.Unmarshal([]byte(row.ProgressSnapshotJSON), &snapshot) == nil {
					for key, course := range snapshot.CourseUnits {
						keys[key] = struct{}{}
						if course.CourseName != "" {
							names[key] = course.CourseName
						}
					}
					courseNamesJSON, identifiersJSON := encodeCourseMetadata(keys, names)
					if courseNamesJSON == "[]" {
						if name := strings.TrimSpace(snapshot.CurrentCourse); name != "" && !isInternalCourseID(name) {
							courseNamesJSON, _ = encodeCourseMetadata(nil, map[string]string{name: name})
						}
					}
					if row.CourseNamesJSON == "[]" && courseNamesJSON != "[]" {
						row.CourseNamesJSON = courseNamesJSON
						metadataChanged = true
					}
					if row.CourseIdentifiersJSON == "[]" && identifiersJSON != "[]" {
						row.CourseIdentifiersJSON = identifiersJSON
						metadataChanged = true
					}
				}
				if row.CourseNamesJSON == "[]" && configMetadata.CourseNamesJSON != "[]" {
					row.CourseNamesJSON = configMetadata.CourseNamesJSON
					metadataChanged = true
				}
				if row.CourseIdentifiersJSON == "[]" && configMetadata.CourseIdentifiersJSON != "[]" {
					row.CourseIdentifiersJSON = configMetadata.CourseIdentifiersJSON
					metadataChanged = true
				}
			}
			if metadataChanged {
				updates["task_kind"] = row.TaskKind
				updates["course_names_json"] = row.CourseNamesJSON
				updates["course_identifiers_json"] = row.CourseIdentifiersJSON
			}
			if row.ProgressSummaryJSON == "" && row.ProgressSnapshotJSON != "" {
				var summary ProgressView
				if json.Unmarshal([]byte(row.ProgressSnapshotJSON), &summary) == nil {
					data, err := json.Marshal(summary)
					if err != nil {
						return fmt.Errorf("回填任务 %s 进度摘要: %w", row.ID, err)
					}
					updates["progress_summary_json"] = string(data)
				}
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

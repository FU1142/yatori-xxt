package task

import (
	"encoding/json"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	courseselect "github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"sort"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type taskCourseSelection struct {
	keys  map[string]struct{}
	names map[string]string
}

func taskCourseSelectionFromShared(selection courseselect.Selection) taskCourseSelection {
	return taskCourseSelection{keys: selection.Keys, names: selection.Names}
}

func (s taskCourseSelection) CourseNames() []string {
	if len(s.names) == 0 {
		return nil
	}
	names := make([]string, 0, len(s.names))
	for _, name := range s.names {
		name = strings.TrimSpace(name)
		if name == "" || isInternalCourseID(name) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func isInternalCourseID(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func courseDisplayName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || isInternalCourseID(name) {
		return "课程名称不可用"
	}
	return name
}

func selectTaskCourses(courses []aggregation.Course, custom config.CoursesCustom) taskCourseSelection {
	items := make([]courseselect.Course, 0, len(courses))
	for _, item := range courses {
		items = append(items, courseselect.Course{Key: item.Key, Name: item.CourseName})
	}
	return taskCourseSelectionFromShared(courseselect.NewSelection(items, custom.IncludeCourses, custom.ExcludeCourses))
}

func taskTargetCourseSelection(catalog []aggregation.Course, targets []config.TaskTarget) (taskCourseSelection, []aggregation.Course) {
	selection := taskCourseSelection{keys: make(map[string]struct{}, len(targets)), names: make(map[string]string, len(targets))}
	for _, target := range targets {
		selection.keys[normalizeCourseText(target.ClassID)] = struct{}{}
	}
	known := make(map[string]bool, len(catalog))
	for _, item := range catalog {
		key := normalizeCourseText(item.Key)
		known[key] = true
		if _, selected := selection.keys[key]; selected {
			selection.names[key] = item.CourseName
		}
	}
	for _, target := range targets {
		if !known[normalizeCourseText(target.ClassID)] {
			catalog = append(catalog, aggregation.Course{Key: target.ClassID})
		}
	}
	return selection, catalog
}

func normalizeCourseText(value string) string {
	return courseselect.Normalize(value)
}

func (m *Manager) courseConflictLocked(accountID, taskID string, courses taskCourseSelection) (string, string, bool) {
	if len(courses.keys) == 0 {
		return "", "", false
	}
	for runningTaskID, handle := range m.handles {
		if runningTaskID == taskID || handle.accountID != accountID {
			continue
		}
		if _, name, ok := overlappingCourse(courses, handle.courses); ok {
			return runningTaskID, courseDisplayName(name), true
		}
	}
	return "", "", false
}

func (m *Manager) databaseCourseConflict(accountID, taskID string, catalog []aggregation.Course, courses taskCourseSelection) (string, string, bool, error) {
	if len(courses.keys) == 0 {
		return "", "", false, nil
	}

	var tasks []model.TaskPO
	err := m.db.
		Where("account_id = ? AND id <> ? AND status IN ?", accountID, taskID, activeTaskStatuses()).
		Find(&tasks).Error
	if err != nil {
		return "", "", false, err
	}

	for _, task := range tasks {
		userConfig, err := m.taskConfig(task)
		if err != nil {
			return task.ID, "未知课程", true, nil
		}
		runningCourses := selectTaskCourses(catalog, userConfig.CoursesCustom)
		if _, name, ok := overlappingCourse(courses, runningCourses); ok {
			return task.ID, courseDisplayName(name), true, nil
		}
	}
	return "", "", false, nil
}

func overlappingCourse(left, right taskCourseSelection) (string, string, bool) {
	for key := range left.keys {
		if _, exists := right.keys[key]; !exists {
			continue
		}
		name := left.names[key]
		if name == "" {
			name = right.names[key]
		}
		return key, name, true
	}
	return "", "", false
}

func (m *Manager) ProcessingCourses(accountID string) map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()

	processing := map[string]string{}
	for taskID, handle := range m.handles {
		if handle.accountID != accountID {
			continue
		}
		for key := range handle.courses.keys {
			if _, exists := processing[key]; exists {
				continue
			}
			processing[key] = taskID
		}
	}
	return processing
}

func (m *Manager) taskResultCourseNames(task model.TaskPO) []string {
	var names []string
	if json.Unmarshal([]byte(task.CourseNamesJSON), &names) == nil && len(names) > 0 {
		return names
	}
	return m.taskResultCourseSelection(task).CourseNames()
}

func (m *Manager) TaskCourseNames(task model.TaskPO) []string {
	if m == nil {
		return nil
	}
	return m.taskResultCourseNames(task)
}

func (m *Manager) taskResultCourseSelection(task model.TaskPO) taskCourseSelection {
	m.mu.Lock()
	if handle := m.handles[task.ID]; handle != nil {
		selection := handle.courses
		m.mu.Unlock()
		if len(selection.names) > 0 {
			return selection
		}
	} else {
		m.mu.Unlock()
	}
	var snapshot progressSnapshot
	if json.Unmarshal([]byte(task.ProgressSnapshotJSON), &snapshot) == nil {
		selection := taskCourseSelection{keys: map[string]struct{}{}, names: map[string]string{}}
		for key, course := range snapshot.CourseUnits {
			selection.keys[key] = struct{}{}
			selection.names[key] = course.CourseName
		}
		if len(selection.CourseNames()) > 0 {
			return selection
		}
	} else {
		snapshot = progressSnapshot{}
	}
	if userConfig, err := m.taskConfig(task); err == nil {
		selection := fallbackTaskCourseSelection(userConfig)
		if len(selection.CourseNames()) > 0 {
			return selection
		}
	}
	name := strings.TrimSpace(snapshot.CurrentCourse)
	if name == "" || isInternalCourseID(name) {
		return taskCourseSelection{}
	}
	return taskCourseSelection{names: map[string]string{name: name}}
}

func (m *Manager) resolveTaskCourseSelectionWithAccount(accountID string, user config.User) (taskCourseSelection, []aggregation.Course, error) {
	courses, err := m.courseService.PullCourses(accountID, user)
	if err != nil {
		return taskCourseSelection{}, nil, err
	}
	return selectTaskCourses(courses, user.CoursesCustom), courses, nil
}

func fallbackTaskCourseSelection(user config.User) taskCourseSelection {
	selection := taskCourseSelection{
		keys:  map[string]struct{}{},
		names: map[string]string{},
	}
	knownClassIDs := map[string]struct{}{}
	for _, item := range user.CoursesCustom.CoursesSettings {
		name := strings.TrimSpace(item.Name)
		classID := normalizeCourseText(item.ClassID)
		if name == "" && classID == "" {
			continue
		}
		if classID != "" {
			knownClassIDs[classID] = struct{}{}
			selection.keys[classID] = struct{}{}
			if name != "" && normalizeCourseText(name) != classID && !isInternalCourseID(name) {
				selection.names[classID] = name
			}
		} else {
			if !isInternalCourseID(name) {
				selection.names[name] = name
			}
		}
	}
	for _, value := range user.CoursesCustom.IncludeCourses {
		name := strings.TrimSpace(value)
		if name == "" {
			continue
		}
		if _, exists := knownClassIDs[normalizeCourseText(name)]; exists {
			continue
		}
		key := normalizeCourseText(name)
		selection.keys[key] = struct{}{}
		if !isInternalCourseID(name) {
			selection.names[key] = name
		}
	}
	return selection
}

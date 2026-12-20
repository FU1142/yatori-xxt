package task

import (
	"encoding/json"
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

type ProgressView struct {
	TotalUnits           int        `json:"totalUnits"`
	CompletedUnits       int        `json:"completedUnits"`
	FailedUnits          int        `json:"failedUnits"`
	UnresolvedUnits      int        `json:"unresolvedUnits"`
	UnfinishedUnits      int        `json:"unfinishedUnits,omitempty"`
	FailedTaskPoints     int        `json:"failedTaskPoints,omitempty"`
	FailedWorks          int        `json:"failedWorks,omitempty"`
	FailedExams          int        `json:"failedExams,omitempty"`
	UnresolvedTaskPoints int        `json:"unresolvedTaskPoints,omitempty"`
	UnresolvedWorks      int        `json:"unresolvedWorks,omitempty"`
	UnresolvedExams      int        `json:"unresolvedExams,omitempty"`
	CurrentCourse        string     `json:"currentCourse"`
	CurrentChapter       string     `json:"currentChapter"`
	CurrentKind          string     `json:"currentKind"`
	CurrentTitle         string     `json:"currentTitle"`
	Message              string     `json:"message"`
	UpdatedAt            *time.Time `json:"updatedAt,omitempty"`
}

type ProgressHub struct {
	mu            sync.Mutex
	persistLocks  sync.Map
	items         map[string]ProgressView
	courseUnits   map[string]map[string]courseUnitProgress
	snapshotDirty map[string]bool
	db            *gorm.DB
}

type courseUnitProgress struct {
	CourseName           string                         `json:"courseName,omitempty"`
	Total                int                            `json:"total"`
	Completed            int                            `json:"completed"`
	Failed               int                            `json:"failed"`
	Unresolved           int                            `json:"unresolved"`
	Unfinished           int                            `json:"unfinished,omitempty"`
	FailedTaskPoints     int                            `json:"failedTaskPoints,omitempty"`
	FailedWorks          int                            `json:"failedWorks,omitempty"`
	FailedExams          int                            `json:"failedExams,omitempty"`
	UnresolvedTaskPoints int                            `json:"unresolvedTaskPoints,omitempty"`
	UnresolvedWorks      int                            `json:"unresolvedWorks,omitempty"`
	UnresolvedExams      int                            `json:"unresolvedExams,omitempty"`
	CompletedUnits       []string                       `json:"completedUnits,omitempty"`
	FailedUnits          map[string]string              `json:"failedUnits,omitempty"`
	UnfinishedUnits      []string                       `json:"unfinishedUnits,omitempty"`
	UnitResults          map[string]activity.UnitResult `json:"unitResults,omitempty"`
}

type progressSnapshot struct {
	ProgressView
	CourseUnits map[string]courseUnitProgress `json:"courseUnits,omitempty"`
}

func NewProgressHub(db *gorm.DB) *ProgressHub {
	return &ProgressHub{
		items:         map[string]ProgressView{},
		courseUnits:   map[string]map[string]courseUnitProgress{},
		snapshotDirty: map[string]bool{},
		db:            db,
	}
}

func (h *ProgressHub) Start(taskID string) {
	if h == nil || taskID == "" {
		return
	}
	unlock := h.lockTask(taskID)
	defer unlock()
	now := time.Now()
	h.mu.Lock()
	item := ProgressView{
		Message:   "任务启动",
		UpdatedAt: &now,
	}
	h.items[taskID] = item
	h.courseUnits[taskID] = map[string]courseUnitProgress{}
	h.mu.Unlock()
	h.persist(taskID, item, nil)
}

func (h *ProgressHub) Restore(taskID string, status string) {
	if h == nil || taskID == "" {
		return
	}
	unlock := h.lockTask(taskID)
	defer unlock()
	item, courseUnits, found := h.loadPersisted(taskID, status)
	if !found {
		return
	}
	h.mu.Lock()
	if _, exists := h.items[taskID]; !exists {
		h.items[taskID] = item
		h.courseUnits[taskID] = courseUnits
	}
	h.mu.Unlock()
}

func (h *ProgressHub) Reload(taskID string, status string) {
	unlock := h.lockTask(taskID)
	defer unlock()
	item, courseUnits, found := h.loadPersisted(taskID, status)
	if !found {
		return
	}
	h.mu.Lock()
	h.items[taskID] = item
	h.courseUnits[taskID] = courseUnits
	h.mu.Unlock()
}

func (h *ProgressHub) Update(taskID string, update activity.ProgressUpdate) {
	if h == nil || taskID == "" {
		return
	}
	unlock := h.lockTask(taskID)
	defer unlock()
	now := time.Now()
	h.mu.Lock()
	item := cloneTaskProgress(h.items[taskID])
	fullSnapshot := update.CourseFinished || update.UnitResult != nil
	if update.CourseKey != "" && strings.TrimSpace(update.CurrentCourse) != "" {
		courses := h.courseUnits[taskID]
		if courses == nil {
			courses = map[string]courseUnitProgress{}
			h.courseUnits[taskID] = courses
		}
		course := courses[update.CourseKey]
		fullSnapshot = fullSnapshot || course.CourseName != strings.TrimSpace(update.CurrentCourse)
		course.CourseName = strings.TrimSpace(update.CurrentCourse)
		courses[update.CourseKey] = course
	}
	countsChanged := update.TotalUnits > 0 && courseProgressCountsChanged(h.courseUnits[taskID][update.CourseKey], update)
	if (countsChanged || update.CourseFinished || update.UnitResult != nil) && update.CourseKey != "" {
		fullSnapshot = true
		courses := h.courseUnits[taskID]
		if courses == nil {
			courses = map[string]courseUnitProgress{}
			h.courseUnits[taskID] = courses
		}
		course := courses[update.CourseKey]
		if course.UnitResults == nil {
			course.UnitResults = map[string]activity.UnitResult{}
		}
		if update.UnitResult != nil {
			course.UnitResults[update.UnitResult.Key] = *update.UnitResult
		}
		if update.TotalUnits > 0 || update.CourseFinished {
			course.Total = max(course.Total, update.TotalUnits)
			course.Completed = max(course.Completed, update.CompletedUnits)
			course.Failed = update.FailedUnits
			course.Unresolved = update.UnresolvedUnits
			course.Unfinished = update.UnfinishedUnits
			course.FailedTaskPoints = update.FailedTaskPoints
			course.FailedWorks = update.FailedWorks
			course.FailedExams = update.FailedExams
			course.UnresolvedTaskPoints = update.UnresolvedTaskPoints
			course.UnresolvedWorks = update.UnresolvedWorks
			course.UnresolvedExams = update.UnresolvedExams
		}
		if update.CourseFinished {
			for key, result := range course.UnitResults {
				if result.Status != "completed" && course.Failed == 0 && course.Unresolved == 0 && course.Unfinished == 0 {
					delete(course.UnitResults, key)
				}
			}
		}
		course.CompletedUnits = nil
		course.FailedUnits = map[string]string{}
		course.UnfinishedUnits = nil
		for key, result := range course.UnitResults {
			switch result.Status {
			case "completed":
				course.CompletedUnits = append(course.CompletedUnits, key)
			case "failed", "unresolved", "unfinished":
				course.FailedUnits[result.Kind+" "+result.Title] = result.Error
				if result.Status == "unfinished" {
					course.UnfinishedUnits = append(course.UnfinishedUnits, key)
				}
			}
		}
		course.Completed = max(course.Completed, len(course.CompletedUnits))
		course.Unfinished = max(course.Unfinished, len(course.UnfinishedUnits))
		course.Total = max(course.Total, course.Completed+course.Failed+course.Unresolved+course.Unfinished)
		if update.CourseFinished {
			course.Total = course.Completed + course.Failed + course.Unresolved + course.Unfinished
		}
		courses[update.CourseKey] = course
		item.TotalUnits = 0
		item.CompletedUnits = 0
		item.FailedUnits = 0
		item.UnresolvedUnits = 0
		item.UnfinishedUnits = 0
		item.FailedTaskPoints, item.FailedWorks, item.FailedExams = 0, 0, 0
		item.UnresolvedTaskPoints, item.UnresolvedWorks, item.UnresolvedExams = 0, 0, 0
		for _, course := range courses {
			item.TotalUnits += course.Total
			item.CompletedUnits += course.Completed
			item.FailedUnits += course.Failed
			item.UnresolvedUnits += course.Unresolved
			item.UnfinishedUnits += course.Unfinished
			var failedTaskPoints, failedWorks, failedExams, unresolvedTaskPoints, unresolvedWorks, unresolvedExams int
			for _, result := range course.UnitResults {
				category := classifyProgressUnit(result.Kind)
				if result.Status == "failed" {
					switch category {
					case progressUnitTaskPoint:
						failedTaskPoints++
					case progressUnitWork:
						failedWorks++
					case progressUnitExam:
						failedExams++
					}
				}
				if result.Status == "unresolved" {
					switch category {
					case progressUnitTaskPoint:
						unresolvedTaskPoints++
					case progressUnitWork:
						unresolvedWorks++
					case progressUnitExam:
						unresolvedExams++
					}
				}
			}
			item.FailedTaskPoints += max(course.FailedTaskPoints, failedTaskPoints)
			item.FailedWorks += max(course.FailedWorks, failedWorks)
			item.FailedExams += max(course.FailedExams, failedExams)
			item.UnresolvedTaskPoints += max(course.UnresolvedTaskPoints, unresolvedTaskPoints)
			item.UnresolvedWorks += max(course.UnresolvedWorks, unresolvedWorks)
			item.UnresolvedExams += max(course.UnresolvedExams, unresolvedExams)
		}
	} else if update.TotalUnits > 0 && update.CourseKey == "" {
		fullSnapshot = fullSnapshot || item.TotalUnits != update.TotalUnits || item.CompletedUnits != update.CompletedUnits ||
			item.FailedUnits != update.FailedUnits || item.UnresolvedUnits != update.UnresolvedUnits || item.UnfinishedUnits != update.UnfinishedUnits ||
			item.FailedTaskPoints != update.FailedTaskPoints || item.FailedWorks != update.FailedWorks || item.FailedExams != update.FailedExams ||
			item.UnresolvedTaskPoints != update.UnresolvedTaskPoints || item.UnresolvedWorks != update.UnresolvedWorks || item.UnresolvedExams != update.UnresolvedExams
		item.TotalUnits = update.TotalUnits
		item.CompletedUnits = update.CompletedUnits
		item.FailedUnits = update.FailedUnits
		item.UnresolvedUnits = update.UnresolvedUnits
		item.UnfinishedUnits = update.UnfinishedUnits
		item.FailedTaskPoints, item.FailedWorks, item.FailedExams = update.FailedTaskPoints, update.FailedWorks, update.FailedExams
		item.UnresolvedTaskPoints, item.UnresolvedWorks, item.UnresolvedExams = update.UnresolvedTaskPoints, update.UnresolvedWorks, update.UnresolvedExams
	}
	if update.CurrentCourse != "" {
		item.CurrentCourse = update.CurrentCourse
	}
	if update.ClearChapter {
		item.CurrentChapter = ""
	}
	if update.CurrentChapter != "" {
		item.CurrentChapter = update.CurrentChapter
	}
	if update.CurrentKind != "" {
		item.CurrentKind = update.CurrentKind
	}
	if update.CurrentTitle != "" {
		item.CurrentTitle = update.CurrentTitle
	}
	if update.Message != "" {
		item.Message = update.Message
	}
	item.UpdatedAt = &now
	h.items[taskID] = item
	courseUnits := h.courseUnits[taskID]
	h.mu.Unlock()
	if fullSnapshot {
		h.persist(taskID, item, courseUnits)
	} else {
		h.persistSummary(taskID, item)
	}
}

func courseProgressCountsChanged(course courseUnitProgress, update activity.ProgressUpdate) bool {
	return course.Total < update.TotalUnits || course.Completed < update.CompletedUnits ||
		course.Failed != update.FailedUnits || course.Unresolved != update.UnresolvedUnits || course.Unfinished != update.UnfinishedUnits ||
		course.FailedTaskPoints != update.FailedTaskPoints || course.FailedWorks != update.FailedWorks || course.FailedExams != update.FailedExams ||
		course.UnresolvedTaskPoints != update.UnresolvedTaskPoints || course.UnresolvedWorks != update.UnresolvedWorks || course.UnresolvedExams != update.UnresolvedExams
}

func cloneTaskProgress(item ProgressView) ProgressView {
	return item
}

func (h *ProgressHub) Finish(taskID string, status string, message string) {
	if h == nil || taskID == "" {
		return
	}
	unlock := h.lockTask(taskID)
	defer unlock()
	h.mu.Lock()
	_, exists := h.items[taskID]
	_, hasCourseUnits := h.courseUnits[taskID]
	h.mu.Unlock()
	if !exists || !hasCourseUnits {
		if item, courseUnits, found := h.loadPersisted(taskID, status); found {
			h.mu.Lock()
			if !exists {
				h.items[taskID] = item
			}
			h.courseUnits[taskID] = courseUnits
			h.mu.Unlock()
		}
	}
	now := time.Now()
	h.mu.Lock()
	item := h.items[taskID]
	if message != "" {
		item.Message = message
	} else {
		item.Message = "任务状态: " + status
	}
	item.UpdatedAt = &now
	h.items[taskID] = item
	courseUnits := h.courseUnits[taskID]
	h.mu.Unlock()
	if h.persist(taskID, item, courseUnits) {
		h.mu.Lock()
		delete(h.courseUnits, taskID)
		h.mu.Unlock()
	}
}

func (h *ProgressHub) Get(taskID string, status string) ProgressView {
	if h == nil {
		return ProgressView{}
	}
	h.mu.Lock()
	item, ok := h.items[taskID]
	if ok {
		item = cloneTaskProgress(item)
	}
	h.mu.Unlock()
	if !ok {
		if item, found := h.loadSummary(taskID); found {
			return item
		}
		if taskStatusActive(status) {
			return ProgressView{Message: "服务重启后等待进度恢复"}
		}
		return ProgressView{Message: "暂无进度"}
	}
	return item
}

func (h *ProgressHub) GetWithStored(taskID, status, stored string) ProgressView {
	if h == nil {
		return ProgressView{}
	}
	h.mu.Lock()
	item, ok := h.items[taskID]
	if ok {
		item = cloneTaskProgress(item)
	}
	h.mu.Unlock()
	if ok {
		return item
	}
	if stored != "" {
		var snapshot ProgressView
		if json.Unmarshal([]byte(stored), &snapshot) == nil {
			return snapshot
		}
	}
	if taskStatusActive(status) {
		return ProgressView{Message: "服务重启后等待进度恢复"}
	}
	return ProgressView{Message: "暂无进度"}
}

func (h *ProgressHub) GetCourseUnitsMap(taskID string) map[string]courseUnitProgress {
	if h == nil || taskID == "" {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return cloneCourseUnitProgress(h.courseUnits[taskID])
}

func (h *ProgressHub) lockTask(taskID string) func() {
	lock, _ := h.persistLocks.LoadOrStore(taskID, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (h *ProgressHub) persist(taskID string, item ProgressView, courseUnits map[string]courseUnitProgress) bool {
	if h == nil || h.db == nil || taskID == "" {
		return false
	}
	h.mu.Lock()
	h.snapshotDirty[taskID] = true
	h.mu.Unlock()
	data, err := json.Marshal(progressSnapshot{ProgressView: item, CourseUnits: courseUnits})
	if err != nil {
		return false
	}
	summary, err := json.Marshal(item)
	if err != nil {
		return false
	}
	updates := map[string]any{"progress_snapshot_json": string(data), "progress_summary_json": string(summary)}
	if len(courseUnits) > 0 {
		keys, names := courseMetadataFromProgress(courseUnits)
		courseNamesJSON, identifiersJSON := encodeCourseMetadata(keys, names)
		if courseNamesJSON != "[]" {
			updates["course_names_json"] = courseNamesJSON
		}
		updates["course_identifiers_json"] = identifiersJSON
	}
	if h.persistUpdates(taskID, item, updates) {
		h.mu.Lock()
		delete(h.snapshotDirty, taskID)
		h.mu.Unlock()
		return true
	}
	return false
}

func (h *ProgressHub) persistSummary(taskID string, item ProgressView) {
	if h == nil || h.db == nil || taskID == "" {
		return
	}
	h.mu.Lock()
	dirty := h.snapshotDirty[taskID]
	courseUnits := h.courseUnits[taskID]
	h.mu.Unlock()
	if dirty {
		h.persist(taskID, item, courseUnits)
		return
	}
	data, err := json.Marshal(item)
	if err != nil {
		return
	}
	h.persistUpdates(taskID, item, map[string]any{"progress_summary_json": string(data)})
}

func (h *ProgressHub) persistUpdates(taskID string, item ProgressView, updates map[string]any) bool {
	if err := h.db.Model(&model.TaskPO{}).Where("id = ?", taskID).Updates(updates).Error; err != nil {
		log.Printf("任务进度保存失败 task=%s: %v", taskID, err)
		return false
	}
	return true
}

type progressUnitCategory uint8

const (
	progressUnitUnknown progressUnitCategory = iota
	progressUnitTaskPoint
	progressUnitWork
	progressUnitExam
)

func classifyProgressUnit(kind string) progressUnitCategory {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "课程作业" || kind == "work" || kind == "works" {
		return progressUnitWork
	}
	if kind == "考试" || kind == "exam" || kind == "exams" {
		return progressUnitExam
	}
	switch kind {
	case "视频", "音频", "文档", "阅读", "作业", "章节测验", "章节测试", "章节任务点", "外链", "直播", "微课", "task_points":
		return progressUnitTaskPoint
	default:
		return progressUnitUnknown
	}
}

func (h *ProgressHub) loadPersisted(taskID string, status string) (ProgressView, map[string]courseUnitProgress, bool) {
	if h == nil || h.db == nil || taskID == "" {
		return ProgressView{}, nil, false
	}
	var task model.TaskPO
	if err := h.db.Select("progress_snapshot_json", "progress_summary_json").Where("id = ?", taskID).First(&task).Error; err != nil {
		return ProgressView{}, nil, false
	}
	if task.ProgressSnapshotJSON == "" {
		task.ProgressSnapshotJSON = task.ProgressSummaryJSON
	}
	if task.ProgressSnapshotJSON == "" {
		return ProgressView{}, nil, false
	}
	var snapshot progressSnapshot
	if err := json.Unmarshal([]byte(task.ProgressSnapshotJSON), &snapshot); err != nil {
		return ProgressView{}, nil, false
	}
	var summary ProgressView
	if task.ProgressSummaryJSON != "" && json.Unmarshal([]byte(task.ProgressSummaryJSON), &summary) == nil {
		snapshot.CurrentCourse = summary.CurrentCourse
		snapshot.CurrentChapter = summary.CurrentChapter
		snapshot.CurrentKind = summary.CurrentKind
		snapshot.CurrentTitle = summary.CurrentTitle
		snapshot.Message = summary.Message
		snapshot.UpdatedAt = summary.UpdatedAt
	}
	return snapshot.ProgressView, cloneCourseUnitProgress(snapshot.CourseUnits), true
}

func (h *ProgressHub) loadSummary(taskID string) (ProgressView, bool) {
	if h == nil || h.db == nil || taskID == "" {
		return ProgressView{}, false
	}
	var task model.TaskPO
	if err := h.db.Select("progress_summary_json").Where("id = ?", taskID).First(&task).Error; err != nil {
		return ProgressView{}, false
	}
	if task.ProgressSummaryJSON == "" {
		if err := h.db.Select("progress_snapshot_json").Where("id = ?", taskID).First(&task).Error; err != nil {
			return ProgressView{}, false
		}
		task.ProgressSummaryJSON = task.ProgressSnapshotJSON
	}
	var item ProgressView
	if task.ProgressSummaryJSON == "" || json.Unmarshal([]byte(task.ProgressSummaryJSON), &item) != nil {
		return ProgressView{}, false
	}
	return item, true
}

func cloneCourseUnitProgress(items map[string]courseUnitProgress) map[string]courseUnitProgress {
	if len(items) == 0 {
		return nil
	}
	cloned := make(map[string]courseUnitProgress, len(items))
	for key, item := range items {
		item.CompletedUnits = slices.Clone(item.CompletedUnits)
		item.UnfinishedUnits = slices.Clone(item.UnfinishedUnits)
		item.FailedUnits = maps.Clone(item.FailedUnits)
		item.UnitResults = maps.Clone(item.UnitResults)
		cloned[key] = item
	}
	return cloned
}

func (h *ProgressHub) ExpectCourses(taskID string, keys map[string]struct{}, names map[string]string) {
	if h == nil || taskID == "" {
		return
	}
	unlock := h.lockTask(taskID)
	defer unlock()
	h.mu.Lock()
	courses := h.courseUnits[taskID]
	if courses == nil {
		courses = map[string]courseUnitProgress{}
		h.courseUnits[taskID] = courses
	}
	for key := range keys {
		course := courses[key]
		if name := strings.TrimSpace(names[key]); name != "" {
			course.CourseName = name
		}
		courses[key] = course
	}
	item := cloneTaskProgress(h.items[taskID])
	snapshot := courses
	h.mu.Unlock()
	h.persist(taskID, item, snapshot)
}

package localmcp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type task struct {
	ID             string `json:"id"`
	Key            string `json:"course_key"`
	Course         string `json:"course"`
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	Status         string `json:"status"`
	Pending        bool   `json:"pending"`
	Deadline       string `json:"deadline,omitempty"`
	DeadlineFailed bool   `json:"deadline_failed"`
}

type chapter struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Status   string `json:"status"`
	Finished int    `json:"finished"`
	Total    int    `json:"total"`
}
type courseDetail struct {
	Course   courseInfo `json:"course"`
	Chapters []chapter  `json:"chapters"`
	Tasks    []task     `json:"tasks"`
	Missing  []string   `json:"missing,omitempty"`
}

func deadline(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func (s session) load(ctx context.Context, id string, c aggregation.Course) (courseDetail, error) {
	d, err := s.courses.Detail(ctx, id, c)
	if err != nil {
		if ctx.Err() != nil {
			return courseDetail{}, ctx.Err()
		}
		return courseDetail{}, errors.New("读取课程详情失败，请检查登录状态和网络")
	}
	out := courseDetail{Course: info(c), Missing: d.PartialReasons, Chapters: make([]chapter, len(d.Chapters.Knowledge)), Tasks: make([]task, 0, len(d.Works)+len(d.Exams))}
	for i, k := range d.Chapters.Knowledge {
		out.Chapters[i] = chapter{k.Name, k.Label, k.Status, k.PointFinished, k.PointTotal}
	}
	for _, w := range d.Works {
		st := course.WorkDisplayStatus(w)
		out.Tasks = append(out.Tasks, task{
			ID: course.WorkID(c.Key, w), Key: c.Key, Course: c.CourseName, Kind: "work", Name: w.Name, Status: st,
			Pending:  course.WorkRunnable(w) && !aggregation.IsCompletedWorkStatus(st),
			Deadline: deadline(w.EndAt), DeadlineFailed: w.DeadlineFailed,
		})
	}
	for _, e := range d.Exams {
		out.Tasks = append(out.Tasks, task{
			ID: course.ExamID(c.Key, e), Key: c.Key, Course: c.CourseName, Kind: "exam", Name: e.Name, Status: e.Status,
			Pending:  course.ExamRunnable(e) && !aggregation.IsCompletedExamStatus(e.Status) && (e.EndAt <= 0 || e.EndAt > time.Now().UnixMilli()),
			Deadline: deadline(e.EndAt), DeadlineFailed: e.DeadlineFailed,
		})
	}
	return out, nil
}

func detail(ctx context.Context, s session, in courseInput) (courseDetail, error) {
	c, err := s.selected(ctx, in)
	if err != nil {
		return courseDetail{}, err
	}
	return s.load(ctx, in.AccountID, c)
}

type taskInput struct {
	AccountID string `json:"account_id"`
	Key       string `json:"course_key"`
	ID        string `json:"task_id"`
}

func status(ctx context.Context, s session, in taskInput) (task, error) {
	if in.ID == "" {
		return task{}, errors.New("task_id 不能为空")
	}
	d, err := detail(ctx, s, courseInput{in.AccountID, in.Key})
	if err != nil {
		return task{}, err
	}
	for _, item := range d.Tasks {
		if item.ID == in.ID {
			return item, nil
		}
	}
	if len(d.Missing) > 0 {
		return task{}, errors.New("课程数据不完整，无法确认任务状态")
	}
	return task{}, errors.New("课程中没有此任务")
}

type filter struct {
	AccountID string `json:"account_id"`
	Key       string `json:"course_key,omitempty"`
}

type taskList struct {
	Tasks   []task              `json:"tasks"`
	Missing map[string][]string `json:"missing_by_course,omitempty"`
}

func listTasks(pending bool) func(context.Context, session, filter) (taskList, error) {
	return func(ctx context.Context, s session, in filter) (taskList, error) {
		cs, err := s.selectCourses(ctx, in.AccountID, in.Key)
		if err != nil {
			return taskList{}, err
		}
		out := taskList{Tasks: []task{}, Missing: make(map[string][]string)}
		for _, c := range cs {
			if c.State == 1 {
				continue
			}
			d, err := s.load(ctx, in.AccountID, c)
			if err != nil {
				return taskList{}, err
			}
			if len(d.Missing) > 0 {
				out.Missing[c.Key] = d.Missing
			}
			for _, item := range d.Tasks {
				if !pending || item.Pending {
					out.Tasks = append(out.Tasks, item)
				}
			}
		}
		slices.SortStableFunc(out.Tasks, func(a, b task) int {
			if a.Deadline == "" && b.Deadline != "" {
				return 1
			}
			if b.Deadline == "" && a.Deadline != "" {
				return -1
			}
			return strings.Compare(a.Deadline, b.Deadline)
		})
		return out, nil
	}
}

package activity

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func (activity *XXTActivity) Run(ctx context.Context) RunSummary {
	activity.ensureDefaults()
	if err := activity.Batch.ValidateSubmitStrategies(); err != nil {
		return RunSummary{Err: err}
	}
	if err := activity.Settings.Validate(); err != nil {
		return RunSummary{Err: err}
	}
	ids := activity.Batch.Courses
	if strings.TrimSpace(activity.Batch.AccountID) == "" {
		return RunSummary{Err: errors.New("请选择账号")}
	}
	if len(ids) == 0 || slices.Contains(ids, "") {
		return RunSummary{Err: errors.New("请选择课程")}
	}
	if len(slices.Compact(slices.Clone(ids))) != len(ids) {
		return RunSummary{Err: errors.New("课程选择重复")}
	}
	target := activity.Batch.Target
	if target != nil && (len(ids) != 1 || target.ClassID != ids[0] || len(target.ItemIDs) == 0 || slices.Contains(target.ItemIDs, "") || len(slices.Compact(slices.Clone(target.ItemIDs))) != len(target.ItemIDs) || activity.chapterTestEnabled() && (len(target.ChapterIDs) == 0 || slices.Contains(target.ChapterIDs, 0) || len(slices.Compact(slices.Clone(target.ChapterIDs))) != len(target.ChapterIDs))) {
		return RunSummary{Err: errors.New("所选项目与课程不符")}
	}
	if !activity.chapterTestEnabled() && !activity.courseWorkEnabled() && !activity.examEnabled() {
		return RunSummary{Err: errors.New("请选择执行内容")}
	}
	courses, err := activity.pullCourses(ctx)
	if err != nil {
		return RunSummary{Err: err}
	}
	seen := map[string]bool{}
	var selected []aggregation.Course
	for _, c := range courses {
		if c.Key == "" || seen[c.Key] || !slices.Contains(ids, c.Key) {
			continue
		}
		seen[c.Key] = true
		selected = append(selected, c)
	}
	if len(selected) == 0 {
		return RunSummary{Err: errors.New("没有匹配的待学习课程")}
	}
	results := make([]RunSummary, len(selected))
	slots := make(chan struct{}, min(activity.Settings.WorkerCount, len(selected)))
	var wg sync.WaitGroup
loop:
	for i := range selected {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			break loop
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if ctx.Err() == nil {
				results[i] = activity.runCourse(ctx, &selected[i])
			}
		})
	}
	wg.Wait()
	var summary RunSummary
	for _, result := range results {
		summary.CompletedUnits += result.CompletedUnits
		summary.FailedUnits += result.FailedUnits
		summary.CompletedCourses += result.CompletedCourses
		summary.FailedCourses += result.FailedCourses
		summary.Failures = append(summary.Failures, result.Failures...)
	}
	for _, id := range ids {
		if !seen[id] {
			summary.FailedCourses++
			summary.Failures = append(summary.Failures, fmt.Sprintf("课程 %s 未找到", id))
		}
	}
	if ctx.Err() != nil {
		summary.Err = ctx.Err()
	} else if len(summary.Failures) > 0 {
		summary.Err = errors.New(summary.Failures[0])
	}
	return summary
}

func (activity *XXTActivity) runCourse(ctx context.Context, c *aggregation.Course) (result RunSummary) {
	progress := ProgressUpdate{CourseKey: c.Key, CurrentCourse: c.CourseName, Message: "进行中"}
	fail := func(reason string) {
		line := fmt.Sprintf("[%s] %s", c.CourseName, reason)
		result.Failures = append(result.Failures, line)
		activity.log(line)
		progress.FailedUnits++
	}
	defer func() {
		if r := recover(); r != nil {
			fail(fmt.Sprintf("课程处理异常: %v", r))
		}
		result.CompletedUnits = progress.CompletedUnits
		result.FailedUnits = progress.FailedUnits
		if ctx.Err() != nil {
			return
		}
		if progress.FailedUnits > 0 {
			result.FailedCourses = 1
			progress.Message = "失败"
		} else {
			result.CompletedCourses = 1
			progress.Message = "已完成"
		}
		progress.CourseFinished = true
		progress.TotalUnits = progress.CompletedUnits + progress.FailedUnits
		activity.reportProgress(progress)
	}()
	activity.reportProgress(progress)
	if activity.chapterTestEnabled() && !c.IsStart {
		fail("课程尚未开课，无法开始任务点")
		return
	}
	if c.State == 1 {
		if activity.chapterTestEnabled() {
			fail("课程已经结束，无法开始任务点")
		} else {
			activity.logCourse(c, "课程已经结束，跳过")
		}
		return
	}
	session, err := activity.createWorkerSession(ctx, c)
	if err != nil {
		fail(err.Error())
		return
	}
	if activity.courseWorkEnabled() || activity.examEnabled() {
		release, err := activity.acquireWorkExamSlot(ctx)
		if err != nil {
			fail(err.Error())
			return
		}
		defer release()
	}
	var scan scanResult
	switch activity.Batch.Kind {
	case config.TaskKindTaskPoints:
		scan, err = activity.scanCourse(ctx, session, c)
	case config.TaskKindWorks:
		scan, err = activity.listWorks(ctx, session, c)
	case config.TaskKindExams:
		scan, err = activity.listExams(ctx, session, c)
	}
	if err != nil {
		fail(err.Error())
		return
	}
	for _, reason := range scan.failures {
		fail(reason)
	}
	seen := map[string]bool{}
	target := activity.Batch.Target
	units := scan.units[:0]
	for _, unit := range scan.units {
		id := unit.Meta.ItemID
		if id == "" {
			fail("缺少项目标识")
			continue
		}
		if seen[id] || target != nil && !slices.Contains(target.ItemIDs, id) {
			continue
		}
		seen[id] = true
		units = append(units, unit)
	}
	if target != nil {
		for _, id := range target.ItemIDs {
			if !seen[id] {
				fail("未找到所选项目 " + id)
			}
		}
	}
	progress.TotalUnits = len(units) + progress.FailedUnits
	for _, unit := range units {
		if ctx.Err() != nil {
			return
		}
		progress.CurrentKind = unit.Meta.Kind
		progress.CurrentTitle = unit.Meta.Title
		progress.CurrentChapter = strings.TrimSpace(unit.Meta.KnowledgeLabel + " " + unit.Meta.KnowledgeName)
		progress.Message = "进行中"
		activity.reportProgress(progress)
		if err := activity.runUnit(ctx, session, unit); err != nil {
			fail(fmt.Sprintf("%s %s: %v", unit.Meta.Kind, unit.Meta.Title, err))
			progress.Message = "失败"
		} else {
			progress.CompletedUnits++
			progress.Message = "已完成"
		}
		activity.reportProgress(progress)
	}
	return
}

func (activity *XXTActivity) runUnit(ctx context.Context, worker *workerSession, unit taskUnit) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("项目执行异常: %v", r)
		}
	}()
	ctx = aggregation.WithOCRErrorLogger(ctx, func(err error) { activity.log(activity.taskPrefix(unit.Meta) + ": " + err.Error()) })
	ctx = aggregation.WithOCRResultLogger(ctx, func(value string) { activity.log(activity.taskPrefix(unit.Meta) + " " + value) })
	return unit.Run(ctx, worker)
}

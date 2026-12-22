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
	limit := activity.Settings.ExecutionWorkers(activity.Batch.Kind)
	activity.workers = newWorkerPool(limit)
	slots := make(chan struct{}, min(limit, len(selected)))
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
	var slot int
	select {
	case slot = <-activity.workers:
	case <-ctx.Done():
		return
	}
	defer func() {
		if slot != 0 {
			activity.workers <- slot
		}
	}()
	progress := ProgressUpdate{WorkerID: slot, CourseKey: c.Key, CurrentCourse: c.CourseName, Message: "进行中"}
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
		progress.WorkerID = slot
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
	release := func() {
		progress.WorkerID = slot
		progress.Message = "已就绪"
		activity.reportProgress(progress)
		activity.workers <- slot
		slot = 0
	}
	var scan scanResult
	switch activity.Batch.Kind {
	case config.TaskKindTaskPoints:
		session.releaseScan = release
		scan, err = activity.scanCourse(ctx, session, c)
		if slot != 0 {
			release()
		}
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
	var mu sync.Mutex
	run := func(i, id int, worker *workerSession) {
		unit := units[i]
		update := func(message string) {
			progress.WorkerID = id
			progress.CurrentKind = unit.Meta.Kind
			progress.CurrentTitle = unit.Meta.Title
			progress.CurrentChapter = strings.TrimSpace(unit.Meta.KnowledgeLabel + " " + unit.Meta.KnowledgeName)
			progress.Message = message
			activity.reportProgress(progress)
		}
		mu.Lock()
		update("进行中")
		mu.Unlock()
		err := activity.runUnit(ctx, worker, unit)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			fail(fmt.Sprintf("%s %s: %v", unit.Meta.Kind, unit.Meta.Title, err))
			update("失败")
		} else {
			progress.CompletedUnits++
			update("已完成")
		}
	}
	if activity.chapterTestEnabled() {
		activity.workers.each(ctx, len(units), func(i, id int) {
			run(i, id, &workerSession{remoteSession: session.remoteSession.Clone()})
		})
	} else {
		for i := range units {
			if ctx.Err() != nil {
				break
			}
			run(i, slot, session)
		}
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

type workerPool chan int

func newWorkerPool(size int) workerPool {
	pool := make(workerPool, size)
	for i := 1; i <= size; i++ {
		pool <- i
	}
	return pool
}

func (pool workerPool) each(ctx context.Context, count int, run func(int, int)) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for i := range count {
		select {
		case <-ctx.Done():
			return
		case id := <-pool:
			wg.Go(func() {
				defer func() { pool <- id }()
				if ctx.Err() == nil {
					run(i, id)
				}
			})
		}
	}
}

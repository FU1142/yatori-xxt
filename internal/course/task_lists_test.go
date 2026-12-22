package course

import (
	"context"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func TestFinishedCourseSkipsWorkAndExamLists(t *testing.T) {
	cache := &xuexitongApi.Session{}
	course := aggregation.Course{State: 1}
	works, err := pullWorkListContext(context.Background(), cache, course)
	if err != nil || len(works) != 0 {
		t.Fatalf("finished course works = %#v, err = %v", works, err)
	}
	exams, err := pullExamListContext(context.Background(), cache, course)
	if err != nil || len(exams) != 0 {
		t.Fatalf("finished course exams = %#v, err = %v", exams, err)
	}
}

func TestTaskTimeParsing(t *testing.T) {
	for _, test := range []struct {
		input string
		want  time.Time
	}{
		{input: "1893456000000", want: time.Unix(1893456000, 0)},
		{input: "1893456000", want: time.Unix(1893456000, 0)},
		{input: "2026-09-16 08:00", want: time.Date(2026, 9, 16, 8, 0, 0, 0, time.UTC)},
		{input: ""},
		{input: "not a date"},
		{input: "0"},
	} {
		t.Run(test.input, func(t *testing.T) {
			parsed := parseTaskTime(test.input)
			if test.want.IsZero() {
				if parsed != nil || taskTimeMillis(test.input) != 0 {
					t.Fatalf("invalid task time %q: parsed=%v", test.input, parsed)
				}
				return
			}
			if parsed == nil || !parsed.Equal(test.want) || taskTimeMillis(test.input) != test.want.UnixMilli() {
				t.Fatalf("task time %q: parsed=%v, want %v", test.input, parsed, test.want)
			}
		})
	}
}

func TestIsCourseTaskOpen(t *testing.T) {
	for _, test := range []struct {
		name string
		item courseTaskListItem
		want bool
	}{
		{name: "未开放", item: courseTaskListItem{status: "未开放"}},
		{name: "未开始", item: courseTaskListItem{status: "未开始"}},
		{name: "尚未开始", item: courseTaskListItem{status: "尚未开始"}},
		{name: "已截止", item: courseTaskListItem{status: "已截止"}},
		{name: "已结束", item: courseTaskListItem{status: "已结束"}},
		{name: "已结课", item: courseTaskListItem{status: "已结课"}},
		{name: "未来开始", item: courseTaskListItem{params: map[string]string{"startAt": "2999-01-01 00:00"}}},
		{name: "已过期", item: courseTaskListItem{params: map[string]string{"endAt": "2020-01-01 00:00"}}},
		{name: "已开放", item: courseTaskListItem{status: "待完成", params: map[string]string{"startAt": "2020-01-01 00:00"}}, want: true},
		{name: "未过期", item: courseTaskListItem{params: map[string]string{"endAt": "2999-01-01 00:00"}}, want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := isCourseTaskOpen(test.item); got != test.want {
				t.Fatalf("isCourseTaskOpen() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestTaskStatusRunnableMatrix(t *testing.T) {
	for _, test := range []struct {
		name   string
		status string
		work   bool
		exam   bool
	}{
		{name: "empty", status: "", work: true, exam: true},
		{name: "未交", status: "未交", work: true},
		{name: "待做", status: "待做", work: true, exam: true},
		{name: "待完成", status: "待完成", exam: true},
		{name: "待重做", status: "待重做", work: true},
		{name: "待重考", status: "待重考", exam: true},
		{name: "已交", status: "已交"},
		{name: "已完成", status: "已完成"},
		{name: "已批阅", status: "已批阅"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := WorkStatusRunnable(test.status); got != test.work {
				t.Fatalf("work status %q runnable = %v, want %v", test.status, got, test.work)
			}
			if got := ExamStatusRunnable(test.status); got != test.exam {
				t.Fatalf("exam status %q runnable = %v, want %v", test.status, got, test.exam)
			}
		})
	}
}

func TestRedoableTaskIsRunnable(t *testing.T) {
	if !WorkRunnable(aggregation.Work{Status: "已完成", CanRedo: true}) {
		t.Fatal("redoable completed work should be runnable")
	}
	if !ExamRunnable(aggregation.Exam{Status: "已完成", CanRedo: true}) {
		t.Fatal("redoable completed exam should be runnable")
	}
}

func TestTaskItemIDsAreStableAndKindSpecific(t *testing.T) {
	work := aggregation.Work{Name: "作业", TaskRefId: "shared-1"}
	exam := aggregation.Exam{Name: "考试", TaskRefId: "shared-1"}
	id := WorkID("class-1", work)
	work.Name = "重命名的作业"
	if renamedID := WorkID(" class-1 ", work); id == "" || renamedID != id {
		t.Fatalf("work id changed after rename: %q -> %q", id, renamedID)
	}
	if id == ExamID("class-1", exam) {
		t.Fatal("work and exam IDs must not collide")
	}
	if id == WorkID("class-2", work) {
		t.Fatal("work IDs must not collide across courses")
	}
}

func BenchmarkLoadSchedules(b *testing.B) {
	for b.Loop() {
		if err := loadSchedules(b.Context(), 48, func(int) { time.Sleep(20 * time.Millisecond) }); err != nil {
			b.Fatal(err)
		}
	}
}

func TestLoadSchedulesBoundedAndCancelable(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan int, cap(scheduleSlots)+1)
	done := make(chan error, 1)
	go func() {
		done <- loadSchedules(ctx, cap(scheduleSlots)+1, func(i int) {
			started <- i
			<-ctx.Done()
		})
	}()
	seen := make(map[int]bool)
	timeout := time.After(3 * time.Second)
	for range cap(scheduleSlots) {
		select {
		case i := <-started:
			if seen[i] || i >= cap(scheduleSlots) {
				t.Fatalf("unexpected index %d", i)
			}
			seen[i] = true
		case <-timeout:
			t.Fatalf("only %d schedules started", len(seen))
		}
	}
	cancel()
	if err := <-done; err != context.Canceled || len(started) != 0 || len(scheduleSlots) != 0 {
		t.Fatalf("cancel: %v, queued=%d, active=%d", err, len(started), len(scheduleSlots))
	}
}

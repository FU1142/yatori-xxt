package course

import (
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"testing"
	"time"
)

func TestWorkDeadlineAndSubmissionStatus(t *testing.T) {
	yes, no := true, false
	past := time.Now().Add(-24 * time.Hour).UnixMilli()
	for _, tc := range []struct {
		name     string
		work     aggregation.Work
		status   string
		runnable bool
	}{
		{"late allowed", aggregation.Work{Status: "未交", EndAt: past, CanSubmit: &yes, Params: map[string]string{"endAt": "2020-01-01 00:00"}}, "未交", true},
		{"late blocked", aggregation.Work{Status: "未交", EndAt: past, CanSubmit: &no}, "已截止", false},
		{"permission unknown", aggregation.Work{Status: "未交", EndAt: past}, "未交", false},
		{"completed", aggregation.Work{Status: "已完成", EndAt: past, CanSubmit: &no}, "已完成", false},
		{"review", aggregation.Work{Status: "待批阅", EndAt: past, CanSubmit: &no}, "待批阅", false},
		{"explicit closed with entry", aggregation.Work{Status: "已截止", EndAt: past, CanSubmit: &yes}, "未交", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := WorkDisplayStatus(tc.work); got != tc.status {
				t.Fatalf("status=%q want=%q", got, tc.status)
			}
			if got := WorkRunnable(tc.work); got != tc.runnable {
				t.Fatalf("runnable=%t want=%t", got, tc.runnable)
			}
		})
	}
}

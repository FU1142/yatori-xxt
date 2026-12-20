package activity

import (
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func shouldForceSubmitWorkBeforeDeadline(work *aggregation.Work, custom config.CoursesCustom) bool {
	if custom.WorkAutoSubmitBeforeDeadlineMinutes <= 0 {
		return false
	}
	if work.EndAt <= 0 {
		return false
	}

	now := time.Now()
	deadline := time.UnixMilli(work.EndAt)
	remainingMinutes := deadline.Sub(now).Minutes()

	return remainingMinutes > 0 && remainingMinutes <= float64(custom.WorkAutoSubmitBeforeDeadlineMinutes)
}

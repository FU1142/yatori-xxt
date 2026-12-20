package activity

import (
	"fmt"
	"strings"
)

func executionUnitLabel(kind string) string {
	switch kind {
	case "课程作业":
		return "作业"
	case "考试":
		return "考试"
	case "视频", "音频", "文档", "阅读", "作业", "章节测验", "章节测试", "外链", "直播", "微课":
		return "章节任务点"
	default:
		return "任务单元"
	}
}

func (result courseRunResult) unitIssueSummary() RunSummary {
	return RunSummary{
		FailedUnits: result.failedUnits, UnresolvedUnits: result.unresolvedUnits, UnfinishedUnits: result.unfinishedUnits,
		FailedTaskPoints: result.failedTaskPoints, FailedWorks: result.failedWorks, FailedExams: result.failedExams,
		UnresolvedTaskPoints: result.unresolvedTaskPoints, UnresolvedWorks: result.unresolvedWorks, UnresolvedExams: result.unresolvedExams,
	}
}

func (summary RunSummary) unitIssueMessage() string {
	parts := []string{}
	for _, item := range []struct {
		label string
		count int
	}{
		{"失败章节任务点", summary.FailedTaskPoints}, {"失败作业", summary.FailedWorks}, {"失败考试", summary.FailedExams},
		{"失败任务单元", summary.FailedUnits - summary.FailedTaskPoints - summary.FailedWorks - summary.FailedExams},
		{"待确认章节任务点", summary.UnresolvedTaskPoints}, {"待确认作业", summary.UnresolvedWorks}, {"待确认考试", summary.UnresolvedExams},
		{"待确认任务单元", summary.UnresolvedUnits - summary.UnresolvedTaskPoints - summary.UnresolvedWorks - summary.UnresolvedExams},
		{"学习通未完成章节任务点", summary.UnfinishedUnits},
	} {
		if item.count > 0 {
			parts = append(parts, fmt.Sprintf("%s %d 个", item.label, item.count))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "，" + strings.Join(parts, "，")
}

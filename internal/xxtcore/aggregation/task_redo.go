package aggregation

import "strings"

func isCompletedStatus(status string) bool {
	status = strings.TrimSpace(status)
	return strings.Contains(status, "已交") || strings.Contains(status, "已完成") || strings.Contains(status, "已批阅") || strings.Contains(status, "待批阅")
}

func IsCompletedWorkStatus(status string) bool { return isCompletedStatus(status) }
func IsCompletedExamStatus(status string) bool { return isCompletedStatus(status) }

package task

import "github.com/yatori-dev/yatori-xxt/internal/model"

var activeTaskStatusValues = []string{model.TaskStatusRunning, model.TaskStatusStopping}

func activeTaskStatuses() []string {
	return append([]string(nil), activeTaskStatusValues...)
}

func taskStatusActive(status string) bool {
	for _, active := range activeTaskStatusValues {
		if status == active {
			return true
		}
	}
	return false
}

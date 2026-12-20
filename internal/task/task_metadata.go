package task

import (
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/config"
)

func isSupportedTaskKind(kind string) bool {
	switch strings.TrimSpace(kind) {
	case config.TaskKindTaskPoints, config.TaskKindWorks, config.TaskKindExams:
		return true
	default:
		return false
	}
}

package task

import (
	"strings"
	"sync"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/model"
)

type LogHub struct {
	maxLines int
	mu       sync.Mutex
	buffers  map[string][]string
}

func NewLogHub(maxLines int) *LogHub {
	if maxLines <= 0 {
		maxLines = 200
	}
	return &LogHub{
		maxLines: maxLines,
		buffers:  map[string][]string{},
	}
}

func (h *LogHub) Append(taskID, line string) {
	if h == nil || taskID == "" {
		return
	}
	h.appendText(taskID, time.Now().Format("2006-01-02 15:04:05")+" "+formatLogLine(line))
}

func (h *LogHub) AppendError(taskID, prefix string, err error) {
	if h == nil || taskID == "" {
		return
	}
	if err == nil {
		h.Append(taskID, prefix)
		return
	}
	h.appendText(taskID, time.Now().Format("2006-01-02 15:04:05")+" [ERROR] "+prefix+": "+err.Error())
}

func (h *LogHub) Lines(taskID string) []string {
	if h == nil || taskID == "" {
		return []string{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	buffer := h.buffers[taskID]
	if len(buffer) == 0 {
		return []string{}
	}
	lines := make([]string, len(buffer))
	copy(lines, buffer)
	return lines
}

func (h *LogHub) appendText(taskID, text string) {
	if h == nil || taskID == "" {
		return
	}
	h.mu.Lock()
	buffer := append(h.buffers[taskID], text)
	if len(buffer) > h.maxLines {
		buffer = buffer[len(buffer)-h.maxLines:]
	}
	h.buffers[taskID] = buffer
	h.mu.Unlock()
}

func formatLogLine(line string) string {
	if strings.TrimSpace(line) == "" {
		return "[INFO] -"
	}
	for _, level := range []string{"[INFO] ", "[WARN] ", "[ERROR] ", "[SUCCESS] "} {
		if strings.HasPrefix(line, level) {
			return line
		}
	}
	level := "INFO"
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(line, "失败") ||
		strings.Contains(line, "异常") ||
		strings.Contains(lower, "error") ||
		strings.Contains(lower, "failed") ||
		strings.Contains(line, model.TaskStatusFailed):
		level = "ERROR"
	case strings.Contains(line, "跳过") ||
		strings.Contains(line, "停止") ||
		strings.Contains(line, "未开启"):
		level = "WARN"
	case strings.Contains(line, "成功") ||
		strings.Contains(line, "完毕") ||
		strings.Contains(line, model.TaskStatusSuccess):
		level = "SUCCESS"
	}
	return "[" + level + "] " + line
}

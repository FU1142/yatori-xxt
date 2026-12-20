package task

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/model"
)

type LogHub struct {
	dir          string
	maxLines     int
	mu           sync.Mutex
	diagnosticMu sync.Mutex
	buffers      map[string][]string
}

func NewLogHub(dir string, maxLines int) *LogHub {
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Printf("任务日志目录创建失败 dir=%s: %v", dir, err)
	}
	return &LogHub{
		dir:      dir,
		maxLines: maxLines,
		buffers:  map[string][]string{},
	}
}

func (h *LogHub) Append(taskID, line string) {
	if taskID == "" {
		return
	}
	h.appendText(taskID, time.Now().Format("2006-01-02 15:04:05")+" "+formatLogLine(line))
}

func (h *LogHub) AppendError(taskID, prefix string, err error) {
	if err == nil {
		h.Append(taskID, prefix)
		return
	}
	h.appendText(taskID, time.Now().Format("2006-01-02 15:04:05")+" [ERROR] "+prefix+": "+err.Error())
}

func (h *LogHub) appendText(taskID, text string) {
	if taskID == "" {
		return
	}
	if err := os.MkdirAll(h.dir, 0755); err != nil {
		log.Printf("任务日志目录创建失败 dir=%s task=%s error=%v text=%s", h.dir, taskID, err, text)
	} else {
		path := filepath.Join(h.dir, taskID+".log")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			log.Printf("任务日志文件打开失败 path=%s task=%s error=%v text=%s", path, taskID, err, text)
		} else {
			payload := text + "\n"
			written, writeErr := file.WriteString(payload)
			if writeErr != nil {
				log.Printf("任务日志写入失败 path=%s task=%s written=%d expected=%d error=%v text=%s", path, taskID, written, len(payload), writeErr, text)
			} else if written != len(payload) {
				log.Printf("任务日志写入短写 path=%s task=%s written=%d expected=%d text=%s", path, taskID, written, len(payload), text)
			}
			if closeErr := file.Close(); closeErr != nil {
				log.Printf("任务日志文件关闭失败 path=%s task=%s error=%v text=%s", path, taskID, closeErr, text)
			}
		}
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

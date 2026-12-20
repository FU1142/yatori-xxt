package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/activity"
)

const (
	chapterQuestionDiagnosticRetention = 14 * 24 * time.Hour
	maxChapterQuestionDiagnosticFile   = 10 << 20
	maxChapterQuestionDiagnosticTotal  = 64 << 20
	maxChapterQuestionDiagnosticFiles  = 256
)

type diagnosticFile struct {
	path    string
	modTime time.Time
	size    int64
}

func (h *LogHub) StoreChapterQuestionDiagnostic(diagnostic activity.ChapterQuestionDiagnostic) error {
	if h == nil || strings.TrimSpace(h.dir) == "" {
		return errors.New("题目诊断目录未配置")
	}
	payload, err := marshalChapterQuestionDiagnostic(diagnostic)
	if err != nil {
		return fmt.Errorf("序列化题目诊断失败: %w", err)
	}
	if len(payload) > maxChapterQuestionDiagnosticFile {
		return fmt.Errorf("题目诊断超过单文件上限 %d 字节", maxChapterQuestionDiagnosticFile)
	}

	h.diagnosticMu.Lock()
	defer h.diagnosticMu.Unlock()

	root := filepath.Join(h.dir, "diagnostics")
	if err := ensureDiagnosticDirectory(root); err != nil {
		return err
	}
	digest := sha256.Sum256(payload)
	path := filepath.Join(root, hex.EncodeToString(digest[:])+".json")
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("题目诊断文件不是普通文件")
		}
		if time.Since(info.ModTime()) <= chapterQuestionDiagnosticRetention {
			return nil
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("移除过期的重复题目诊断失败: %w", err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("检查题目诊断文件失败: %w", err)
	}
	if err := pruneChapterQuestionDiagnostics(root, time.Now(), int64(len(payload))); err != nil {
		return err
	}

	temp, err := os.CreateTemp(root, ".diagnostic-*.tmp")
	if err != nil {
		return fmt.Errorf("创建题目诊断临时文件失败: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("设置题目诊断文件权限失败: %w", err)
	}
	if _, err := temp.Write(payload); err != nil {
		_ = temp.Close()
		return fmt.Errorf("写入题目诊断失败: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("关闭题目诊断文件失败: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("保存题目诊断失败: %w", err)
	}
	return nil
}

func marshalChapterQuestionDiagnostic(diagnostic activity.ChapterQuestionDiagnostic) ([]byte, error) {
	var payload bytes.Buffer
	encoder := json.NewEncoder(&payload)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(diagnostic); err != nil {
		return nil, err
	}
	return payload.Bytes(), nil
}

func ensureDiagnosticDirectory(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(path, 0700); err != nil {
			return fmt.Errorf("创建题目诊断目录失败: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("检查题目诊断目录失败: %w", err)
	}
	if !info.IsDir() {
		return errors.New("题目诊断路径不是目录")
	}
	if err := os.Chmod(path, 0700); err != nil {
		return fmt.Errorf("设置题目诊断目录权限失败: %w", err)
	}
	return nil
}

func pruneChapterQuestionDiagnostics(root string, now time.Time, incomingBytes int64) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("读取题目诊断目录失败: %w", err)
	}
	files := make([]diagnosticFile, 0, len(entries))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".diagnostic-") && strings.HasSuffix(entry.Name(), ".tmp") {
			if err := os.Remove(filepath.Join(root, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("清理未完成的题目诊断临时文件失败: %w", err)
			}
			continue
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("读取题目诊断文件信息失败: %w", err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		file := diagnosticFile{path: path, modTime: info.ModTime(), size: info.Size()}
		if now.Sub(file.modTime) > chapterQuestionDiagnosticRetention {
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("清理过期题目诊断失败: %w", err)
			}
			continue
		}
		files = append(files, file)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].modTime.Before(files[j].modTime) })
	var total int64
	for _, file := range files {
		total += file.size
	}
	for len(files) >= maxChapterQuestionDiagnosticFiles || total+incomingBytes > maxChapterQuestionDiagnosticTotal {
		if len(files) == 0 {
			return errors.New("题目诊断总容量不足以保存新文件")
		}
		oldest := files[0]
		if err := os.Remove(oldest.path); err != nil {
			return fmt.Errorf("清理旧题目诊断失败: %w", err)
		}
		total -= oldest.size
		files = files[1:]
	}
	return nil
}

package logger

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// ============================================================================
// 轮转文件
// ============================================================================

// rotatingWriter 按大小和自然日轮转的追加写文件。
//
// 文件命名：
//
//	app.log                       当前文件
//	app.20060102-150405.000.log   已轮转文件
type rotatingWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	keepDays int

	file *os.File
	size int64
	day  string
}

func newRotatingWriter(path string, maxBytes int64, keepDays int) (*rotatingWriter, error) {
	if keepDays <= 0 {
		keepDays = 14
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	w := &rotatingWriter{
		path:     path,
		maxBytes: maxBytes,
		keepDays: keepDays,
	}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *rotatingWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.file = f
	w.size = info.Size()
	w.day = time.Now().Format("2006-01-02")
	return nil
}

func (w *rotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		return 0, os.ErrClosed
	}

	now := time.Now()
	needRotate := w.day != now.Format("2006-01-02") ||
		(w.maxBytes > 0 && w.size+int64(len(p)) > w.maxBytes)
	if needRotate {
		if err := w.rotate(now); err != nil {
			return 0, err
		}
	}

	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rotatingWriter) rotate(now time.Time) error {
	if err := w.file.Close(); err != nil {
		return err
	}
	w.file = nil

	rotated := w.rotatedName(now)
	if err := os.Rename(w.path, rotated); err != nil && !os.IsNotExist(err) {
		// 重命名失败时不要丢日志：重新打开原文件继续追加。
		if openErr := w.open(); openErr != nil {
			return fmt.Errorf("轮转日志失败(%v)，重新打开失败: %w", err, openErr)
		}
		return err
	}

	if err := w.open(); err != nil {
		return err
	}
	w.cleanup(now)
	return nil
}

func (w *rotatingWriter) rotatedName(now time.Time) string {
	dir := filepath.Dir(w.path)
	ext := filepath.Ext(w.path)
	stem := strings.TrimSuffix(filepath.Base(w.path), ext)
	name := fmt.Sprintf("%s.%s%s", stem, now.Format("20060102-150405.000000000"), ext)
	return filepath.Join(dir, name)
}

// cleanup 删除超过保留天数的已轮转文件。
func (w *rotatingWriter) cleanup(now time.Time) {
	dir := filepath.Dir(w.path)
	ext := filepath.Ext(w.path)
	stem := strings.TrimSuffix(filepath.Base(w.path), ext)
	pattern := filepath.Join(dir, stem+".*"+ext)
	files, err := filepath.Glob(pattern)
	if err != nil {
		return
	}
	cutoff := now.AddDate(0, 0, -w.keepDays)
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(file)
		}
	}
}

// Close 关闭当前文件。
func (w *rotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// ============================================================================
// 敏感字段脱敏
// ============================================================================

// sensitiveKey 判断字段名是否属于敏感字段。
func sensitiveKey(key string) bool {
	k := strings.ToLower(key)
	switch k {
	case "password", "password_hash", "old_password", "new_password",
		"confirm_password", "token", "access_token", "refresh_token",
		"authorization", "private_key", "secret", "secret_key",
		"license_secret_key", "wb_key", "cookie", "set-cookie":
		return true
	}
	return strings.Contains(k, "password") ||
		strings.Contains(k, "private_key") ||
		strings.Contains(k, "token") ||
		strings.Contains(k, "secret")
}

var sensitiveMarkers = [][]byte{
	[]byte(`"password"`), []byte(`"password_hash"`), []byte(`"old_password"`),
	[]byte(`"new_password"`), []byte(`"confirm_password"`), []byte(`"token"`),
	[]byte(`"access_token"`), []byte(`"refresh_token"`), []byte(`"authorization"`),
	[]byte(`"private_key"`), []byte(`"secret"`), []byte(`"secret_key"`),
	[]byte(`"license_secret_key"`), []byte(`"wb_key"`), []byte(`"cookie"`),
	[]byte(`"set-cookie"`),
}

const redactedPlaceholder = "***"

type redactingWriter struct {
	next io.Writer
}

func newRedactingWriter(next io.Writer) *redactingWriter {
	return &redactingWriter{next: next}
}

func (w *redactingWriter) Write(p []byte) (int, error) {
	trimmed := bytes.TrimSpace(p)
	if len(trimmed) == 0 {
		return w.next.Write(p)
	}

	// 快速路径：绝大多数日志行不含敏感字段，避免无谓 JSON 解析。
	hit := false
	for _, marker := range sensitiveMarkers {
		if bytes.Contains(trimmed, marker) {
			hit = true
			break
		}
	}
	if !hit {
		return w.next.Write(p)
	}

	var obj any
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		// 非 JSON 日志原样输出，避免吞日志。
		return w.next.Write(p)
	}
	redactValue(obj)

	out, err := json.Marshal(obj)
	if err != nil {
		return w.next.Write(p)
	}
	out = append(out, '\n')
	if _, err := w.next.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

func redactValue(v any) {
	switch val := v.(type) {
	case map[string]any:
		for key, child := range val {
			if sensitiveKey(key) {
				val[key] = redactedPlaceholder
				continue
			}
			redactValue(child)
		}
	case []any:
		for _, child := range val {
			redactValue(child)
		}
	}
}

// ============================================================================
// 模块级日志过滤
// ============================================================================

type moduleFilterWriter struct {
	next   io.Writer
	levels map[string]zerolog.Level
}

func newModuleFilterWriter(next io.Writer, levels map[string]zerolog.Level) *moduleFilterWriter {
	return &moduleFilterWriter{next: next, levels: levels}
}

func (w *moduleFilterWriter) Write(p []byte) (int, error) {
	var entry struct {
		Level  string `json:"level"`
		Module string `json:"module"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(p), &entry); err != nil {
		return w.next.Write(p)
	}

	min, ok := w.levels[strings.ToLower(entry.Module)]
	if !ok {
		return w.next.Write(p)
	}
	lvl, err := zerolog.ParseLevel(strings.ToLower(entry.Level))
	if err != nil {
		return w.next.Write(p)
	}
	if lvl < min {
		// 丢弃该行，但仍报告写入成功，避免 zerolog 报错。
		return len(p), nil
	}
	return w.next.Write(p)
}

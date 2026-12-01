// Package loghub 将 WARN/ERROR 日志异步批量写入 platform_system_log。
//
// 设计要点：
//   - 不阻塞业务：WriteLine 只做一次非阻塞 channel 投递；
//   - 批量落库：按数量或时间刷新，降低 SQLite 写放大；
//   - 过载保护：channel 满时丢弃并计数，避免拖垮进程；
//   - 自动清理：按 KeepDays 定期删除历史数据。
package loghub

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"backend-go/internal/models"
)

// Options 系统日志写入参数。
type Options struct {
	BufferSize      int
	BatchSize       int
	FlushInterval   time.Duration
	KeepDays        int
	CleanupInterval time.Duration
}

func (o Options) withDefaults() Options {
	if o.BufferSize <= 0 {
		o.BufferSize = 2048
	}
	if o.BatchSize <= 0 {
		o.BatchSize = 100
	}
	if o.FlushInterval <= 0 {
		o.FlushInterval = time.Second
	}
	if o.KeepDays <= 0 {
		o.KeepDays = 30
	}
	if o.CleanupInterval <= 0 {
		o.CleanupInterval = 24 * time.Hour
	}
	return o
}

// Writer 系统日志异步写入器。
type Writer struct {
	db   *gorm.DB
	opts Options

	mu     sync.RWMutex
	closed bool
	ch     chan models.SystemLog
	done   chan struct{}

	dropped atomic.Uint64
	written atomic.Uint64
}

// New 创建并启动 Writer。
func New(db *gorm.DB, opt Options) *Writer {
	opt = opt.withDefaults()
	w := &Writer{
		db:   db,
		opts: opt,
		ch:   make(chan models.SystemLog, opt.BufferSize),
		done: make(chan struct{}),
	}
	go w.loop()
	return w
}

// knownFields 已单独建列的字段，不重复放进 detail。
var knownFields = map[string]struct{}{
	"level": {}, "module": {}, "message": {}, "request_id": {},
	"user_id": {}, "method": {}, "path": {}, "client_ip": {},
	"status": {}, "error": {}, "time": {},
}

// WriteLine 解析一行 JSON 日志；仅 WARN 及以上入库。
//
// 该方法必须保持非阻塞，因为它运行在 zerolog 的同步写路径上。
func (w *Writer) WriteLine(line []byte) {
	var raw map[string]any
	if err := json.Unmarshal(line, &raw); err != nil {
		return
	}
	level := strings.ToLower(asString(raw["level"]))
	if !shouldPersist(level) {
		return
	}

	entry := models.SystemLog{
		Level:     level,
		Module:    truncate(asString(raw["module"]), 50),
		Message:   truncate(asString(raw["message"]), 4096),
		RequestID: truncate(asString(raw["request_id"]), 36),
		Method:    truncate(asString(raw["method"]), 10),
		Path:      truncate(asString(raw["path"]), 255),
		ClientIP:  truncate(asString(raw["client_ip"]), 45),
		Status:    asInt(raw["status"]),
		Error:     truncate(asString(raw["error"]), 4096),
		Detail:    truncate(buildDetail(raw), 8192),
	}
	if uid := asInt(raw["user_id"]); uid > 0 {
		v := uint(uid)
		entry.UserID = &v
	}

	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return
	}
	select {
	case w.ch <- entry:
	default:
		w.dropped.Add(1)
	}
}

func shouldPersist(level string) bool {
	switch level {
	case "warn", "warning", "error", "fatal", "panic":
		return true
	}
	return false
}

func buildDetail(raw map[string]any) string {
	detail := make(map[string]any)
	for k, v := range raw {
		if _, ok := knownFields[k]; ok {
			continue
		}
		detail[k] = v
	}
	if len(detail) == 0 {
		return ""
	}
	buf, err := json.Marshal(detail)
	if err != nil {
		return ""
	}
	return string(buf)
}

func (w *Writer) loop() {
	defer close(w.done)

	flushTicker := time.NewTicker(w.opts.FlushInterval)
	defer flushTicker.Stop()

	cleanupTicker := time.NewTicker(w.opts.CleanupInterval)
	defer cleanupTicker.Stop()

	batch := make([]models.SystemLog, 0, w.opts.BatchSize)

	flush := func() {
		if len(batch) == 0 {
			return
		}
		w.flush(batch)
		batch = batch[:0]
	}

	for {
		select {
		case entry, ok := <-w.ch:
			if !ok {
				flush()
				return
			}
			batch = append(batch, entry)
			if len(batch) >= w.opts.BatchSize {
				flush()
			}
		case <-flushTicker.C:
			flush()
		case <-cleanupTicker.C:
			w.cleanup()
		}
	}
}

func (w *Writer) flush(batch []models.SystemLog) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := w.db.CreateInBatches(batch, 50).Error; err == nil {
			w.written.Add(uint64(len(batch)))
			return
		} else {
			lastErr = err
			if !isLocked(err) {
				break
			}
			time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
		}
	}
	// 不能使用 zerolog：写日志失败再写日志会递归。
	fmt.Fprintf(os.Stderr, "loghub: 写入系统日志失败（丢弃 %d 条）: %v\n", len(batch), lastErr)
}

func (w *Writer) cleanup() {
	cutoff := time.Now().AddDate(0, 0, -w.opts.KeepDays)
	if err := w.db.Where("created_at < ?", cutoff).Delete(&models.SystemLog{}).Error; err != nil {
		fmt.Fprintf(os.Stderr, "loghub: 清理系统日志失败: %v\n", err)
	}
}

// Close 关闭 channel，等待剩余日志落库。
func (w *Writer) Close() {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.ch)
	}
	w.mu.Unlock()
	<-w.done
	if dropped := w.dropped.Load(); dropped > 0 {
		fmt.Fprintf(os.Stderr, "loghub: 关闭时丢弃 %d 条系统日志（缓冲区已满）\n", dropped)
	}
}

// Wait 语义化别名，便于 main 的优雅退出流程。
func (w *Writer) Wait() { w.Close() }

// Stats 返回已写入/丢弃条数，便于健康检查或测试。
func (w *Writer) Stats() (written, dropped uint64) {
	return w.written.Load(), w.dropped.Load()
}

func isLocked(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "locked") || strings.Contains(msg, "busy")
}

func asString(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case nil:
		return ""
	default:
		return fmt.Sprint(val)
	}
}

func asInt(v any) int {
	switch val := v.(type) {
	case float64:
		return int(val)
	case int:
		return val
	case int64:
		return int(val)
	case json.Number:
		n, _ := val.Int64()
		return int(n)
	}
	return 0
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

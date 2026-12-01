// Package logger 初始化全局 zerolog 日志。
//
// 能力（B-01）：
//   - stdout + 文件双写；
//   - 按大小与自然日轮转，按保留天数清理；
//   - 敏感字段自动脱敏（password/token/private_key/authorization/secret 等）；
//   - 模块级日志级别覆盖（LOG_LEVEL_MODULES=ssl_proxy:debug,media:info）。
package logger

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// Options 日志初始化参数。
type Options struct {
	Level        string
	File         string
	MaxSizeMB    int
	KeepDays     int
	ModuleLevels string
}

// Setup 初始化全局日志，返回可关闭的文件句柄（仅文件模式非 nil）。
//
// 即使未配置文件，也会输出到 stdout；文件初始化失败时返回 error，
// 由调用方决定是否降级为仅 stdout。
func Setup(opt Options) (io.Closer, error) {
	global := parseLevel(opt.Level, zerolog.InfoLevel)
	modules := ParseModuleLevels(opt.ModuleLevels)

	// zerolog 全局级别必须放到“最详细”的那一档，否则模块级 debug
	// 会在到达过滤器之前就被丢弃。
	lowest := global
	for _, l := range modules {
		if l < lowest {
			lowest = l
		}
	}
	zerolog.SetGlobalLevel(lowest)
	zerolog.TimeFieldFormat = time.RFC3339

	var sink io.Writer = os.Stdout
	var closer io.Closer

	if strings.TrimSpace(opt.File) != "" {
		maxBytes := int64(opt.MaxSizeMB) * 1024 * 1024
		if maxBytes <= 0 {
			maxBytes = 100 * 1024 * 1024
		}
		rw, err := newRotatingWriter(opt.File, maxBytes, opt.KeepDays)
		if err != nil {
			return nil, fmt.Errorf("初始化日志文件失败: %w", err)
		}
		sink = io.MultiWriter(os.Stdout, rw)
		closer = rw
	}

	// 先脱敏，再做模块过滤：过滤只需解析 level/module 两个字段。
	var out io.Writer = newRedactingWriter(sink)
	if len(modules) > 0 {
		out = newModuleFilterWriter(out, modules)
	}
	// 数据库等额外消费者拿到的是“已脱敏、已过滤”的最终行。
	out = io.MultiWriter(out, tapWriter{})

	log.Logger = zerolog.New(out).With().Timestamp().Logger()
	return closer, nil
}

// SetTap 注册日志行旁路消费者（如系统日志入库）。
//
// 传入 nil 可解除。tap 在 zerolog 写路径上同步调用，必须是非阻塞实现；
// loghub 使用带缓冲 channel + select default，满足该约束。
func SetTap(fn func([]byte)) {
	tapMu.Lock()
	tapFn = fn
	tapMu.Unlock()
}

var (
	tapMu sync.RWMutex
	tapFn func([]byte)
)

type tapWriter struct{}

func (tapWriter) Write(p []byte) (int, error) {
	tapMu.RLock()
	fn := tapFn
	tapMu.RUnlock()
	if fn != nil {
		fn(p)
	}
	return len(p), nil
}

// ParseModuleLevels 解析 "ssl_proxy:debug,media:info"。
//
// 非法片段会被忽略，避免一个配置错误导致进程无法启动。
func ParseModuleLevels(raw string) map[string]zerolog.Level {
	result := make(map[string]zerolog.Level)
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		idx := strings.LastIndex(part, ":")
		if idx <= 0 || idx == len(part)-1 {
			continue
		}
		module := strings.ToLower(strings.TrimSpace(part[:idx]))
		levelRaw := strings.TrimSpace(part[idx+1:])
		lvl, err := zerolog.ParseLevel(strings.ToLower(levelRaw))
		if err != nil {
			continue
		}
		result[module] = lvl
	}
	return result
}

func parseLevel(raw string, def zerolog.Level) zerolog.Level {
	lvl, err := zerolog.ParseLevel(strings.ToLower(strings.TrimSpace(raw)))
	if err != nil {
		return def
	}
	return lvl
}

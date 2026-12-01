// SSE 日志跟随：把"刷新页面看日志"变成"日志自己流出来"。
package loghub

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Stream 以 SSE 方式推送日志。
//
// 语义：
//   - 连接建立时先推一批已存在的日志（snapshot），避免客户端初始空白；
//   - 之后每秒检查一次文件增量，只推新增行（不重复、不丢半行）；
//   - 文件被轮转/清空时推一次 rotate 事件，让前端提示而不是静默跳变；
//   - 每 15 秒发一个注释心跳，防止中间代理掐掉空闲连接。
//
// 事件类型：
//
//	event: log     一条日志（data 为 Entry 的 JSON）
//	event: ready   首屏推送完成（data 含 path/size/entries）
//	event: rotate  日志已轮转（data 含 size）
//	event: error   读取失败，随后关闭连接
func Stream(c *gin.Context, path string, kind Kind, opt ReadOptions) {
	opt = opt.Normalize()

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 50000, "message": "当前连接不支持流式输出"})
		return
	}

	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	// 反向代理（含平台自己的 ssl_proxy）默认会缓冲响应，
	// 不关掉的话前端要等缓冲区满才看到内容。
	h.Set("X-Accel-Buffering", "no")

	snapshot, err := ReadFile(path, kind, opt)
	if err != nil {
		writeEvent(c, "error", gin.H{"message": err.Error()})
		flusher.Flush()
		return
	}

	offset := snapshot.Size
	for _, e := range snapshot.Entries {
		writeEvent(c, "log", e)
	}
	writeEvent(c, "ready", gin.H{
		"path":    snapshot.Path,
		"size":    snapshot.Size,
		"entries": len(snapshot.Entries),
	})
	flusher.Flush()

	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			fmt.Fprint(c.Writer, ": ping\n\n")
			flusher.Flush()
		case <-poll.C:
			fr, err := ReadSince(path, offset, kind, opt)
			if err != nil {
				writeEvent(c, "error", gin.H{"message": err.Error()})
				flusher.Flush()
				return
			}
			if fr.Rotated {
				writeEvent(c, "rotate", gin.H{"size": fr.Size})
			}
			offset = fr.Offset
			if len(fr.Entries) == 0 {
				continue
			}
			for _, e := range fr.Entries {
				writeEvent(c, "log", e)
			}
			flusher.Flush()
		}
	}
}

// writeEvent 写一条 SSE 事件。
//
// 单行 JSON：data 里若出现换行会被 SSE 当成多行 data，
// 因此必须保证 payload 序列化后没有裸换行（json.Marshal 恰好满足）。
func writeEvent(c *gin.Context, name string, payload interface{}) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", name, b)
}

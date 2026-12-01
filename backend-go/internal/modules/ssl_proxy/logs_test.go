package ssl_proxy

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func newLogTestHandler(t *testing.T) (*Handler, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "svc-1"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	access := strings.Join([]string{
		`{"time":"2026-11-29T10:00:00+08:00","request_id":"r1","client":"10.0.0.1","method":"GET","uri":"/ok","status":200}`,
		`{"time":"2026-11-29T10:00:01+08:00","request_id":"r2","client":"10.0.0.2","method":"GET","uri":"/bad","status":500}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(root, "svc-1", "access.log"), []byte(access), 0o640); err != nil {
		t.Fatalf("write access: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "svc-1", "error.log"),
		[]byte("2026/11/29 10:00:00 [error] 1#0: *1 boom\n"), 0o640); err != nil {
		t.Fatalf("write error: %v", err)
	}
	return &Handler{logRoot: root}, root
}

func doLogsRequest(h *Handler, params gin.Params, query string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)
	c.Params = params
	h.Logs(c)
	return w
}

// TestLogsRejectsTraversal HTTP 层也必须拦住路径穿越（不能只靠 loghub 单测）。
func TestLogsRejectsTraversal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _ := newLogTestHandler(t)

	cases := []struct {
		id    string
		query string
	}{
		{"../../etc", "kind=passwd"},
		{"..", "kind=access"},
		{"svc-1", "kind=../../../etc/passwd"},
		{"svc-1", "kind=.."},
		{"a/b", "kind=access"},
	}
	for _, tc := range cases {
		w := doLogsRequest(h, gin.Params{{Key: "id", Value: tc.id}}, tc.query)
		if w.Code != http.StatusBadRequest {
			t.Errorf("id=%q query=%q 应返回 400，实际 %d（body=%s）",
				tc.id, tc.query, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "root:") {
			t.Errorf("错误响应泄露了文件内容：%s", w.Body.String())
		}
	}
}

// TestLogsReadsAndFilters 正常读取，且 tail 生效。
func TestLogsReadsAndFilters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _ := newLogTestHandler(t)

	w := doLogsRequest(h, gin.Params{{Key: "id", Value: "svc-1"}}, "kind=access&tail=1")
	if w.Code != http.StatusOK {
		t.Fatalf("应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			Entries []struct {
				Status int    `json:"status"`
				Level  string `json:"level"`
			} `json:"entries"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(resp.Data.Entries) != 1 || resp.Data.Entries[0].Status != 500 {
		t.Errorf("tail=1 应只返回最后一条(500)，实际 %+v", resp.Data.Entries)
	}

	w2 := doLogsRequest(h, gin.Params{{Key: "id", Value: "svc-1"}}, "kind=error&level=error")
	if w2.Code != http.StatusOK {
		t.Fatalf("error 日志应 200，实际 %d", w2.Code)
	}
}

// TestLogsMissingFile 文件不存在时返回空列表而不是 500。
func TestLogsMissingFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _ := newLogTestHandler(t)
	w := doLogsRequest(h, gin.Params{{Key: "id", Value: "no-such-svc"}}, "kind=access")
	if w.Code != http.StatusOK {
		t.Fatalf("应 200，实际 %d：%s", w.Code, w.Body.String())
	}
}

// TestLogSources 列出有日志的服务。
func TestLogSources(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _ := newLogTestHandler(t)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/ssl-proxies/logs/sources", nil)
	h.LogSources(c)

	if w.Code != http.StatusOK {
		t.Fatalf("应 200，实际 %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "svc-1") {
		t.Errorf("未列出 svc-1：%s", w.Body.String())
	}
}

// TestDownloadLogs 下载返回附件头；不存在时 404。
func TestDownloadLogs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _ := newLogTestHandler(t)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/ssl-proxies/svc-1/logs/download?kind=access", nil)
	c.Params = gin.Params{{Key: "id", Value: "svc-1"}}
	h.DownloadLogs(c)

	if w.Code != http.StatusOK {
		t.Fatalf("应 200，实际 %d", w.Code)
	}
	cd := w.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "attachment") || !strings.Contains(cd, "ssl-svc-1-access.log") {
		t.Errorf("Content-Disposition 异常：%q", cd)
	}

	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/ssl-proxies/no-such/logs/download?kind=access", nil)
	c2.Params = gin.Params{{Key: "id", Value: "no-such"}}
	h.DownloadLogs(c2)
	if w2.Code != http.StatusNotFound {
		t.Errorf("不存在时应 404，实际 %d", w2.Code)
	}
}

// TestStreamLogsSSE 走真实 HTTP：先推快照，再推增量。
func TestStreamLogsSSE(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, root := newLogTestHandler(t)

	r := gin.New()
	r.GET("/:id/logs/stream", h.StreamLogs)
	srv := httptest.NewServer(r)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		srv.URL+"/svc-1/logs/stream?kind=access&tail=10", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("Content-Type=%q，应为 text/event-stream", ct)
	}

	// 等首屏推完，再追加一条新日志
	time.Sleep(200 * time.Millisecond)
	f, err := os.OpenFile(filepath.Join(root, "svc-1", "access.log"), os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if _, err := f.WriteString(`{"time":"2026-11-29T10:00:05+08:00","method":"GET","uri":"/new","status":200}` + "\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	f.Close()

	sawReady, sawNew := false, false
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
		close(lines)
	}()

	deadline := time.After(5 * time.Second)
	for !(sawReady && sawNew) {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatal("流被提前关闭")
			}
			if strings.Contains(line, "event: ready") {
				sawReady = true
			}
			if strings.Contains(line, "/new") {
				sawNew = true
			}
		case <-deadline:
			t.Fatalf("超时：ready=%v new=%v", sawReady, sawNew)
		}
	}
}

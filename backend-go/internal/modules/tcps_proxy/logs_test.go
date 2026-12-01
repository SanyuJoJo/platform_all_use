package tcps_proxy

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestGetLogsTraversal TCPS 日志接口同样必须拦住路径穿越。
func TestGetLogsTraversal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	h := &Handler{logRoot: root}

	for _, id := range []string{"../../etc", "..", "a/b"} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/?kind=access", nil)
		c.Params = gin.Params{{Key: "id", Value: id}}
		h.GetLogs(c)
		if w.Code != http.StatusBadRequest {
			t.Errorf("id=%q 应 400，实际 %d", id, w.Code)
		}
	}

	// kind 非法同样拒绝
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/?kind=../../../etc/passwd", nil)
	c.Params = gin.Params{{Key: "id", Value: "svc"}}
	h.GetLogs(c)
	if w.Code != http.StatusBadRequest {
		t.Errorf("非法 kind 应 400，实际 %d", w.Code)
	}
}

// TestGetLogsReads 正常读取。
func TestGetLogsReads(t *testing.T) {
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "svc-1"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "svc-1", "error.log"),
		[]byte("2026/11/29 10:00:00 [error] 1#0: *1 connect() failed\n"), 0o640); err != nil {
		t.Fatalf("write: %v", err)
	}
	h := &Handler{logRoot: root}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/?kind=error", nil)
	c.Params = gin.Params{{Key: "id", Value: "svc-1"}}
	h.GetLogs(c)

	if w.Code != http.StatusOK {
		t.Fatalf("应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "connect() failed") {
		t.Errorf("响应未包含日志内容：%s", body)
	}
	if !strings.Contains(body, `"level":"error"`) {
		t.Errorf("级别未解析：%s", body)
	}
}

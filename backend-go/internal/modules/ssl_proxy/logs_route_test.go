package ssl_proxy

import (
	"testing"

	"github.com/gin-gonic/gin"
)

// TestRegisterRoutesNoConflict 路由注册不能 panic（gin 对静态段/参数段冲突很敏感），
// 并且三个日志接口必须真的挂上。
func TestRegisterRoutesNoConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &Handler{logRoot: t.TempDir()}

	func() {
		defer func() {
			if rec := recover(); rec != nil {
				t.Fatalf("Register panic：%v", rec)
			}
		}()
		h.Register(r.Group("/api/v1"))
	}()

	want := map[string]bool{
		"GET /api/v1/ssl-proxies/logs/sources":      false,
		"GET /api/v1/ssl-proxies/:id/logs":          false,
		"GET /api/v1/ssl-proxies/:id/logs/download": false,
		"GET /api/v1/ssl-proxies/:id/logs/stream":   false,
	}
	for _, rt := range r.Routes() {
		key := rt.Method + " " + rt.Path
		if _, ok := want[key]; ok {
			want[key] = true
		}
	}
	for k, found := range want {
		if !found {
			t.Errorf("路由缺失：%s", k)
		}
	}
}

package license

import (
	"testing"

	"github.com/gin-gonic/gin"
)

// routesFor 构造路由表，用于验证客户/厂商模式的接口差异。
func routesFor(t *testing.T, vendor bool) map[string]bool {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	h := NewHandler(nil)
	h.EnableVendorTools(vendor)
	h.RegisterRoutes(engine.Group("/api/v1"))

	out := make(map[string]bool)
	for _, r := range engine.Routes() {
		out[r.Method+" "+r.Path] = true
	}
	return out
}

// TestClientModeHidesVendorRoutes 客户模式不注册 parse-request。
func TestClientModeHidesVendorRoutes(t *testing.T) {
	routes := routesFor(t, false)
	if routes["POST /api/v1/license/parse-request"] {
		t.Fatal("客户模式不应注册 parse-request")
	}
	// 客户端仍保留的授权校验接口。
	for _, want := range []string{
		"GET /api/v1/license/status",
		"GET /api/v1/license/modules",
		"GET /api/v1/license/machine-code",
		"GET /api/v1/license/machine-request",
		"POST /api/v1/license/import",
	} {
		if !routes[want] {
			t.Fatalf("缺少客户端路由 %s", want)
		}
	}
	// Stage 2 已删除的客户端接口必须不存在。
	for _, gone := range []string{
		"POST /api/v1/license/activate",
		"POST /api/v1/license/clock/sync",
		"POST /api/v1/license/crl/import",
		"GET /api/v1/license/crl/status",
		"GET /api/v1/license/health",
		"GET /api/v1/license/audit",
	} {
		if routes[gone] {
			t.Fatalf("Stage 2 不应保留路由 %s", gone)
		}
	}
}

// TestVendorModeRegistersParseRequest 厂商模式才注册 parse-request。
func TestVendorModeRegistersParseRequest(t *testing.T) {
	routes := routesFor(t, true)
	if !routes["POST /api/v1/license/parse-request"] {
		t.Fatal("厂商模式应注册 parse-request")
	}
}

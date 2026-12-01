package audit_log

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// 中间件跳过的路径前缀（健康检查、文档、静态资源等）。
var SKIP_PATH_PREFIXES = []string{
	"/health",
	"/docs",
	"/redoc",
	"/openapi.json",
	"/favicon.ico",
	"/static",
}

// 路径中的模块段 → 平台 module_id 映射
var PATH_MODULE_MAP = map[string]string{
	"modules":    "module_manager",
	"audit-logs": "audit_log",
}

// HTTP 方法 → 操作类型映射
var METHOD_ACTION_MAP = map[string]string{
	"GET":    "view",
	"POST":   "create",
	"PUT":    "update",
	"PATCH":  "update",
	"DELETE": "delete",
}

// HTTP 状态码 → 粗略错误码映射（无法从 X-Error-Code 获取精确错误码时使用）
var STATUS_ERROR_MAP = map[int]int{
	400: 90001,
	401: 10001,
	403: 20051,
	404: 90002,
	409: 90003,
	422: 90004,
	429: 90008,
	500: 90000,
}

const (
	// ExportFormatCSV CSV 导出格式
	ExportFormatCSV = "csv"
	// ExportFormatJSON JSON 导出格式
	ExportFormatJSON = "json"
	// ExportMaxRows 单次导出最大行数
	ExportMaxRows = 10000
	// CSV_BOM UTF-8 BOM，兼容 Excel 中文显示
	CSV_BOM = "\ufeff"

	// maxBodySnapshot 请求体快照上限（字节）。
	maxBodySnapshot = 64 * 1024
	// redactValue 敏感字段落库时的占位符。
	redactValue = "***"
	// auditResponseKey gin.Context 中响应快照的键，由 Handler 显式写入。
	auditResponseKey = "audit_response_snapshot"
)

// SnapshotResponse 记录可审计的高风险响应字段（由 Handler 显式调用）。
//
// 只有 handler 主动声明“这里返回了可变更的关键字段”时才会生成 after 快照，
// 避免对全部响应体做无意义抓取与存储。
func SnapshotResponse(c *gin.Context, fields map[string]any) {
	if len(fields) == 0 {
		return
	}

	merged := make(map[string]any)
	if existing, ok := c.Get(auditResponseKey); ok {
		if m, ok := existing.(map[string]any); ok {
			for k, v := range m {
				merged[k] = v
			}
		}
	}

	for k, v := range fields {
		if _, risky := riskyFieldKeys[strings.ToLower(k)]; risky {
			merged[k] = v
		}
	}
	if len(merged) > 0 {
		c.Set(auditResponseKey, merged)
	}
}

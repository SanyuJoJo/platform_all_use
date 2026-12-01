package audit_log

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"backend-go/internal/middleware"
	"backend-go/internal/models"
	"backend-go/internal/security"
)

// riskyFieldKeys 需要进入 before/after 比对的高风险字段。
//
// 只对这些字段做值快照，既能回答“改了什么”，又不会把整份配置
// （可能包含证书私钥、密码）落进审计表。
var riskyFieldKeys = map[string]struct{}{
	"status":         {},
	"enabled":        {},
	"password":       {},
	"password_hash":  {},
	"role_ids":       {},
	"menu_ids":       {},
	"permissions":    {},
	"perms":          {},
	"cert_id":        {},
	"ca_id":          {},
	"cert_chain":     {},
	"private_key":    {},
	"listen_port":    {},
	"backend_addr":   {},
	"target_addr":    {},
	"upstreams":      {},
	"modules":        {},
	"module_id":      {},
	"scene_param":    {},
	"quotas":         {},
	"service_quotas": {},
	"max_services":   {},
	"max_users":      {},
	"expires_at":     {},
	"is_active":      {},
}

// AuditLogMiddleware 全局审计日志中间件。
//
// v1.3（B-03）：
//   - 记录 result（状态码摘要）、duration_ms、resource_name；
//   - 写请求保存 before（高风险字段的请求值）与 after（handler 主动声明的快照）；
//   - 只读 GET 默认不入库，导出/下载/查看私钥类保留；
//   - 登录/登出/刷新/改密等认证事件也走同一张表（由 RecordEvent 写入）。
//
// 记录逻辑用 defer 封装，保证正常返回、panic、Abort 都会落库；
// 记录本身为异步写入，不阻塞响应。
func AuditLogMiddleware(svc *Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		started := time.Now()

		if shouldSkip(path) {
			c.Next()
			return
		}
		if c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}

		moduleID, resource, resourceID := parsePath(path)
		if moduleID == "" {
			c.Next()
			return
		}

		// 只读请求默认不记录，只保留敏感读取（导出/下载/查看私钥）。
		isWrite := isWriteMethod(c.Request.Method)
		if !isWrite && !isSensitiveRead(path) {
			c.Next()
			return
		}

		userID, username := extractUserFromContext(c)
		if userID == nil {
			userID, username = extractUserFromToken(c, svc.cfg.SecretKey)
		}

		var before string
		if isWrite {
			before = snapshotRequestBody(c)
		}
		resourceName := deriveResourceName(c, path)

		ip := c.ClientIP()
		userAgent := c.Request.UserAgent()
		requestID := c.GetString(middleware.RequestIDKey)
		action := resolveAction(c.Request.Method, path)
		detail := fmt.Sprintf("%s %s", c.Request.Method, path)

		defer func() {
			statusCode := c.Writer.Status()
			if statusCode == 0 {
				statusCode = 500
			}

			status := "success"
			var errorCode *int
			if statusCode >= 400 {
				status = "fail"
				if v := c.Writer.Header().Get("X-Error-Code"); v != "" {
					if code, err := strconv.Atoi(v); err == nil {
						errorCode = &code
					}
				}
				if errorCode == nil {
					if code, ok := STATUS_ERROR_MAP[statusCode]; ok {
						errorCode = &code
					} else {
						code := 90000
						errorCode = &code
					}
				}
			}

			entry := &models.AuditLogOperation{
				UserID:       userID,
				Username:     username,
				ModuleID:     moduleID,
				Action:       action,
				Resource:     resource,
				ResourceID:   resourceID,
				ResourceName: strPtrOrNil(resourceName),
				Detail:       strPtrOrNil(detail),
				IP:           strPtrOrNil(ip),
				UserAgent:    strPtrOrNil(truncate(userAgent, 255)),
				Status:       status,
				ErrorCode:    errorCode,
				RequestID:    strPtrOrNil(requestID),
				Result:       strPtrOrNil(statusSummary(statusCode)),
			}

			duration := time.Since(started).Milliseconds()
			entry.DurationMS = &duration

			if status == "success" {
				entry.Before = strPtrOrNil(before)
				entry.After = strPtrOrNil(afterSnapshot(c))
			}

			svc.WriteOperationLogAsync(entry)
		}()

		c.Next()
	}
}

// statusSummary 生成“200 OK”形式的结果摘要。
func statusSummary(statusCode int) string {
	text := http.StatusText(statusCode)
	if text == "" {
		return strconv.Itoa(statusCode)
	}
	return fmt.Sprintf("%d %s", statusCode, text)
}

// isWriteMethod 判断是否为变更类请求。
func isWriteMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// isSensitiveRead 判断只读请求是否属于需要留痕的敏感读取。
func isSensitiveRead(path string) bool {
	for _, suffix := range []string{
		"/export",
		"/download",
		"/raw",
		"/key",
		"/private-key",
		"/config",
		"/logs",
	} {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return false
}

// sliceRiskyFields 从任意 map 中挑出高风险字段。
func sliceRiskyFields(payload map[string]any) map[string]any {
	filtered := make(map[string]any)
	for key, val := range payload {
		if _, ok := riskyFieldKeys[strings.ToLower(key)]; ok {
			filtered[key] = redactIfSensitive(key, val)
		}
	}
	return filtered
}

// snapshotRequestBody 读取并还原请求体，仅保留高风险字段。
func snapshotRequestBody(c *gin.Context) string {
	if c.Request.Body == nil {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxBodySnapshot+1))
	if err != nil {
		return ""
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))

	if int64(len(raw)) > maxBodySnapshot {
		return fmt.Sprintf(`{"truncated":true,"size":%d}`, len(raw))
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}

	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	filtered := sliceRiskyFields(payload)
	if len(filtered) == 0 {
		return ""
	}
	out, err := json.Marshal(filtered)
	if err != nil {
		return ""
	}
	return string(out)
}

// afterSnapshot 从 handler 写入的响应快照中筛选高风险字段。
func afterSnapshot(c *gin.Context) string {
	raw, ok := c.Get(auditResponseKey)
	if !ok {
		return ""
	}
	payload, ok := raw.(map[string]any)
	if !ok || len(payload) == 0 {
		return ""
	}
	filtered := sliceRiskyFields(payload)
	if len(filtered) == 0 {
		return ""
	}
	out, err := json.Marshal(filtered)
	if err != nil {
		return ""
	}
	return string(out)
}

// redactIfSensitive 对密码/私钥/密钥/令牌类字段替换为占位符。
func redactIfSensitive(key string, val any) any {
	lk := strings.ToLower(key)
	if strings.Contains(lk, "password") ||
		strings.Contains(lk, "private_key") ||
		strings.Contains(lk, "secret") ||
		strings.Contains(lk, "token") {
		return redactValue
	}
	return val
}

// deriveResourceName 推导可读的资源名。
//
// 优先 query 的 name；否则取路径类型段（如 /api/v1/csrs/1/key 取 csrs），
// 而不是 parsePath 的 resource（那里取的是对象段，可能是数字 ID）。
func deriveResourceName(c *gin.Context, path string) string {
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		name = pathResourceKind(path)
	}
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	return name
}

// pathResourceKind 去掉 /api/v1/ 前缀后的第一段（资源类型）。
func pathResourceKind(path string) string {
	const prefix = "/api/v1/"
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(path, prefix)
	if rest == "" {
		return ""
	}
	return strings.SplitN(rest, "/", 2)[0]
}

// strPtrOrNil 空字符串转 nil，非空返回指针。
func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// truncate 截断字符串（按字节），用于限制落库字段长度。
func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// shouldSkip 判断路径是否跳过审计。
//
// 精确匹配：path == prefix 或 path 以 prefix + "/" 开头，
// 避免 /health 误匹配 /health-check。
func shouldSkip(path string) bool {
	for _, prefix := range SKIP_PATH_PREFIXES {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	if path != "/api/v1" && !strings.HasPrefix(path, "/api/v1/") {
		return true
	}
	return false
}

// parsePath 从路径中提取 (module_id, resource, resource_id)。
func parsePath(path string) (string, *string, *string) {
	prefix := "/api/v1/"
	if !strings.HasPrefix(path, prefix) {
		return "", nil, nil
	}

	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	if len(parts) == 0 || parts[0] == "" {
		return "", nil, nil
	}

	pathModule := parts[0]
	moduleID, ok := PATH_MODULE_MAP[pathModule]
	if !ok {
		moduleID = pathModule
	}

	var resource *string
	var resourceID *string
	if len(parts) == 1 {
		resource = &pathModule
	} else {
		r := parts[1]
		resource = &r
		if len(parts) > 2 {
			rid := parts[2]
			resourceID = &rid
		}
	}
	return moduleID, resource, resourceID
}

// resolveAction 解析操作的 action。
func resolveAction(method, path string) string {
	if strings.HasSuffix(path, "/export") {
		return "export"
	}
	if strings.HasSuffix(path, "/download") {
		return "download"
	}
	if action, ok := METHOD_ACTION_MAP[method]; ok {
		return action
	}
	return strings.ToLower(method)
}

// extractUserFromContext 从 gin.Context 提取已认证用户信息。
func extractUserFromContext(c *gin.Context) (*uint, *string) {
	if v, ok := c.Get(middleware.ContextKeyUserID); ok {
		if uid, ok := v.(uint); ok {
			var username *string
			if u, ok := c.Get(middleware.ContextKeyUserInfo); ok {
				switch uc := u.(type) {
				case middleware.UserContext:
					if uc.Username != "" {
						username = &uc.Username
					}
				case *middleware.UserContext:
					if uc != nil && uc.Username != "" {
						username = &uc.Username
					}
				}
			}
			return &uid, username
		}
	}
	return nil, nil
}

// extractUserFromToken 从 Authorization 头解析 JWT 获取用户信息。
//
// 仅接受空类型（兼容旧 token）或 "access"，拒绝 refresh token，
// 避免在审计日志中记录非预期的 user_id。
func extractUserFromToken(c *gin.Context, secretKey string) (*uint, *string) {
	authHeader := c.GetHeader("Authorization")
	if !strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		return nil, nil
	}
	token := strings.TrimSpace(authHeader[7:])
	if token == "" {
		return nil, nil
	}

	claims, err := security.ParseToken(secretKey, token)
	if err != nil {
		return nil, nil
	}
	if claims.Type != "" && claims.Type != "access" {
		return nil, nil
	}

	var uid uint
	if _, err := fmt.Sscanf(claims.Subject, "%d", &uid); err != nil {
		return nil, nil
	}

	var username *string
	if claims.Username != "" {
		u := claims.Username
		username = &u
	}
	return &uid, username
}

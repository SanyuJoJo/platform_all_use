// backend-go/internal/modules/tcps_proxy/handler.go
package tcps_proxy

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"backend-go/internal/exception"
	"backend-go/internal/loghub"
	"backend-go/internal/middleware"
	"backend-go/internal/response"
)

// Handler TCPS 代理 HTTP 处理器。
type Handler struct {
	svc *Service
	// logRoot 代理日志根目录（测试可替换，生产用 LogRoot()）。
	logRoot string
}

// NewHandler 构造 TCPS 代理处理器。
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc, logRoot: LogRoot()}
}

// Register 注册 TCPS 代理路由（挂在受保护的 group 下）。
func (h *Handler) Register(group *gin.RouterGroup) {
	g := group.Group("/tcps-proxies")
	g.GET("", middleware.RequirePermission("ssl_proxy:tcps:view"), h.List)
	g.POST("", middleware.RequirePermission("ssl_proxy:tcps:create"), h.Create)
	g.GET("/:id", middleware.RequirePermission("ssl_proxy:tcps:view"), h.Get)
	g.PUT("/:id", middleware.RequirePermission("ssl_proxy:tcps:update"), h.Update)
	g.DELETE("/:id", middleware.RequirePermission("ssl_proxy:tcps:delete"), h.Delete)

	g.POST("/:id/start", middleware.RequirePermission("ssl_proxy:tcps:start"), h.Start)
	g.POST("/:id/stop", middleware.RequirePermission("ssl_proxy:tcps:stop"), h.Stop)
	g.POST("/:id/restart", middleware.RequirePermission("ssl_proxy:tcps:start"), h.Restart)

	g.POST("/check-port", middleware.RequirePermission("ssl_proxy:tcps:view"), h.CheckPort)
	g.GET("/:id/config", middleware.RequirePermission("ssl_proxy:tcps:config"), h.GetConfig)

	// 日志：查看 / 下载 / 实时跟随（复用同一个权限码）
	g.GET("/logs/sources", middleware.RequirePermission("ssl_proxy:tcps:logs"), h.LogSources)
	g.GET("/:id/logs", middleware.RequirePermission("ssl_proxy:tcps:logs"), h.GetLogs)
	g.GET("/:id/logs/download", middleware.RequirePermission("ssl_proxy:tcps:logs"), h.DownloadLogs)
	g.GET("/:id/logs/stream", middleware.RequirePermission("ssl_proxy:tcps:logs"), h.StreamLogs)

	g.POST("/batch/start", middleware.RequirePermission("ssl_proxy:tcps:start"), h.BatchStart)
	g.POST("/batch/stop", middleware.RequirePermission("ssl_proxy:tcps:stop"), h.BatchStop)

	g.GET("/available-certs", middleware.RequirePermission("ssl_proxy:tcps:view"), h.ListAvailableCerts)
}

// =============================================================================
// 统一响应
// =============================================================================

func respond(c *gin.Context, apiErr *APIError, data interface{}) {
	if apiErr != nil {
		response.Error(c, httpStatus(apiErr.Code), int(apiErr.Code), apiErr.Message, nil)
		return
	}
	response.Success(c, data, "success")
}

func httpStatus(code ErrCode) int {
	switch code {
	case ErrInvalidParam:
		return http.StatusBadRequest
	case ErrNotFound:
		return http.StatusNotFound
	case ErrPortConflict, ErrRunningConflict, ErrNameConflict:
		return http.StatusConflict
	case ErrPermission:
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}

func toAPIError(err error) *APIError {
	if ae, ok := err.(*APIError); ok {
		return ae
	}
	// 平台级错误（License 配额/授权拒绝等）保留原始错误码，
	// 避免被统一成 50000 而丢失语义。
	var pe *exception.PlatformError
	if errors.As(err, &pe) {
		return &APIError{Code: ErrCode(pe.Code), Message: pe.Message}
	}
	return newErr(50000, err.Error(), "")
}

// =============================================================================
// CRUD Handlers
// =============================================================================

// List 列表。
func (h *Handler) List(c *gin.Context) {
	var q ProxyListQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.Size <= 0 || q.Size > 200 {
		q.Size = 20
	}
	items, total, err := h.svc.List(&q)
	if err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	respond(c, nil, gin.H{
		"items": items,
		"total": total,
		"page":  q.Page,
		"size":  q.Size,
	})
}

// Create 新建。
func (h *Handler) Create(c *gin.Context) {
	var req ProxyCreateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "请求参数错误", err.Error()), nil)
		return
	}
	p, err := h.svc.Create(&req)
	if err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	respond(c, nil, p)
}

// Get 详情。
func (h *Handler) Get(c *gin.Context) {
	p, err := h.svc.Get(c.Param("id"))
	if err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	respond(c, nil, p)
}

// Update 编辑。
func (h *Handler) Update(c *gin.Context) {
	var req ProxyUpdateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "请求参数错误", err.Error()), nil)
		return
	}
	p, err := h.svc.Update(c.Param("id"), &req)
	if err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	respond(c, nil, p)
}

// Delete 删除。
func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Param("id")); err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	respond(c, nil, gin.H{"service_id": c.Param("id")})
}

// =============================================================================
// 生命周期 Handlers
// =============================================================================

// Start 启动。
func (h *Handler) Start(c *gin.Context) {
	id := c.Param("id")
	if err := h.svc.Start(id); err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	p, _ := h.svc.Get(id)
	respond(c, nil, gin.H{"service_id": id, "status": statusOf(p)})
}

// Stop 停止。
func (h *Handler) Stop(c *gin.Context) {
	id := c.Param("id")
	if err := h.svc.Stop(id); err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	p, _ := h.svc.Get(id)
	respond(c, nil, gin.H{"service_id": id, "status": statusOf(p)})
}

// Restart 重启。
func (h *Handler) Restart(c *gin.Context) {
	id := c.Param("id")
	if err := h.svc.Restart(id); err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	p, _ := h.svc.Get(id)
	respond(c, nil, gin.H{"service_id": id, "status": statusOf(p)})
}

// =============================================================================
// 端口 / 配置 / 日志 Handlers
// =============================================================================

// CheckPort 端口检测。
func (h *Handler) CheckPort(c *gin.Context) {
	var req PortCheckReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	res := h.svc.CheckPort(&req)
	respond(c, nil, res)
}

// GetConfig 查看 KV / Nginx 配置。
func (h *Handler) GetConfig(c *gin.Context) {
	kv, nginx, err := h.svc.GetConfig(c.Param("id"))
	if err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	respond(c, nil, gin.H{"kv": kv, "nginx": nginx})
}

// logTarget 解析并校验"服务 + 日志种类"对应的文件路径。
//
// 统一走 loghub.Path：kind 只能是 access/error，
// serviceID 需通过白名单正则与根目录越界校验。
func (h *Handler) logTarget(c *gin.Context) (string, loghub.Kind, loghub.ReadOptions, error) {
	kind, err := loghub.ParseKind(c.DefaultQuery("kind", string(loghub.KindError)))
	if err != nil {
		return "", "", loghub.ReadOptions{}, err
	}
	path, err := loghub.Path(h.logRoot, c.Param("id"), kind)
	if err != nil {
		return "", "", loghub.ReadOptions{}, err
	}

	limit := loghub.DefaultLimit
	if v := c.Query("tail"); v != "" {
		if n, convErr := strconv.Atoi(v); convErr == nil {
			limit = n
		}
	}

	opt := loghub.ReadOptions{
		Keyword: strings.TrimSpace(c.Query("keyword")),
		Level:   c.Query("level"),
		Limit:   limit,
	}
	return path, kind, opt, nil
}

// LogSources 列出有日志的服务。
func (h *Handler) LogSources(c *gin.Context) {
	respond(c, nil, gin.H{
		"root":  h.logRoot,
		"files": loghub.List(h.logRoot),
	})
}

// GetLogs 查看日志尾部，支持 kind / keyword / level / tail。
func (h *Handler) GetLogs(c *gin.Context) {
	path, kind, opt, err := h.logTarget(c)
	if err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	res, err := loghub.ReadFile(path, kind, opt)
	if err != nil {
		respond(c, newErr(ErrLogRead, "读取日志失败", err.Error()), nil)
		return
	}
	respond(c, nil, res)
}

// DownloadLogs 下载完整日志文件（GET + /download 会被审计中间件记录）。
func (h *Handler) DownloadLogs(c *gin.Context) {
	path, kind, _, err := h.logTarget(c)
	if err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	if st, statErr := os.Stat(path); statErr != nil || st.IsDir() {
		respond(c, newErr(ErrNotFound, "日志文件不存在", path), nil)
		return
	}
	name := fmt.Sprintf("tcps-%s-%s.log", c.Param("id"), kind)
	c.FileAttachment(path, name)
}

// StreamLogs SSE 实时跟随。
func (h *Handler) StreamLogs(c *gin.Context) {
	path, kind, opt, err := h.logTarget(c)
	if err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	loghub.Stream(c, path, kind, opt)
}

// =============================================================================
// 批量 Handlers
// =============================================================================

// BatchStart 批量启动。
func (h *Handler) BatchStart(c *gin.Context) {
	var req BatchReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	resp := h.svc.BatchStart(&req)
	respond(c, nil, resp)
}

// BatchStop 批量停止。
func (h *Handler) BatchStop(c *gin.Context) {
	var req BatchReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	resp := h.svc.BatchStop(&req)
	respond(c, nil, resp)
}

// =============================================================================
// 证书 Handlers
// =============================================================================

// ListAvailableCerts 可绑定证书列表。
func (h *Handler) ListAvailableCerts(c *gin.Context) {
	var q AvailableCertsQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	items, err := h.svc.ListAvailableCerts(q.Purpose, q.Protocol)
	if err != nil {
		respond(c, toAPIError(err), nil)
		return
	}
	respond(c, nil, gin.H{"items": items})
}

// =============================================================================
// 内部工具
// =============================================================================

func statusOf(p *PlatformTCPSProxy) string {
	if p == nil {
		return StatusStopped
	}
	return p.Status
}

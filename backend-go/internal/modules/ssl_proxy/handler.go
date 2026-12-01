// backend-go/internal/modules/ssl_proxy/handler.go
package ssl_proxy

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
)

// Handler 暴露 REST API
type Handler struct {
	svc *Service
	// logRoot 代理日志根目录（测试可替换，生产用 LogRoot 常量）。
	logRoot string
}

// NewHandler 构造 Handler
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc, logRoot: LogRoot}
}

// Register 注册路由（挂载在 protected 分组下，分组前缀应为 /api/v1）
func (h *Handler) Register(r gin.IRouter) {
	g := r.Group("/ssl-proxies")

	// 基础
	g.GET("", middleware.RequirePermission("ssl_proxy:proxy:view"), h.List)
	g.POST("", middleware.RequirePermission("ssl_proxy:proxy:create"), h.Create)

	// 静态段必须在 /:id 之前
	g.POST("/check-port", middleware.RequirePermission("ssl_proxy:proxy:view"), h.CheckPort)
	g.GET("/available-certs", middleware.RequirePermission("ssl_proxy:proxy:view"), h.AvailableCerts)
	g.POST("/batch/start", middleware.RequirePermission("ssl_proxy:proxy:start"), h.BatchStart)
	g.POST("/batch/stop", middleware.RequirePermission("ssl_proxy:proxy:stop"), h.BatchStop)

	// 动态段
	g.GET("/:id", middleware.RequirePermission("ssl_proxy:proxy:view"), h.Get)
	g.PUT("/:id", middleware.RequirePermission("ssl_proxy:proxy:update"), h.Update)
	g.DELETE("/:id", middleware.RequirePermission("ssl_proxy:proxy:delete"), h.Delete)
	g.POST("/:id/start", middleware.RequirePermission("ssl_proxy:proxy:start"), h.Start)
	g.POST("/:id/stop", middleware.RequirePermission("ssl_proxy:proxy:stop"), h.Stop)
	g.POST("/:id/restart", middleware.RequirePermission("ssl_proxy:proxy:start"), h.Restart)
	g.GET("/:id/config", middleware.RequirePermission("ssl_proxy:proxy:config"), h.GetConfig)

	// 日志：查看 / 下载 / 实时跟随（复用同一个权限码）
	g.GET("/logs/sources", middleware.RequirePermission("ssl_proxy:proxy:logs"), h.LogSources)
	g.GET("/:id/logs", middleware.RequirePermission("ssl_proxy:proxy:logs"), h.Logs)
	g.GET("/:id/logs/download", middleware.RequirePermission("ssl_proxy:proxy:logs"), h.DownloadLogs)
	g.GET("/:id/logs/stream", middleware.RequirePermission("ssl_proxy:proxy:logs"), h.StreamLogs)
}

// ---------- 基础 CRUD ----------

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
		respond(c, err, nil)
		return
	}
	respond(c, nil, gin.H{
		"items": items,
		"total": total,
		"page":  q.Page,
		"size":  q.Size,
	})
}

func (h *Handler) Create(c *gin.Context) {
	var req ProxyCreateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	p, err := h.svc.Create(&req)
	if err != nil {
		respond(c, err, nil)
		return
	}
	respond(c, nil, p)
}

func (h *Handler) Get(c *gin.Context) {
	p, err := h.svc.Get(c.Param("id"))
	if err != nil {
		respond(c, err, nil)
		return
	}
	respond(c, nil, p)
}

func (h *Handler) Update(c *gin.Context) {
	var req ProxyUpdateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	p, err := h.svc.Update(c.Param("id"), &req)
	if err != nil {
		respond(c, err, nil)
		return
	}
	respond(c, nil, p)
}

func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Param("id")); err != nil {
		respond(c, err, nil)
		return
	}
	respond(c, nil, gin.H{"service_id": c.Param("id")})
}

// ---------- 生命周期 ----------

func (h *Handler) Start(c *gin.Context) {
	if err := h.svc.Start(c.Param("id")); err != nil {
		respond(c, err, nil)
		return
	}
	respond(c, nil, gin.H{"service_id": c.Param("id"), "status": StatusRunning})
}

func (h *Handler) Stop(c *gin.Context) {
	if err := h.svc.Stop(c.Param("id")); err != nil {
		respond(c, err, nil)
		return
	}
	respond(c, nil, gin.H{"service_id": c.Param("id"), "status": StatusStopped})
}

func (h *Handler) Restart(c *gin.Context) {
	if err := h.svc.Restart(c.Param("id")); err != nil {
		respond(c, err, nil)
		return
	}
	respond(c, nil, gin.H{"service_id": c.Param("id"), "status": StatusRunning})
}

// ---------- 批量启停 ----------

func (h *Handler) BatchStart(c *gin.Context) {
	var req BatchReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	resp := h.svc.BatchStart(&req)
	respond(c, nil, resp)
}

func (h *Handler) BatchStop(c *gin.Context) {
	var req BatchReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	resp := h.svc.BatchStop(&req)
	respond(c, nil, resp)
}

// ---------- 端口检测 ----------

func (h *Handler) CheckPort(c *gin.Context) {
	var req PortCheckReq
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	res := NewPortChecker(h.svc.db).Check(&req)
	respond(c, nil, res)
}

// ---------- 证书目录查询 ----------

func (h *Handler) AvailableCerts(c *gin.Context) {
	var q AvailableCertsQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		respond(c, newErr(ErrInvalidParam, "参数错误", err.Error()), nil)
		return
	}
	items, err := h.svc.ListAvailableCerts(q.Purpose, q.Protocol)
	if err != nil {
		respond(c, err, nil)
		return
	}
	respond(c, nil, AvailableCertsResp{Items: items})
}

// ---------- 配置 / 日志 ----------

func (h *Handler) GetConfig(c *gin.Context) {
	kv, nginx, err := h.svc.GetConfig(c.Param("id"))
	if err != nil {
		respond(c, err, nil)
		return
	}
	respond(c, nil, gin.H{"kv": kv, "nginx": nginx})
}

// logTarget 解析并校验"服务 + 日志种类"对应的文件路径。
//
// 所有日志接口都走这里，保证：
//   - kind 只可能是 access / error；
//   - serviceID 通过白名单正则 + 根目录越界校验（见 loghub.Path）。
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

// LogSources 列出有日志的服务（供前端选择）。
func (h *Handler) LogSources(c *gin.Context) {
	respond(c, nil, gin.H{
		"root":  h.logRoot,
		"files": loghub.List(h.logRoot),
	})
}

// Logs 读取日志尾部，支持 kind / keyword / level / tail。
func (h *Handler) Logs(c *gin.Context) {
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

// DownloadLogs 下载完整日志文件。
//
// 注意：GET + 路径以 /download 结尾，会被审计中间件识别为敏感读取并落库
// （见 audit_log.isSensitiveRead），无需在这里手工写审计。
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

	name := fmt.Sprintf("ssl-%s-%s.log", c.Param("id"), kind)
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

// ---------- 响应封装 ----------

func respond(c *gin.Context, err error, data interface{}) {
	if err == nil {
		c.JSON(http.StatusOK, Resp{Code: 0, Message: "success", Data: data})
		return
	}
	// 平台级错误（如 License 配额/授权拒绝）：保留原始错误码与 HTTP 状态。
	// 否则会被下面的兼容分支吞成 500，前端无法区分"参数错"与"未授权"。
	var pe *exception.PlatformError
	if errors.As(err, &pe) {
		c.JSON(pe.HTTPStatus, Resp{Code: pe.Code, Message: pe.Message})
		return
	}
	if ae, ok := err.(*APIError); ok {
		c.JSON(httpStatusOf(ae.Code), Resp{
			Code:    int(ae.Code),
			Message: ae.Message,
			Data:    gin.H{"detail": ae.Detail},
		})
		return
	}
	c.JSON(http.StatusInternalServerError, Resp{Code: 50000, Message: err.Error()})
}

func httpStatusOf(code ErrCode) int {
	switch code {
	case ErrInvalidParam:
		return http.StatusBadRequest
	case ErrNotFound:
		return http.StatusNotFound
	case ErrPortConflict, ErrRunningConflict, ErrNameConflict: // ★ 加 NameConflict
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

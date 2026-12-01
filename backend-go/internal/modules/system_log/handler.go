package system_log

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"backend-go/internal/middleware"
	"backend-go/internal/response"
)

// Handler 应用日志 HTTP 处理器。
type Handler struct {
	svc *Service
}

// NewHandler 构造处理器。
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// RegisterRoutes 注册路由（分组前缀 /system-logs）。
//
// 权限沿用 audit_log:log:view：日志管理是一个页面，
// 再拆一个权限码只会让"能看审计、不能看应用日志"变成新的配置陷阱。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	g := r.Group("/system-logs", middleware.RequirePermission("audit_log:log:view"))
	g.GET("", h.List)
	g.GET("/modules", h.Modules)
	g.GET("/:id", h.Get)
}

// List 分页查询。
func (h *Handler) List(c *gin.Context) {
	q := Query{
		Page:      atoiDefault(c.Query("page"), 1),
		PageSize:  atoiDefault(c.Query("page_size"), 20),
		Level:     c.Query("level"),
		Module:    c.Query("module"),
		Keyword:   c.Query("keyword"),
		RequestID: c.Query("request_id"),
		StartTime: c.Query("start_time"),
		EndTime:   c.Query("end_time"),
	}
	data, err := h.svc.List(q)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, 50000, "查询应用日志失败", err.Error())
		return
	}
	response.Success(c, data, "success")
}

// Modules 返回出现过的模块。
func (h *Handler) Modules(c *gin.Context) {
	mods, err := h.svc.Modules()
	if err != nil {
		response.Error(c, http.StatusInternalServerError, 50000, "查询日志模块失败", err.Error())
		return
	}
	response.Success(c, mods, "success")
}

// Get 详情。
func (h *Handler) Get(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40001, "日志 ID 非法", err.Error())
		return
	}
	row, err := h.svc.Get(uint(id))
	if err != nil {
		response.Error(c, http.StatusNotFound, 40401, "日志不存在", err.Error())
		return
	}
	response.Success(c, row, "success")
}

func atoiDefault(s string, def int) int {
	if v, err := strconv.Atoi(s); err == nil {
		return v
	}
	return def
}

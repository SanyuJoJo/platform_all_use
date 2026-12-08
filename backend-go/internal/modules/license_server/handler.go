package license_server

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"backend-go/internal/middleware"
)

// Handler 签发服务 HTTP 处理器。
type Handler struct {
	svc *Service
	// Token 管理端接口的共享令牌；空表示不校验（仅限本机调试）。
	Token string
}

// NewHandler 构造处理器。
func NewHandler(svc *Service, token string) *Handler {
	return &Handler{svc: svc, Token: token}
}

// RegisterAdmin 在平台已认证的分组下注册管理端接口。
//
// 与 Register 的区别：
//   - 不再校验 X-Admin-Token，鉴权交给平台的 AuthMiddleware + RequirePermission；
//   - 路由前缀由调用方决定（主服务挂在 /api/v1/license-center）；
//   - 操作人从登录态取，不信任客户端自报的 X-Operator。
func (h *Handler) RegisterAdmin(g gin.IRouter) {
	g.POST("", h.Issue)
	g.GET("", h.List)
	g.GET("/:key", h.Get)
	g.POST("/:key/renew", h.Renew)
	g.POST("/:key/rebind", h.Rebind)
	g.POST("/:key/revoke", h.Revoke)
	g.PUT("/:key/quotas", h.SetQuotas)
	g.DELETE("/:key", h.Delete)
	g.POST("/crl/generate", h.GenerateCRL)
	g.GET("/crl/current", h.CurrentCRL)
}

// Register 注册路由。
//
// 管理端接口（/api/v1/licenses*）需要 X-Admin-Token；
// /api/v1/activate 是产品侧调用，凭激活码鉴权，不需要管理令牌。
func (h *Handler) Register(r *gin.Engine) {
	api := r.Group("/api/v1")

	api.POST("/activate", h.Activate)
	api.POST("/license/time", h.TimeToken)

	admin := api.Group("/licenses")
	admin.Use(h.adminAuth())
	admin.POST("", h.Issue)
	admin.GET("", h.List)
	admin.GET("/:key", h.Get)
	admin.POST("/:key/renew", h.Renew)
	admin.POST("/:key/rebind", h.Rebind)
	admin.POST("/:key/revoke", h.Revoke)
	admin.PUT("/:key/quotas", h.SetQuotas)
	admin.DELETE("/:key", h.Delete)
	admin.POST("/crl/generate", h.GenerateCRL)
	admin.GET("/crl/current", h.CurrentCRL)

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "license-server"})
	})
}

func (h *Handler) adminAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if strings.TrimSpace(h.Token) == "" {
			// 未配置令牌时放行，但这是危险配置，启动时已告警。
			c.Next()
			return
		}
		got := c.GetHeader("X-Admin-Token")
		if strings.TrimSpace(got) != h.Token {
			c.AbortWithStatusJSON(http.StatusUnauthorized,
				gin.H{"code": 401, "message": "管理令牌无效"})
			return
		}
		c.Next()
	}
}

// issueReq 签发请求体。
type issueReq struct {
	Customer         string          `json:"customer"`
	LicenseType      string          `json:"license_type"`
	MachineCode      string          `json:"machine_code"`
	MachineFPVersion int             `json:"machine_fp_version"`
	InstallPub       string          `json:"install_pub"`
	InstallID        string          `json:"install_id"`
	NotBefore        *time.Time      `json:"not_before"`
	ExpiresAt        time.Time       `json:"expires_at"`
	GraceDays        int             `json:"grace_days"`
	MaxServices      int             `json:"max_services"`
	ServiceQuotas    map[string]int  `json:"service_quotas"`
	MaxUsers         int             `json:"max_users"`
	Modules          []string        `json:"authorized_modules"`
	Features         map[string]bool `json:"features"`
	Limits           map[string]int  `json:"limits"`
	Issuer           string          `json:"issuer"`
	LicenseKey       string          `json:"license_key"`
}

// Issue POST /api/v1/licenses
func (h *Handler) Issue(c *gin.Context) {
	var req issueReq
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusUnprocessableEntity, "请求体格式错误："+err.Error())
		return
	}
	res, err := h.svc.Issue(c.Request.Context(), IssueRequest{
		Customer:         req.Customer,
		LicenseType:      req.LicenseType,
		MachineCode:      req.MachineCode,
		MachineFPVersion: req.MachineFPVersion,
		InstallPub:       req.InstallPub,
		InstallID:        req.InstallID,
		NotBefore:        req.NotBefore,
		ExpiresAt:        req.ExpiresAt,
		GraceDays:        req.GraceDays,
		MaxServices:      req.MaxServices,
		ServiceQuotas:    req.ServiceQuotas,
		MaxUsers:         req.MaxUsers,
		Modules:          req.Modules,
		Features:         req.Features,
		Limits:           req.Limits,
		Issuer:           req.Issuer,
		LicenseKey:       req.LicenseKey,
	}, operator(c))
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, res)
}

// List GET /api/v1/licenses
func (h *Handler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	list, total, err := h.svc.List(page, size, c.Query("keyword"))
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ok(c, gin.H{"items": list, "total": total, "page": page, "page_size": size})
}

// Get GET /api/v1/licenses/:key
func (h *Handler) Get(c *gin.Context) {
	rec, err := h.svc.Get(c.Param("key"))
	if err != nil {
		fail(c, http.StatusNotFound, err.Error())
		return
	}
	ok(c, rec)
}

type renewReq struct {
	ExpiresAt time.Time `json:"expires_at"`
	GraceDays *int      `json:"grace_days"`
}

// Renew POST /api/v1/licenses/:key/renew
func (h *Handler) Renew(c *gin.Context) {
	var req renewReq
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusUnprocessableEntity, "请求体格式错误："+err.Error())
		return
	}
	if req.ExpiresAt.IsZero() {
		fail(c, http.StatusUnprocessableEntity, "expires_at 必填")
		return
	}
	res, err := h.svc.Renew(c.Request.Context(), c.Param("key"), req.ExpiresAt, req.GraceDays, operator(c))
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, res)
}

type rebindReq struct {
	MachineCode      string `json:"machine_code"`
	InstallPub       string `json:"install_pub"`
	InstallID        string `json:"install_id"`
	MachineFPVersion int    `json:"machine_fp_version"`
}

// Rebind POST /api/v1/licenses/:key/rebind
func (h *Handler) Rebind(c *gin.Context) {
	var req rebindReq
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusUnprocessableEntity, "请求体格式错误："+err.Error())
		return
	}
	res, err := h.svc.Rebind(c.Request.Context(), c.Param("key"), req.MachineCode, operator(c), req.InstallPub, req.InstallID, req.MachineFPVersion)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, res)
}

type revokeReq struct {
	Reason string `json:"reason"`
}

// Revoke POST /api/v1/licenses/:key/revoke
func (h *Handler) Revoke(c *gin.Context) {
	var req revokeReq
	_ = c.ShouldBindJSON(&req)
	if err := h.svc.Revoke(c.Request.Context(), c.Param("key"), req.Reason, operator(c)); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, gin.H{"license_key": c.Param("key"), "revoked": true})
}

// Delete DELETE /:key 删除签发记录。
func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), c.Param("key"), operator(c)); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, gin.H{"license_key": c.Param("key"), "deleted": true})
}

type quotasReq struct {
	ServiceQuotas map[string]int `json:"service_quotas"`
	MaxServices   *int           `json:"max_services"`
	MaxUsers      *int           `json:"max_users"`
}

// SetQuotas PUT /api/v1/licenses/:key/quotas
func (h *Handler) SetQuotas(c *gin.Context) {
	var req quotasReq
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusUnprocessableEntity, "请求体格式错误："+err.Error())
		return
	}
	res, err := h.svc.SetQuotas(c.Request.Context(), c.Param("key"),
		req.ServiceQuotas, req.MaxServices, req.MaxUsers, operator(c))
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, res)
}

type activateReq struct {
	ActivationCode string `json:"activation_code"`
	MachineCode    string `json:"machine_code"`
	InstallPub     string `json:"install_pub"`
	InstallID      string `json:"install_id"`
}

// Activate POST /api/v1/activate
func (h *Handler) Activate(c *gin.Context) {
	var req activateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusUnprocessableEntity, "请求体格式错误："+err.Error())
		return
	}
	res, err := h.svc.Activate(c.Request.Context(), req.ActivationCode, req.MachineCode, req.InstallPub, req.InstallID)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, res)
}

// TimeToken POST /api/v1/license/time
func (h *Handler) TimeToken(c *gin.Context) {
	var req TimeTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusUnprocessableEntity, "请求体格式错误："+err.Error())
		return
	}
	res, err := h.svc.IssueTimeToken(c.Request.Context(), req)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, res)
}

// GenerateCRL POST /crl/generate
func (h *Handler) GenerateCRL(c *gin.Context) {
	res, err := h.svc.GenerateCRL(c.Request.Context(), operator(c))
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, res)
}

// CurrentCRL GET /crl/current
func (h *Handler) CurrentCRL(c *gin.Context) {
	res, err := h.svc.CurrentCRL()
	if err != nil {
		fail(c, http.StatusNotFound, err.Error())
		return
	}
	ok(c, res)
}

// operator 返回审计里的操作人。
//
// 优先取平台登录态：X-Operator 是客户端可控的，
// 只在独立进程模式下作为兜底（那时另有管理令牌鉴权）。
func operator(c *gin.Context) string {
	if u, ok := middleware.GetCurrentUser(c); ok && strings.TrimSpace(u.Username) != "" {
		return u.Username
	}
	if v := strings.TrimSpace(c.GetHeader("X-Operator")); v != "" {
		return v
	}
	return "license-server"
}

func ok(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": data})
}

func fail(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{"code": status, "message": msg})
}

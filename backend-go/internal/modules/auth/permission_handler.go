package auth

import (
	"backend-go/internal/middleware"
	"backend-go/internal/response"
	"github.com/gin-gonic/gin"
)

// RegisterPermissionRoutes 注册权限管理路由（受保护）。
func (h *Handler) RegisterPermissionRoutes(r *gin.RouterGroup) {
	perms := r.Group("/auth/permissions")
	perms.GET("", middleware.RequirePermission("auth:permission:view"), h.ListPermissions)
	perms.GET("/modules/:module_id", middleware.RequirePermission("auth:permission:view"), h.GetPermissionsByModule)
	// 三方一致性检查：字典 / 菜单 / 路由清单。只读，权限与列表相同。
	perms.GET("/consistency", middleware.RequirePermission("auth:permission:view"), h.PermissionConsistency)
}

// ListPermissions 查询权限列表。
func (h *Handler) ListPermissions(c *gin.Context) {
	moduleID := c.Query("module_id")
	resource := c.Query("resource")
	data, err := h.svc.ListPermissions(moduleID, resource)
	if err != nil {
		handleError(c, err)
		return
	}
	response.Success(c, data, "success")
}

// GetPermissionsByModule 获取指定模块的所有权限。
func (h *Handler) GetPermissionsByModule(c *gin.Context) {
	moduleID := c.Param("module_id")
	data, err := h.svc.GetPermissionsByModule(moduleID)
	if err != nil {
		handleError(c, err)
		return
	}
	response.Success(c, data, "success")
}

// PermissionConsistency 权限字典 / 菜单 / 路由清单三方一致性检查。
//
// 供权限页展示与运维排障使用：只读接口，与权限列表同权限。
func (h *Handler) PermissionConsistency(c *gin.Context) {
	data, err := h.svc.PermissionConsistencyReport()
	if err != nil {
		handleError(c, err)
		return
	}
	response.Success(c, data, "success")
}

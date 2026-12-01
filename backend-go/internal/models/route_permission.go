package models

import (
	"time"

	"gorm.io/gorm"
)

// RoutePermission 路由-权限映射表（platform_route_permission）。
//
// 定位（v1.1 起）：
//   - 本表是“接口权限清单”，用于展示、审计与启动自检；
//   - 实际鉴权由各 Handler 注册路由时的 middleware.RequirePermission 完成；
//   - 本表不再参与运行时放行，避免“改表即改权限”的风险。
//
// 约定：
//   - HTTPMethod 大写（GET/POST/PUT/DELETE/PATCH/HEAD/OPTIONS）；
//   - RoutePattern 必须与 c.FullPath() 一致（含 :param 占位符）；
//   - PermissionCode 对应 auth_permission.code；
//   - 同 (method, pattern) 可配置多个权限码，仅用于清单展示。
type RoutePermission struct {
	ID             uint   `gorm:"primaryKey;autoIncrement" json:"id"`
	HTTPMethod     string `gorm:"size:10;not null" json:"httpMethod"`
	RoutePattern   string `gorm:"size:255;not null;index:idx_rp_method_pattern" json:"routePattern"`
	PermissionCode string `gorm:"size:100;not null;index" json:"permissionCode"`
	ModuleID       string `gorm:"size:50;not null;default:'';index" json:"moduleId"`
	Status         int8   `gorm:"not null;default:0;index" json:"status"`
	Description    string `gorm:"size:255;not null;default:''" json:"description"`
	// SeedSource 来源标记："builtin" = 由种子写入，"" = 运维手工添加。
	//
	// 用途：只清理种子来源且已不再存在于代码里的陈旧行，
	// 不会误删运维自建的自定义映射。
	SeedSource string    `gorm:"size:20;not null;default:'';index" json:"seedSource,omitempty"`
	CreatedAt  time.Time `gorm:"not null;default:CURRENT_TIMESTAMP" json:"createdAt"`
	UpdatedAt  time.Time `gorm:"not null;default:CURRENT_TIMESTAMP" json:"updatedAt"`
}

// TableName 指定表名。
func (RoutePermission) TableName() string { return "platform_route_permission" }

// EnsureRoutePermissionSchema 开发环境确保路由权限表存在。
func EnsureRoutePermissionSchema(db *gorm.DB) error {
	return db.AutoMigrate(&RoutePermission{})
}

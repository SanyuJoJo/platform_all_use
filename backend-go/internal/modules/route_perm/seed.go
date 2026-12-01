package route_perm

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"backend-go/internal/models"
)

// seedRoutePermissions 路由权限清单种子。
//
// 约定：
//   - /api/v1/menus/routers 不配置，所有登录用户可访问；
//   - pattern 必须与 Gin c.FullPath() 完全一致（含 /api/v1 前缀和 :param）；
//   - 本表仅作为“接口权限清单”，实际鉴权由 Handler 的 RequirePermission 完成；
//   - 启动自检会比对“清单 vs 代码”，缺失/多余只告警或 Fatal，不参与放行。
//
// 覆盖范围：
//   - 菜单管理、路由权限管理（动态路由自身）
//   - 用户 / 角色 / 模块 / 审计 / License
//   - SSL 代理 HTTP（ssl_proxies）
//   - SSL 代理 TCPS（tcps-proxies，4 层 TCP/TLS）
//   - Crypto 控制台（CA / Cert / CSR / CRL / Key / Task）
var seedRoutePermissions = []models.RoutePermission{
	// =====================================================================
	// 菜单管理
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/menus", PermissionCode: "auth:menu:view", ModuleID: "auth", Description: "菜单列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/menus/tree", PermissionCode: "auth:menu:view", ModuleID: "auth", Description: "菜单树"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/menus/micro-apps", PermissionCode: "auth:menu:view", ModuleID: "auth", Description: "已知微应用列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/menus/detail/:id", PermissionCode: "auth:menu:view", ModuleID: "auth", Description: "菜单详情"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/menus", PermissionCode: "auth:menu:create", ModuleID: "auth", Description: "新增菜单"},
	{HTTPMethod: "PUT", RoutePattern: "/api/v1/menus/detail/:id", PermissionCode: "auth:menu:update", ModuleID: "auth", Description: "修改菜单"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/menus/detail/:id", PermissionCode: "auth:menu:delete", ModuleID: "auth", Description: "删除菜单"},

	// =====================================================================
	// 路由权限管理
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/route-permissions", PermissionCode: "auth:route_perm:view", ModuleID: "auth", Description: "路由权限列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/route-permissions", PermissionCode: "auth:route_perm:create", ModuleID: "auth", Description: "新增路由权限"},
	{HTTPMethod: "PUT", RoutePattern: "/api/v1/route-permissions/:id", PermissionCode: "auth:route_perm:update", ModuleID: "auth", Description: "修改路由权限"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/route-permissions/:id", PermissionCode: "auth:route_perm:delete", ModuleID: "auth", Description: "删除路由权限"},

	// =====================================================================
	// 用户管理
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/auth/users", PermissionCode: "auth:user:view", ModuleID: "auth", Description: "用户列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/auth/users", PermissionCode: "auth:user:create", ModuleID: "auth", Description: "创建用户"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/auth/users/:user_id", PermissionCode: "auth:user:view", ModuleID: "auth", Description: "用户详情"},
	{HTTPMethod: "PUT", RoutePattern: "/api/v1/auth/users/:user_id", PermissionCode: "auth:user:edit", ModuleID: "auth", Description: "更新用户"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/auth/users/:user_id", PermissionCode: "auth:user:delete", ModuleID: "auth", Description: "删除用户"},
	{HTTPMethod: "PATCH", RoutePattern: "/api/v1/auth/users/:user_id/status", PermissionCode: "auth:user:edit", ModuleID: "auth", Description: "启用/禁用用户"},
	{HTTPMethod: "PATCH", RoutePattern: "/api/v1/auth/users/:user_id/password", PermissionCode: "auth:user:edit", ModuleID: "auth", Description: "重置用户密码"},

	// =====================================================================
	// 权限字典
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/auth/permissions", PermissionCode: "auth:permission:view", ModuleID: "auth", Description: "权限列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/auth/permissions/modules/:module_id", PermissionCode: "auth:permission:view", ModuleID: "auth", Description: "按模块查询权限"},

	// =====================================================================
	// 角色管理
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/auth/roles", PermissionCode: "auth:role:view", ModuleID: "auth", Description: "角色列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/auth/roles/:id", PermissionCode: "auth:role:view", ModuleID: "auth", Description: "角色详情"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/auth/roles", PermissionCode: "auth:role:create", ModuleID: "auth", Description: "新增角色"},
	{HTTPMethod: "PUT", RoutePattern: "/api/v1/auth/roles/:id", PermissionCode: "auth:role:edit", ModuleID: "auth", Description: "修改角色"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/auth/roles/:id", PermissionCode: "auth:role:delete", ModuleID: "auth", Description: "删除角色"},

	// =====================================================================
	// 模块管理
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/modules", PermissionCode: "module_manager:module:view", ModuleID: "module_manager", Description: "模块列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/modules", PermissionCode: "module_manager:module:create", ModuleID: "module_manager", Description: "安装模块"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/modules/upload", PermissionCode: "module_manager:module:create", ModuleID: "module_manager", Description: "上传并安装模块"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/modules/:module_id", PermissionCode: "module_manager:module:delete", ModuleID: "module_manager", Description: "卸载模块"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/modules/:module_id/enable", PermissionCode: "module_manager:module:edit", ModuleID: "module_manager", Description: "启用模块"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/modules/:module_id/disable", PermissionCode: "module_manager:module:edit", ModuleID: "module_manager", Description: "禁用模块"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/modules/:module_id/upgrade", PermissionCode: "module_manager:module:edit", ModuleID: "module_manager", Description: "升级模块"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/modules/:module_id/config", PermissionCode: "module_manager:module:view", ModuleID: "module_manager", Description: "查看模块配置"},
	{HTTPMethod: "PUT", RoutePattern: "/api/v1/modules/:module_id/config", PermissionCode: "module_manager:module:edit", ModuleID: "module_manager", Description: "更新模块配置"},

	// =====================================================================
	// 日志审计
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/audit-logs", PermissionCode: "audit_log:log:view", ModuleID: "audit_log", Description: "日志列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/audit-logs/export", PermissionCode: "audit_log:log:export", ModuleID: "audit_log", Description: "导出日志"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/audit-logs/:log_id", PermissionCode: "audit_log:log:view", ModuleID: "audit_log", Description: "日志详情"},

	// =====================================================================
	// License 管理
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/license/status", PermissionCode: "license:license:view", ModuleID: "license", Description: "License 状态"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/license/machine-code", PermissionCode: "license:license:view", ModuleID: "license", Description: "本机机器码（签发绑定用）"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/license/machine-request", PermissionCode: "license:license:view", ModuleID: "license", Description: "下载本机申请文件"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/license/parse-request", PermissionCode: "license:license:view", ModuleID: "license", Description: "解析申请串并校验完整性"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/license/modules", PermissionCode: "license:license:view", ModuleID: "license", Description: "授权模块列表"},
	// License 签发中心（服务端签发/续期/吊销；与导入接口分开授权）
	{HTTPMethod: "POST", RoutePattern: "/api/v1/license-center", PermissionCode: "license:center:manage", ModuleID: "license", Description: "签发 License"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/license-center", PermissionCode: "license:center:manage", ModuleID: "license", Description: "已签发 License 列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/license-center/:key", PermissionCode: "license:center:manage", ModuleID: "license", Description: "已签发 License 详情"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/license-center/:key/renew", PermissionCode: "license:center:manage", ModuleID: "license", Description: "续期 License"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/license-center/:key/rebind", PermissionCode: "license:center:manage", ModuleID: "license", Description: "换绑机器码"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/license-center/:key/revoke", PermissionCode: "license:center:manage", ModuleID: "license", Description: "吊销 License"},
	{HTTPMethod: "PUT", RoutePattern: "/api/v1/license-center/:key/quotas", PermissionCode: "license:center:manage", ModuleID: "license", Description: "调整服务配额"},

	// 应用系统日志（WARN/ERROR 入库）
	{HTTPMethod: "GET", RoutePattern: "/api/v1/system-logs", PermissionCode: "audit_log:log:view", ModuleID: "audit_log", Description: "应用日志列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/system-logs/:id", PermissionCode: "audit_log:log:view", ModuleID: "audit_log", Description: "应用日志详情"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/license/import", PermissionCode: "license:license:create", ModuleID: "license", Description: "导入 License"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/license/activate", PermissionCode: "license:license:create", ModuleID: "license", Description: "激活 License"},

	// =====================================================================
	// 音视频管理（media / live）
	//
	// 下载/播放直链在未受保护组，由 handler 手工 token 校验，不在此清单。
	// =====================================================================
	{HTTPMethod: "POST", RoutePattern: "/api/v1/media/upload/init", PermissionCode: "media:media:upload", ModuleID: "media", Description: "初始化上传"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/media/upload/chunk", PermissionCode: "media:media:upload", ModuleID: "media", Description: "上传分片"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/media/upload/complete", PermissionCode: "media:media:upload", ModuleID: "media", Description: "完成上传"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/media/list", PermissionCode: "media:media:view", ModuleID: "media", Description: "媒体列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/media/:id", PermissionCode: "media:media:view", ModuleID: "media", Description: "媒体详情"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/media/:id", PermissionCode: "media:media:delete", ModuleID: "media", Description: "删除媒体"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/media/:id/play", PermissionCode: "media:media:view", ModuleID: "media", Description: "播放媒体"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/live/rooms", PermissionCode: "media:live:push", ModuleID: "media", Description: "创建直播间"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/live/rooms", PermissionCode: "media:live:play", ModuleID: "media", Description: "直播间列表"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/live/rooms/:id", PermissionCode: "media:live:stop", ModuleID: "media", Description: "删除直播间"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/live/push/start", PermissionCode: "media:live:push", ModuleID: "media", Description: "开始推流"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/live/push/stop", PermissionCode: "media:live:stop", ModuleID: "media", Description: "停止推流"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/live/push/webrtc", PermissionCode: "media:live:push", ModuleID: "media", Description: "WebRTC 推流"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/live/proxy/add", PermissionCode: "media:live:push", ModuleID: "media", Description: "添加拉流代理"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/live/proxy/remove", PermissionCode: "media:live:stop", ModuleID: "media", Description: "移除拉流代理"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/live/proxy/start", PermissionCode: "media:live:push", ModuleID: "media", Description: "启动拉流代理"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/live/proxy/:streamId", PermissionCode: "media:live:stop", ModuleID: "media", Description: "停止拉流代理"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/live/streams", PermissionCode: "media:live:play", ModuleID: "media", Description: "流列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/live/play/:streamId", PermissionCode: "media:live:play", ModuleID: "media", Description: "播放流"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/live/engine/status", PermissionCode: "media:live:play", ModuleID: "media", Description: "引擎状态"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/live/engine/start", PermissionCode: "media:live:push", ModuleID: "media", Description: "启动引擎"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/live/engine/stop", PermissionCode: "media:live:stop", ModuleID: "media", Description: "停止引擎"},

	// =====================================================================
	// SSL 代理 — HTTP 管理（4 层 ssl-proxies 之外的 7 层 HTTP 反代）
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/ssl-proxies", PermissionCode: "ssl_proxy:proxy:view", ModuleID: "ssl_proxy", Description: "代理列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/ssl-proxies", PermissionCode: "ssl_proxy:proxy:create", ModuleID: "ssl_proxy", Description: "新建代理"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/ssl-proxies/:id", PermissionCode: "ssl_proxy:proxy:view", ModuleID: "ssl_proxy", Description: "代理详情"},
	{HTTPMethod: "PUT", RoutePattern: "/api/v1/ssl-proxies/:id", PermissionCode: "ssl_proxy:proxy:update", ModuleID: "ssl_proxy", Description: "编辑代理"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/ssl-proxies/:id", PermissionCode: "ssl_proxy:proxy:delete", ModuleID: "ssl_proxy", Description: "删除代理"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/ssl-proxies/:id/start", PermissionCode: "ssl_proxy:proxy:start", ModuleID: "ssl_proxy", Description: "启动代理"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/ssl-proxies/:id/stop", PermissionCode: "ssl_proxy:proxy:stop", ModuleID: "ssl_proxy", Description: "停止代理"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/ssl-proxies/:id/restart", PermissionCode: "ssl_proxy:proxy:start", ModuleID: "ssl_proxy", Description: "重启代理（复用启动权限）"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/ssl-proxies/:id/config", PermissionCode: "ssl_proxy:proxy:config", ModuleID: "ssl_proxy", Description: "查看代理配置"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/ssl-proxies/:id/logs", PermissionCode: "ssl_proxy:proxy:logs", ModuleID: "ssl_proxy", Description: "查看代理日志"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/ssl-proxies/:id/logs/download", PermissionCode: "ssl_proxy:proxy:logs", ModuleID: "ssl_proxy", Description: "下载代理日志（写审计）"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/ssl-proxies/:id/logs/stream", PermissionCode: "ssl_proxy:proxy:logs", ModuleID: "ssl_proxy", Description: "实时跟随代理日志（SSE）"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/ssl-proxies/logs/sources", PermissionCode: "ssl_proxy:proxy:logs", ModuleID: "ssl_proxy", Description: "有日志的代理列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/ssl-proxies/batch/start", PermissionCode: "ssl_proxy:proxy:start", ModuleID: "ssl_proxy", Description: "批量启动"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/ssl-proxies/batch/stop", PermissionCode: "ssl_proxy:proxy:stop", ModuleID: "ssl_proxy", Description: "批量停止"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/ssl-proxies/check-port", PermissionCode: "ssl_proxy:proxy:view", ModuleID: "ssl_proxy", Description: "端口占用检查"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/ssl-proxies/available-certs", PermissionCode: "ssl_proxy:proxy:view", ModuleID: "ssl_proxy", Description: "可绑定证书列表"},

	// =====================================================================
	// ★ SSL 代理 — TCPS 管理（4 层 TCP/TLS 代理）
	//
	// 与 HTTP 管理完全隔离：
	//   - API 前缀 /api/v1/tcps-proxies
	//   - 权限码 ssl_proxy:tcps:*
	//   - 数据表 platform_tcps_proxy
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/tcps-proxies", PermissionCode: "ssl_proxy:tcps:view", ModuleID: "ssl_proxy", Description: "TCPS 列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/tcps-proxies", PermissionCode: "ssl_proxy:tcps:create", ModuleID: "ssl_proxy", Description: "新建 TCPS"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/tcps-proxies/:id", PermissionCode: "ssl_proxy:tcps:view", ModuleID: "ssl_proxy", Description: "TCPS 详情"},
	{HTTPMethod: "PUT", RoutePattern: "/api/v1/tcps-proxies/:id", PermissionCode: "ssl_proxy:tcps:update", ModuleID: "ssl_proxy", Description: "编辑 TCPS"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/tcps-proxies/:id", PermissionCode: "ssl_proxy:tcps:delete", ModuleID: "ssl_proxy", Description: "删除 TCPS"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/tcps-proxies/:id/start", PermissionCode: "ssl_proxy:tcps:start", ModuleID: "ssl_proxy", Description: "启动 TCPS"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/tcps-proxies/:id/stop", PermissionCode: "ssl_proxy:tcps:stop", ModuleID: "ssl_proxy", Description: "停止 TCPS"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/tcps-proxies/:id/restart", PermissionCode: "ssl_proxy:tcps:start", ModuleID: "ssl_proxy", Description: "重启 TCPS（复用启动权限）"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/tcps-proxies/:id/config", PermissionCode: "ssl_proxy:tcps:config", ModuleID: "ssl_proxy", Description: "TCPS 配置查看"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/tcps-proxies/:id/logs", PermissionCode: "ssl_proxy:tcps:logs", ModuleID: "ssl_proxy", Description: "TCPS 日志查看"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/tcps-proxies/:id/logs/download", PermissionCode: "ssl_proxy:tcps:logs", ModuleID: "ssl_proxy", Description: "下载 TCPS 日志（写审计）"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/tcps-proxies/:id/logs/stream", PermissionCode: "ssl_proxy:tcps:logs", ModuleID: "ssl_proxy", Description: "实时跟随 TCPS 日志（SSE）"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/tcps-proxies/logs/sources", PermissionCode: "ssl_proxy:tcps:logs", ModuleID: "ssl_proxy", Description: "有日志的 TCPS 列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/tcps-proxies/batch/start", PermissionCode: "ssl_proxy:tcps:start", ModuleID: "ssl_proxy", Description: "TCPS 批量启动"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/tcps-proxies/batch/stop", PermissionCode: "ssl_proxy:tcps:stop", ModuleID: "ssl_proxy", Description: "TCPS 批量停止"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/tcps-proxies/check-port", PermissionCode: "ssl_proxy:tcps:view", ModuleID: "ssl_proxy", Description: "TCPS 端口检测"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/tcps-proxies/available-certs", PermissionCode: "ssl_proxy:tcps:view", ModuleID: "ssl_proxy", Description: "TCPS 可绑定证书"},

	// =====================================================================
	// Crypto 控制台
	// =====================================================================

	// CA
	{HTTPMethod: "GET", RoutePattern: "/api/v1/cas", PermissionCode: "crypto_console:ca:view", ModuleID: "crypto", Description: "CA 列表"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/cas/domains", PermissionCode: "crypto_console:ca:view", ModuleID: "crypto", Description: "CA 域列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/cas/domains", PermissionCode: "crypto_console:ca:create", ModuleID: "crypto", Description: "创建 CA 域"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/cas/domains/:name", PermissionCode: "crypto_console:ca:delete", ModuleID: "crypto", Description: "删除 CA 域"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/cas/import", PermissionCode: "crypto_console:ca:import", ModuleID: "crypto", Description: "导入 CA"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/cas/:ca_id", PermissionCode: "crypto_console:ca:view", ModuleID: "crypto", Description: "CA 详情"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/cas/:ca_id/detail", PermissionCode: "crypto_console:ca:view", ModuleID: "crypto", Description: "CA 详细信息"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/cas/:ca_id/export", PermissionCode: "crypto_console:ca:export", ModuleID: "crypto", Description: "导出 CA"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/cas/:ca_id/download", PermissionCode: "crypto_console:ca:export", ModuleID: "crypto", Description: "下载 CA"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/cas/:ca_id", PermissionCode: "crypto_console:ca:delete", ModuleID: "crypto", Description: "删除 CA"},

	// 证书
	{HTTPMethod: "GET", RoutePattern: "/api/v1/certs", PermissionCode: "crypto_console:cert:view", ModuleID: "crypto", Description: "证书列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/certs/sign", PermissionCode: "crypto_console:cert:sign", ModuleID: "crypto", Description: "签发证书"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/certs/import", PermissionCode: "crypto_console:cert:import", ModuleID: "crypto", Description: "导入证书"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/certs/dual/import", PermissionCode: "crypto_console:cert:import", ModuleID: "crypto", Description: "导入双证书"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/certs/envelope/query", PermissionCode: "crypto_console:cert:view", ModuleID: "crypto", Description: "查询信封"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/certs/:cert_id", PermissionCode: "crypto_console:cert:view", ModuleID: "crypto", Description: "证书详情"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/certs/:cert_id/detail", PermissionCode: "crypto_console:cert:view", ModuleID: "crypto", Description: "证书详细信息"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/certs/:cert_id/export", PermissionCode: "crypto_console:cert:export", ModuleID: "crypto", Description: "导出证书"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/certs/:cert_id", PermissionCode: "crypto_console:cert:delete", ModuleID: "crypto", Description: "删除证书"},

	// CSR
	{HTTPMethod: "GET", RoutePattern: "/api/v1/csrs", PermissionCode: "crypto_console:csr:view", ModuleID: "crypto", Description: "CSR 列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/csrs/import", PermissionCode: "crypto_console:csr:create", ModuleID: "crypto", Description: "导入 CSR"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/csrs/:csr_id", PermissionCode: "crypto_console:csr:view", ModuleID: "crypto", Description: "CSR 详情"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/csrs/:csr_id/download", PermissionCode: "crypto_console:csr:view", ModuleID: "crypto", Description: "下载 CSR"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/csrs/:csr_id/key", PermissionCode: "crypto_console:csr:view", ModuleID: "crypto", Description: "下载私钥"},
	{HTTPMethod: "DELETE", RoutePattern: "/api/v1/csrs/:csr_id", PermissionCode: "crypto_console:csr:delete", ModuleID: "crypto", Description: "删除 CSR"},

	// CRL
	{HTTPMethod: "GET", RoutePattern: "/api/v1/crls", PermissionCode: "crypto_console:crl:view", ModuleID: "crypto", Description: "CRL 列表"},

	// 密钥
	{HTTPMethod: "GET", RoutePattern: "/api/v1/keys", PermissionCode: "crypto_console:key:view", ModuleID: "crypto", Description: "密钥列表"},

	// 任务
	{HTTPMethod: "GET", RoutePattern: "/api/v1/tasks/:task_id", PermissionCode: "crypto_console:task:view", ModuleID: "crypto", Description: "任务详情"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/tasks/:task_id/cancel", PermissionCode: "crypto_console:task:cancel", ModuleID: "crypto", Description: "取消任务"},

	// 密码操作（后端 API）
	{HTTPMethod: "POST", RoutePattern: "/api/v1/crypto/operations/:operation_id", PermissionCode: "crypto_console:operation:execute", ModuleID: "crypto", Description: "执行密码操作"},

	// =====================================================================
	// 升级模块（v1.9）
	// =====================================================================
	{HTTPMethod: "GET", RoutePattern: "/api/v1/upgrade/status", PermissionCode: "upgrade:package:view", ModuleID: "upgrade", Description: "升级状态/提醒"},
	{HTTPMethod: "GET", RoutePattern: "/api/v1/upgrade/packages", PermissionCode: "upgrade:package:view", ModuleID: "upgrade", Description: "升级包列表"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/upgrade/run", PermissionCode: "upgrade:package:run", ModuleID: "upgrade", Description: "执行升级"},
	{HTTPMethod: "POST", RoutePattern: "/api/v1/upgrade/rollback", PermissionCode: "upgrade:package:rollback", ModuleID: "upgrade", Description: "回退升级"},
}

// SeedSourceBuiltin 由种子写入的行标记。
const SeedSourceBuiltin = "builtin"

// SeedAction 种子对单条目的处理结果。
//
// 与 menu 包同名但各自独立：两个包的种子结构不同，
// 强行共用会引入跨模块依赖，得不偿失。
type SeedAction string

const (
	// SeedCreated 库中没有这一行。
	SeedCreated SeedAction = "created"
	// SeedUpdated 库中有但种子字段不同。
	SeedUpdated SeedAction = "updated"
	// SeedRemoved 库中有、代码里已删，将被清理。
	SeedRemoved SeedAction = "removed"
)

// SeedStats 路由清单种子的执行统计。
type SeedStats struct {
	Created   int
	Updated   int
	Unchanged int
	// Removed 清理的陈旧种子行数。
	Removed int
	// RemovedItems 被清理的条目摘要（最多 20 条，供日志）。
	RemovedItems []string
}

func seedKey(method, pattern, code string) string {
	return method + "|" + pattern + "|" + code
}

// routePermOwnedUpdates 计算路由清单"种子拥有字段"的差异。
//
// 种子拥有：module_id / description / seed_source
// 运维拥有：status（停用标记）—— 绝不在这里出现。
func routePermOwnedUpdates(exist models.RoutePermission,
	want models.RoutePermission, withSource bool) map[string]interface{} {
	updates := map[string]interface{}{}
	if exist.ModuleID != want.ModuleID {
		updates["module_id"] = want.ModuleID
	}
	if exist.Description != want.Description {
		updates["description"] = want.Description
	}
	// 老库的种子行没有来源标记，
	// 既然三元组命中种子，就补上标记，使后续清理生效。
	if withSource && exist.SeedSource == "" {
		updates["seed_source"] = SeedSourceBuiltin
	}
	return updates
}

// HasSeedSource 判断库中是否已有 seed_source 列（对应迁移 00018）。
//
// 为什么需要它：升级前的历史库没有这一列。若不判断就直接查询，
// 种子会以 "no such column: seed_source" 让服务起不来 ——
// 而这恰恰只发生在"还没跑迁移"的机器上，属于最不该崩的时刻。
//
// 缺列时的降级策略：
//   - 正常 upsert（module_id / description）；
//   - **不做 stale 清理** —— 无法区分"代码删掉的种子行"与"运维手工加的映射"，
//     宁可留着也不能误删。
func HasSeedSource(db *gorm.DB) bool {
	return db.Migrator().HasColumn(&models.RoutePermission{}, "seed_source")
}

// RoutePermSeedDiff 一条路由清单种子与库中现状的差异。
type RoutePermSeedDiff struct {
	// Action created / updated / removed（removed=库里有、代码里已没有）。
	Action SeedAction
	Method string
	// Pattern 路由模式。
	Pattern string
	// Code 权限码。
	Code string
	// Fields 将被写入的列名（已排序）。
	Fields []string
}

// DryRunSeedData 只读比对路由清单与库中现状，**不写任何数据**。
//
// 报告里 removed 的条目就是下次启动会被自动删除的行，
// 升级前先看一眼，避免误删掉运维依赖的映射。
func DryRunSeedData(db *gorm.DB) ([]RoutePermSeedDiff, error) {
	var out []RoutePermSeedDiff
	hasSource := HasSeedSource(db)
	desired := make(map[string]struct{}, len(seedRoutePermissions))

	for i := range seedRoutePermissions {
		rp := seedRoutePermissions[i]
		desired[seedKey(rp.HTTPMethod, rp.RoutePattern, rp.PermissionCode)] = struct{}{}

		var exist models.RoutePermission
		err := db.Where("http_method = ? AND route_pattern = ? AND permission_code = ?",
			rp.HTTPMethod, rp.RoutePattern, rp.PermissionCode).First(&exist).Error
		if err == gorm.ErrRecordNotFound {
			out = append(out, RoutePermSeedDiff{
				Action:  SeedCreated,
				Method:  rp.HTTPMethod,
				Pattern: rp.RoutePattern,
				Code:    rp.PermissionCode,
			})
			continue
		}
		if err != nil {
			return nil, err
		}
		updates := routePermOwnedUpdates(exist, rp, hasSource)
		if len(updates) == 0 {
			continue
		}
		out = append(out, RoutePermSeedDiff{
			Action:  SeedUpdated,
			Method:  rp.HTTPMethod,
			Pattern: rp.RoutePattern,
			Code:    rp.PermissionCode,
			Fields:  rpSortedKeys(updates),
		})
	}

	if hasSource {
		var stale []models.RoutePermission
		if err := db.Where("seed_source = ?", SeedSourceBuiltin).Find(&stale).Error; err != nil {
			return nil, err
		}
		for i := range stale {
			row := stale[i]
			if _, ok := desired[seedKey(row.HTTPMethod, row.RoutePattern, row.PermissionCode)]; ok {
				continue
			}
			out = append(out, RoutePermSeedDiff{
				Action:  SeedRemoved,
				Method:  row.HTTPMethod,
				Pattern: row.RoutePattern,
				Code:    row.PermissionCode,
			})
		}
	}
	return out, nil
}

func rpSortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// EnsureSeedData 将路由清单种子 upsert 到库中，并清理陈旧行。
//
// ★ 改造动机：原实现是"三元组存在就跳过"，改了种子对已有库无效，
// 且代码里删掉的路由会永远留在清单上误导排查。
//
// 字段归属：
//   - 种子拥有：module_id / description（随代码更新）
//   - 运维拥有：status（停用标记，重启不应被打开）
//
// 清理范围仅限 seed_source='builtin' 的行；
// 运维手工添加的行（seed_source 为空）不会被删。
func EnsureSeedData(db *gorm.DB) error {
	const maxRetries = 5
	now := time.Now()
	stats := SeedStats{}

	hasSource := HasSeedSource(db)
	if !hasSource {
		log.Warn().Msg("路由清单缺 seed_source 列（迁移 00018 未执行）：本次跳过陈旧行清理")
	}

	desired := make(map[string]struct{}, len(seedRoutePermissions))

	for i := range seedRoutePermissions {
		rp := seedRoutePermissions[i]
		desired[seedKey(rp.HTTPMethod, rp.RoutePattern, rp.PermissionCode)] = struct{}{}

		var lastErr error
		for attempt := 0; attempt < maxRetries; attempt++ {
			var exist models.RoutePermission
			err := db.Where("http_method = ? AND route_pattern = ? AND permission_code = ?",
				rp.HTTPMethod, rp.RoutePattern, rp.PermissionCode).First(&exist).Error

			if err == nil {
				updates := routePermOwnedUpdates(exist, rp, hasSource)
				if len(updates) == 0 {
					stats.Unchanged++
					lastErr = nil
					break
				}
				updates["updated_at"] = now
				if err := db.Model(&models.RoutePermission{}).
					Where("id = ?", exist.ID).Updates(updates).Error; err != nil {
					lastErr = err
					if isDatabaseLocked(err) {
						time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
						continue
					}
					return err
				}
				stats.Updated++
				lastErr = nil
				break
			}

			if err != gorm.ErrRecordNotFound {
				lastErr = err
				if isDatabaseLocked(err) {
					time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
					continue
				}
				return err
			}

			rp.CreatedAt = now
			rp.UpdatedAt = now
			rp.Status = 0
			rp.SeedSource = SeedSourceBuiltin
			if err := db.Create(&rp).Error; err != nil {
				lastErr = err
				if isDatabaseLocked(err) {
					time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
					continue
				}
				return err
			}
			stats.Created++
			lastErr = nil
			break
		}
		if lastErr != nil {
			return lastErr
		}
	}

	// ---- 清理陈旧种子行（缺列时跳过，见 HasSeedSource 注释）----
	if hasSource {
		var stale []models.RoutePermission
		if err := db.Where("seed_source = ?", SeedSourceBuiltin).Find(&stale).Error; err != nil {
			return err
		}
		for i := range stale {
			row := stale[i]
			if _, ok := desired[seedKey(row.HTTPMethod, row.RoutePattern, row.PermissionCode)]; ok {
				continue
			}
			if err := db.Delete(&models.RoutePermission{}, row.ID).Error; err != nil {
				return err
			}
			stats.Removed++
			if len(stats.RemovedItems) < 20 {
				stats.RemovedItems = append(stats.RemovedItems, fmt.Sprintf(
					"%s %s -> %s", row.HTTPMethod, row.RoutePattern, row.PermissionCode))
			}
		}
	}

	log.Info().
		Int("created", stats.Created).
		Int("updated", stats.Updated).
		Int("unchanged", stats.Unchanged).
		Int("removed", stats.Removed).
		Strs("removed_items", stats.RemovedItems).
		Msg("路由权限清单种子已就绪（upsert）")
	return nil
}

// isDatabaseLocked 判断错误是否为 SQLite 锁冲突。
func isDatabaseLocked(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked")
}

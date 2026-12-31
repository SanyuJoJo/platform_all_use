// backend-go/internal/modules/menu/seed.go
package menu

import (
	"sort"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"backend-go/internal/models"
)

// seedMenuEntry 菜单种子条目。
//
// ParentChain 用菜单名链定位父节点，例如：
//   - ""                    → 顶级（parent_id = 0）
//   - "系统管理"             → 系统管理的一级子菜单
//   - "系统管理/用户管理"     → 用户管理 下的按钮菜单
//
// 用链式定位而不是 ParentID 硬编码，是为了让 seed 数据与数据库的实际 ID
// 解耦。顺序要求：父节点必须先于其子节点出现在 seedMenuEntries 中。
type seedMenuEntry struct {
	ParentChain string
	Menu        models.Menu
}

// seedMenuEntries 全量菜单种子。
//
// 结构：
//
//	仪表盘              (C, main, /dashboard)
//	系统管理            (M, auth, /system)
//	├── 用户管理        (C, /system/users)
//	│   ├── 新增用户    (F, auth:user:create)
//	│   ├── 编辑用户    (F, auth:user:edit)
//	│   └── 删除用户    (F, auth:user:delete)
//	├── 角色管理        (C, /system/roles)
//	│   ├── 新增角色    (F, auth:role:create)
//	│   ├── 编辑角色    (F, auth:role:edit)
//	│   └── 删除角色    (F, auth:role:delete)
//	├── 权限管理        (C, /system/permissions)  ← 只读，无 F
//	└── 菜单管理        (C, /system/menus)
//	    ├── 新增菜单    (F, auth:menu:create)
//	    ├── 修改菜单    (F, auth:menu:update)
//	    └── 删除菜单    (F, auth:menu:delete)
//	模块管理            (C, module_manager, /modules)
//	├── 安装模块        (F, module_manager:module:create)
//	├── 编辑模块        (F, module_manager:module:edit)
//	└── 卸载模块        (F, module_manager:module:delete)
//	日志审计            (C, audit_log, /audit-logs)
//	└── 导出日志        (F, audit_log:log:export)
//	License 管理        (C, license, /licenses)
//	└── 管理 License    (F, license:license:create)
//	安全管理            (M, crypto_console, /security)
//	├── 证书运维        (M, /security/cert-ops)
//	│   ├── CA 管理     (C, /ca)
//	│   │   ├── 新增 CA (F, crypto_console:ca:create)
//	│   │   ├── 导入 CA (F, crypto_console:ca:import)
//	│   │   ├── 导出 CA (F, crypto_console:ca:export)
//	│   │   └── 删除 CA (F, crypto_console:ca:delete)
//	│   ├── 证书管理    (C, /certs)
//	│   │   ├── 签发证书 (F, crypto_console:cert:sign)
//	│   │   ├── 导入证书 (F, crypto_console:cert:import)
//	│   │   ├── 导出证书 (F, crypto_console:cert:export)
//	│   │   └── 删除证书 (F, crypto_console:cert:delete)
//	│   ├── CSR 管理    (C, /csr)
//	│   │   ├── 创建 P10 (F, crypto_console:csr:create)
//	│   │   └── 删除 P10 (F, crypto_console:csr:delete)
//	│   ├── CRL 管理    (C, /crl)
//	│   │   └── 创建 CRL (F, crypto_console:crl:create)
//	│   ├── 密钥管理    (C, /keys)
//	│   │   └── 管理密钥 (F, crypto_console:key:manage)
//	│   ├── 任务中心    (C, /tasks)
//	│   │   └── 取消任务 (F, crypto_console:task:cancel)
//	│   └── 审计日志    (C, /audits)
//	└── 业务管理        (M, /security/business)
//	    ├── HTTP 管理   (C, /list)
//	    │   ├── 新建代理 (F, ssl_proxy:proxy:create)
//	    │   ├── 编辑代理 (F, ssl_proxy:proxy:update)
//	    │   ├── 删除代理 (F, ssl_proxy:proxy:delete)
//	    │   ├── 启动代理 (F, ssl_proxy:proxy:start)
//	    │   ├── 停止代理 (F, ssl_proxy:proxy:stop)
//	    │   ├── 查看配置 (F, ssl_proxy:proxy:config)
//	    │   └── 查看日志 (F, ssl_proxy:proxy:logs)
//	    └── TCPS 管理   (C, /tcps/list)
//	        ├── 新建 TCPS  (F, ssl_proxy:tcps:create)
//	        ├── 编辑 TCPS  (F, ssl_proxy:tcps:update)
//	        ├── 删除 TCPS  (F, ssl_proxy:tcps:delete)
//	        ├── 启动 TCPS  (F, ssl_proxy:tcps:start)
//	        ├── 停止 TCPS  (F, ssl_proxy:tcps:stop)
//	        ├── 查看 TCPS 配置 (F, ssl_proxy:tcps:config)
//	        └── 查看 TCPS 日志 (F, ssl_proxy:tcps:logs)
//	音视频管理          (M, media, /media)        ★ 本次新增
//	├── 媒体库          (C, /media, media/index)
//	└── 直播管理        (C, /live,  live/index)
//
// 约定：
//   - M 目录：path 用累积路径（含父级），如 /security/cert-ops；
//   - C 菜单：path 用子应用内部路由路径，**不带 {microApp} 前缀**；
//     主应用按 `/{microApp}/{path}` 拼接为浏览器 URL；
//     子应用 createWebHistory('/{microApp}') 会剥离前缀得到 {path}；
//     举例：
//     license     : path=/licenses  → 浏览器 /license/licenses
//     media:list  : path=/media     → 浏览器 /media/media
//     media:live  : path=/live      → 浏览器 /media/live
//   - C 菜单 component：相对子应用 src/views/ 的路径，**不带 views/ 前缀**，
//     子应用 resolveView 会自行拼 `../views/${component}.vue`；
//     举例：
//     license     : license/client/index → ../views/license/client/index.vue
//     media:list  : media/index     → ../views/media/index.vue
//     media:live  : live/index      → ../views/live/index.vue
//   - F 按钮：path 留空（不参与路由），perms 为按钮权限码；
//   - 每个节点用「自身所属模块的 microApp」，不是父节点的。
var seedMenuEntries = []seedMenuEntry{
	// ========================================================================
	// 顶级
	// ========================================================================
	{ParentChain: "", Menu: models.Menu{
		MenuName: "仪表盘", Name: "Dashboard", MicroApp: "main",
		OrderNum: 1, Path: "/dashboard", Component: "dashboard/index",
		MenuType: "C", Icon: "Odometer", ModuleID: "platform",
	}},
	{ParentChain: "", Menu: models.Menu{
		MenuName: "系统管理", Name: "System", MicroApp: "auth",
		OrderNum: 2, Path: "/system", MenuType: "M",
		Icon: "Setting", ModuleID: "auth",
	}},
	{ParentChain: "", Menu: models.Menu{
		MenuName: "模块管理", Name: "ModuleManager", MicroApp: "module_manager",
		OrderNum: 3, Path: "/modules", Component: "modules/index",
		MenuType: "C", Icon: "Grid", ModuleID: "module_manager",
		Perms: "module_manager:module:view",
	}},
	{ParentChain: "", Menu: models.Menu{
		// 日志管理是目录：四类日志各自一个菜单，避免一个页面塞四个数据源。
		MenuName: "日志管理", Name: "LogCenter", MicroApp: "main",
		OrderNum: 4, Path: "/logs", Component: "",
		MenuType: "M", Icon: "Document", ModuleID: "audit_log",
	}},
	{ParentChain: "日志管理", Menu: models.Menu{
		MenuName: "应用日志", Name: "LogApp", MicroApp: "main",
		OrderNum: 1, Path: "/logs/app", Component: "logs/app/index",
		MenuType: "C", Icon: "LogoGithub", ModuleID: "audit_log",
		Perms: "audit_log:log:view",
	}},
	{ParentChain: "日志管理", Menu: models.Menu{
		MenuName: "审计日志", Name: "LogAudit", MicroApp: "main",
		OrderNum: 2, Path: "/logs/audit", Component: "logs/audit/index",
		MenuType: "C", Icon: "FileWord", ModuleID: "audit_log",
		Perms: "audit_log:log:view",
	}},
	{ParentChain: "日志管理", Menu: models.Menu{
		MenuName: "SSL 代理日志", Name: "LogSSL", MicroApp: "main",
		OrderNum: 3, Path: "/logs/ssl", Component: "logs/ssl/index",
		MenuType: "C", Icon: "Internet", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:proxy:logs",
	}},
	{ParentChain: "日志管理", Menu: models.Menu{
		MenuName: "TCPS 代理日志", Name: "LogTCPS", MicroApp: "main",
		OrderNum: 4, Path: "/logs/tcps", Component: "logs/tcps/index",
		MenuType: "C", Icon: "Swap", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:tcps:logs",
	}},
	{ParentChain: "", Menu: models.Menu{
		// License 拆成"客户端 / 服务端"两个菜单：
		//   客户端 = 本机授权状态、导入、下载申请文件；
		//   服务端 = 签发/续期/吊销。
		MenuName: "License 管理", Name: "License", MicroApp: "main",
		OrderNum: 5, Path: "/license", Component: "",
		MenuType: "M", Icon: "Key", ModuleID: "license",
	}},
	{ParentChain: "License 管理", Menu: models.Menu{
		MenuName: "License 客户端", Name: "LicenseClient", MicroApp: "main",
		OrderNum: 1, Path: "/license/client", Component: "license/client/index",
		MenuType: "C", Icon: "Desktop", ModuleID: "license",
		Perms: "license:license:view",
	}},
	{ParentChain: "License 管理", Menu: models.Menu{
		MenuName: "License 服务端", Name: "LicenseServer", MicroApp: "main",
		OrderNum: 2, Path: "/license/server", Component: "license/server/index",
		MenuType: "C", Icon: "Cloud", ModuleID: "license",
		Perms: "license:center:manage",
	}},
	{ParentChain: "", Menu: models.Menu{
		MenuName: "安全管理", Name: "Security", MicroApp: "crypto_console",
		OrderNum: 6, Path: "/security", MenuType: "M",
		Icon: "Shield", ModuleID: "crypto",
	}},

	// ========================================================================
	// 系统管理 子菜单
	// ========================================================================
	{ParentChain: "系统管理", Menu: models.Menu{
		MenuName: "用户管理", Name: "SystemUsers", MicroApp: "auth",
		OrderNum: 1, Path: "/system/users", Component: "system/user/index",
		MenuType: "C", Icon: "User", ModuleID: "auth",
		Perms: "auth:user:view",
	}},
	{ParentChain: "系统管理", Menu: models.Menu{
		MenuName: "角色管理", Name: "SystemRoles", MicroApp: "auth",
		OrderNum: 2, Path: "/system/roles", Component: "system/role/index",
		MenuType: "C", Icon: "UserFilled", ModuleID: "auth",
		Perms: "auth:role:view",
	}},
	{ParentChain: "系统管理", Menu: models.Menu{
		MenuName: "权限管理", Name: "SystemPermissions", MicroApp: "main",
		OrderNum: 3, Path: "/system/permissions", Component: "system/permission/index",
		MenuType: "C", Icon: "Key", ModuleID: "auth",
		Perms: "auth:permission:view",
	}},
	{ParentChain: "系统管理", Menu: models.Menu{
		MenuName: "菜单管理", Name: "SystemMenus", MicroApp: "auth",
		OrderNum: 4, Path: "/system/menus", Component: "system/menu/index",
		MenuType: "C", Icon: "Menu", ModuleID: "auth",
		Perms: "auth:menu:view",
	}},

	{ParentChain: "\u7cfb\u7edf\u7ba1\u7406", Menu: models.Menu{
		MenuName: "\u8def\u7531\u6743\u9650", Name: "SystemRoutePerm", MicroApp: "auth",
		OrderNum: 6, Path: "/system/route-perms", Component: "system/route-perm/index",
		MenuType: "C", Icon: "Lock", ModuleID: "auth",
		Perms: "auth:route_perm:view",
	}},
	{ParentChain: "\u7cfb\u7edf\u7ba1\u7406/\u8def\u7531\u6743\u9650", Menu: models.Menu{
		MenuName: "\u65b0\u589e\u8def\u7531\u6743\u9650", Name: "RoutePermCreate", MicroApp: "auth",
		OrderNum: 1, MenuType: "F", ModuleID: "auth",
		Perms: "auth:route_perm:create",
	}},
	{ParentChain: "\u7cfb\u7edf\u7ba1\u7406/\u8def\u7531\u6743\u9650", Menu: models.Menu{
		MenuName: "\u4fee\u6539\u8def\u7531\u6743\u9650", Name: "RoutePermUpdate", MicroApp: "auth",
		OrderNum: 2, MenuType: "F", ModuleID: "auth",
		Perms: "auth:route_perm:update",
	}},
	{ParentChain: "\u7cfb\u7edf\u7ba1\u7406/\u8def\u7531\u6743\u9650", Menu: models.Menu{
		MenuName: "\u5220\u9664\u8def\u7531\u6743\u9650", Name: "RoutePermDelete", MicroApp: "auth",
		OrderNum: 3, MenuType: "F", ModuleID: "auth",
		Perms: "auth:route_perm:delete",
	}},

	// \u7cfb\u7edf\u5347\u7ea7\uff08v1.9\uff09
	{ParentChain: "系统管理", Menu: models.Menu{
		MenuName: "系统升级", Name: "SystemUpgrade", MicroApp: "auth",
		OrderNum: 5, Path: "/system/upgrade", Component: "system/upgrade/index",
		MenuType: "C", Icon: "SystemUpgrade", ModuleID: "upgrade",
		Perms: "upgrade:package:view",
	}},
	{ParentChain: "系统管理/系统升级", Menu: models.Menu{
		MenuName: "执行升级", Name: "UpgradeRun", MicroApp: "auth",
		OrderNum: 1, MenuType: "F", ModuleID: "upgrade",
		Perms: "upgrade:package:run",
	}},
	{ParentChain: "系统管理/系统升级", Menu: models.Menu{
		MenuName: "回退升级", Name: "UpgradeRollback", MicroApp: "auth",
		OrderNum: 2, MenuType: "F", ModuleID: "upgrade",
		Perms: "upgrade:package:rollback",
	}},

	// ========================================================================
	// 用户管理 按钮
	// ========================================================================
	{ParentChain: "系统管理/用户管理", Menu: models.Menu{
		MenuName: "新增用户", Name: "UserCreate", MicroApp: "auth",
		OrderNum: 1, MenuType: "F", ModuleID: "auth",
		Perms: "auth:user:create",
	}},
	{ParentChain: "系统管理/用户管理", Menu: models.Menu{
		MenuName: "编辑用户", Name: "UserEdit", MicroApp: "auth",
		OrderNum: 2, MenuType: "F", ModuleID: "auth",
		Perms: "auth:user:edit",
	}},
	{ParentChain: "系统管理/用户管理", Menu: models.Menu{
		MenuName: "删除用户", Name: "UserDelete", MicroApp: "auth",
		OrderNum: 3, MenuType: "F", ModuleID: "auth",
		Perms: "auth:user:delete",
	}},

	// ========================================================================
	// 角色管理 按钮
	// ========================================================================
	{ParentChain: "系统管理/角色管理", Menu: models.Menu{
		MenuName: "新增角色", Name: "RoleCreate", MicroApp: "auth",
		OrderNum: 1, MenuType: "F", ModuleID: "auth",
		Perms: "auth:role:create",
	}},
	{ParentChain: "系统管理/角色管理", Menu: models.Menu{
		MenuName: "编辑角色", Name: "RoleEdit", MicroApp: "auth",
		OrderNum: 2, MenuType: "F", ModuleID: "auth",
		Perms: "auth:role:edit",
	}},
	{ParentChain: "系统管理/角色管理", Menu: models.Menu{
		MenuName: "删除角色", Name: "RoleDelete", MicroApp: "auth",
		OrderNum: 3, MenuType: "F", ModuleID: "auth",
		Perms: "auth:role:delete",
	}},

	// ========================================================================
	// 菜单管理 按钮
	// ========================================================================
	{ParentChain: "系统管理/菜单管理", Menu: models.Menu{
		MenuName: "新增菜单", Name: "MenuCreate", MicroApp: "auth",
		OrderNum: 1, MenuType: "F", ModuleID: "auth",
		Perms: "auth:menu:create",
	}},
	{ParentChain: "系统管理/菜单管理", Menu: models.Menu{
		MenuName: "修改菜单", Name: "MenuUpdate", MicroApp: "auth",
		OrderNum: 2, MenuType: "F", ModuleID: "auth",
		Perms: "auth:menu:update",
	}},
	{ParentChain: "系统管理/菜单管理", Menu: models.Menu{
		MenuName: "删除菜单", Name: "MenuDelete", MicroApp: "auth",
		OrderNum: 3, MenuType: "F", ModuleID: "auth",
		Perms: "auth:menu:delete",
	}},

	// ========================================================================
	// 模块管理 按钮
	// ========================================================================
	{ParentChain: "模块管理", Menu: models.Menu{
		MenuName: "安装模块", Name: "ModuleInstall", MicroApp: "module_manager",
		OrderNum: 1, MenuType: "F", ModuleID: "module_manager",
		Perms: "module_manager:module:create",
	}},
	{ParentChain: "模块管理", Menu: models.Menu{
		MenuName: "编辑模块", Name: "ModuleEdit", MicroApp: "module_manager",
		OrderNum: 2, MenuType: "F", ModuleID: "module_manager",
		Perms: "module_manager:module:edit",
	}},
	{ParentChain: "模块管理", Menu: models.Menu{
		MenuName: "卸载模块", Name: "ModuleUninstall", MicroApp: "module_manager",
		OrderNum: 3, MenuType: "F", ModuleID: "module_manager",
		Perms: "module_manager:module:delete",
	}},

	// ========================================================================
	// 日志审计 按钮
	// ========================================================================
	{ParentChain: "日志管理", Menu: models.Menu{
		MenuName: "导出日志", Name: "AuditLogExport", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "audit_log",
		Perms: "audit_log:log:export",
	}},

	// ========================================================================
	// License 管理 按钮
	// ========================================================================
	{ParentChain: "License 管理", Menu: models.Menu{
		MenuName: "管理 License", Name: "LicenseManage", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "license",
		Perms: "license:license:create",
	}},
	{ParentChain: "License 管理", Menu: models.Menu{
		// 签发中心入口权限：与"导入 License"分开，签发能生成新授权，风险更高。
		MenuName: "签发 License", Name: "LicenseIssue", MicroApp: "main",
		OrderNum: 2, MenuType: "F", ModuleID: "license",
		Perms: "license:center:manage",
	}},

	// ========================================================================
	// 安全管理 子目录
	// ========================================================================
	{ParentChain: "安全管理", Menu: models.Menu{
		MenuName: "证书运维", Name: "CertOps", MicroApp: "crypto_console",
		OrderNum: 10, Path: "/security/cert-ops", MenuType: "M",
		Icon: "Certificate", ModuleID: "crypto",
	}},
	{ParentChain: "安全管理", Menu: models.Menu{
		MenuName: "业务管理", Name: "Business", MicroApp: "crypto_console",
		OrderNum: 20, Path: "/security/business", MenuType: "M",
		Icon: "Apps", ModuleID: "crypto",
	}},

	// ========================================================================
	// 证书运维 子菜单
	// ========================================================================
	{ParentChain: "安全管理/证书运维", Menu: models.Menu{
		MenuName: "CA 管理", Name: "CryptoCA", MicroApp: "crypto_console",
		OrderNum: 10, Path: "/ca", Component: "ca/index",
		MenuType: "C", Icon: "Certificate", ModuleID: "crypto",
		Perms: "crypto_console:ca:view",
	}},
	{ParentChain: "安全管理/证书运维", Menu: models.Menu{
		MenuName: "证书管理", Name: "CryptoCert", MicroApp: "crypto_console",
		OrderNum: 20, Path: "/certs", Component: "certs/index",
		MenuType: "C", Icon: "Document", ModuleID: "crypto",
		Perms: "crypto_console:cert:view",
	}},
	{ParentChain: "安全管理/证书运维", Menu: models.Menu{
		MenuName: "CSR 管理", Name: "CryptoCSR", MicroApp: "crypto_console",
		OrderNum: 30, Path: "/csr", Component: "csr/index",
		MenuType: "C", Icon: "DocumentText", ModuleID: "crypto",
		Perms: "crypto_console:csr:view",
	}},
	{ParentChain: "安全管理/证书运维", Menu: models.Menu{
		MenuName: "CRL 管理", Name: "CryptoCRL", MicroApp: "crypto_console",
		OrderNum: 40, Path: "/crl", Component: "crl/index",
		MenuType: "C", Icon: "List", ModuleID: "crypto",
		Perms: "crypto_console:crl:view",
	}},
	{ParentChain: "安全管理/证书运维", Menu: models.Menu{
		MenuName: "密钥管理", Name: "CryptoKey", MicroApp: "crypto_console",
		OrderNum: 50, Path: "/keys", Component: "keys/index",
		MenuType: "C", Icon: "Key", ModuleID: "crypto",
		Perms: "crypto_console:key:view",
	}},
	{ParentChain: "安全管理/证书运维", Menu: models.Menu{
		MenuName: "任务中心", Name: "CryptoTask", MicroApp: "crypto_console",
		OrderNum: 60, Path: "/tasks", Component: "tasks/index",
		MenuType: "C", Icon: "Time", ModuleID: "crypto",
		Perms: "crypto_console:task:view",
	}},
	{ParentChain: "安全管理/证书运维", Menu: models.Menu{
		MenuName: "审计日志", Name: "CryptoAudit", MicroApp: "crypto_console",
		OrderNum: 70, Path: "/audits", Component: "audits/index",
		MenuType: "C", Icon: "Search", ModuleID: "crypto",
		Perms: "crypto_console:audit:view",
	}},

	// ========================================================================
	// CA 管理 按钮
	// ========================================================================
	{ParentChain: "安全管理/证书运维/CA 管理", Menu: models.Menu{
		MenuName: "新增 CA", Name: "CryptoCACreate", MicroApp: "crypto_console",
		OrderNum: 1, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:ca:create",
	}},
	{ParentChain: "安全管理/证书运维/CA 管理", Menu: models.Menu{
		MenuName: "导入 CA", Name: "CryptoCAImport", MicroApp: "crypto_console",
		OrderNum: 2, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:ca:import",
	}},
	{ParentChain: "安全管理/证书运维/CA 管理", Menu: models.Menu{
		MenuName: "导出 CA", Name: "CryptoCAExport", MicroApp: "crypto_console",
		OrderNum: 3, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:ca:export",
	}},
	{ParentChain: "安全管理/证书运维/CA 管理", Menu: models.Menu{
		MenuName: "删除 CA", Name: "CryptoCADelete", MicroApp: "crypto_console",
		OrderNum: 4, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:ca:delete",
	}},

	// ========================================================================
	// 证书管理 按钮
	// ========================================================================
	{ParentChain: "安全管理/证书运维/证书管理", Menu: models.Menu{
		MenuName: "签发证书", Name: "CryptoCertSign", MicroApp: "crypto_console",
		OrderNum: 1, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:cert:sign",
	}},
	{ParentChain: "安全管理/证书运维/证书管理", Menu: models.Menu{
		MenuName: "导入证书", Name: "CryptoCertImport", MicroApp: "crypto_console",
		OrderNum: 2, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:cert:import",
	}},
	{ParentChain: "安全管理/证书运维/证书管理", Menu: models.Menu{
		MenuName: "导出证书", Name: "CryptoCertExport", MicroApp: "crypto_console",
		OrderNum: 3, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:cert:export",
	}},
	{ParentChain: "安全管理/证书运维/证书管理", Menu: models.Menu{
		MenuName: "删除证书", Name: "CryptoCertDelete", MicroApp: "crypto_console",
		OrderNum: 4, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:cert:delete",
	}},

	// ========================================================================
	// CSR 管理 按钮
	// ========================================================================
	{ParentChain: "安全管理/证书运维/CSR 管理", Menu: models.Menu{
		MenuName: "创建 P10", Name: "CryptoCSRCreate", MicroApp: "crypto_console",
		OrderNum: 1, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:csr:create",
	}},
	{ParentChain: "安全管理/证书运维/CSR 管理", Menu: models.Menu{
		MenuName: "删除 P10", Name: "CryptoCSRDelete", MicroApp: "crypto_console",
		OrderNum: 2, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:csr:delete",
	}},

	// ========================================================================
	// CRL 管理 按钮
	// ========================================================================
	{ParentChain: "安全管理/证书运维/CRL 管理", Menu: models.Menu{
		MenuName: "创建 CRL", Name: "CryptoCRLCreate", MicroApp: "crypto_console",
		OrderNum: 1, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:crl:create",
	}},

	// ========================================================================
	// 密钥管理 按钮
	// ========================================================================
	{ParentChain: "安全管理/证书运维/密钥管理", Menu: models.Menu{
		MenuName: "管理密钥", Name: "CryptoKeyManage", MicroApp: "crypto_console",
		OrderNum: 1, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:key:manage",
	}},

	// ========================================================================
	// 任务中心 按钮
	// ========================================================================
	{ParentChain: "安全管理/证书运维/任务中心", Menu: models.Menu{
		MenuName: "取消任务", Name: "CryptoTaskCancel", MicroApp: "crypto_console",
		OrderNum: 1, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:task:cancel",
	}},

	// ========================================================================
	// 证书运维 通用按钮
	//
	// CA / CRL / 密钥页面通过 /crypto/operations/:id 执行写操作，
	// 这里提供一个可勾选的执行权限，避免非管理员勾选页面后仍 403。
	// ========================================================================
	{ParentChain: "安全管理/证书运维", Menu: models.Menu{
		MenuName: "执行密码操作", Name: "CryptoOperationExecute", MicroApp: "crypto_console",
		OrderNum: 80, MenuType: "F", ModuleID: "crypto",
		Perms: "crypto_console:operation:execute",
	}},

	// ========================================================================
	// 业务管理 子菜单（跨模块挂载）
	// ========================================================================
	{ParentChain: "安全管理/业务管理", Menu: models.Menu{
		MenuName: "HTTP 管理", Name: "SslProxyList", MicroApp: "ssl_proxy",
		OrderNum: 21, Path: "/list", Component: "list/index",
		MenuType: "C", Icon: "Connection", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:proxy:view",
	}},
	// TCPS 管理（4 层 TCP/TLS 代理）
	//
	// Path 使用 /tcps/list，前端 ssl_proxy 子应用路由也是 /tcps/list，
	// 主应用把 microApp 前缀 /ssl_proxy 拼接后得到 /ssl_proxy/tcps/list，
	// qiankun 激活 ssl_proxy 后子应用 createWebHistory('/ssl_proxy') 剥离前缀，
	// 最终匹配到子应用内部路由 /tcps/list。
	{ParentChain: "安全管理/业务管理", Menu: models.Menu{
		MenuName: "TCPS 管理", Name: "TcpsProxyList", MicroApp: "ssl_proxy",
		OrderNum: 22, Path: "/tcps/list", Component: "tcps/list/index",
		MenuType: "C", Icon: "Connection", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:tcps:view",
	}},

	// ========================================================================
	// HTTP 管理 按钮
	// ========================================================================
	{ParentChain: "安全管理/业务管理/HTTP 管理", Menu: models.Menu{
		MenuName: "新建代理", Name: "SslProxyCreate", MicroApp: "ssl_proxy",
		OrderNum: 1, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:proxy:create",
	}},
	{ParentChain: "安全管理/业务管理/HTTP 管理", Menu: models.Menu{
		MenuName: "编辑代理", Name: "SslProxyUpdate", MicroApp: "ssl_proxy",
		OrderNum: 2, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:proxy:update",
	}},
	{ParentChain: "安全管理/业务管理/HTTP 管理", Menu: models.Menu{
		MenuName: "删除代理", Name: "SslProxyDelete", MicroApp: "ssl_proxy",
		OrderNum: 3, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:proxy:delete",
	}},
	{ParentChain: "安全管理/业务管理/HTTP 管理", Menu: models.Menu{
		MenuName: "启动代理", Name: "SslProxyStart", MicroApp: "ssl_proxy",
		OrderNum: 4, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:proxy:start",
	}},
	{ParentChain: "安全管理/业务管理/HTTP 管理", Menu: models.Menu{
		MenuName: "停止代理", Name: "SslProxyStop", MicroApp: "ssl_proxy",
		OrderNum: 5, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:proxy:stop",
	}},
	{ParentChain: "安全管理/业务管理/HTTP 管理", Menu: models.Menu{
		MenuName: "查看配置", Name: "SslProxyConfig", MicroApp: "ssl_proxy",
		OrderNum: 6, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:proxy:config",
	}},
	{ParentChain: "安全管理/业务管理/HTTP 管理", Menu: models.Menu{
		MenuName: "查看日志", Name: "SslProxyLogs", MicroApp: "ssl_proxy",
		OrderNum: 7, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:proxy:logs",
	}},

	// ========================================================================
	// TCPS 管理 按钮
	// ========================================================================
	{ParentChain: "安全管理/业务管理/TCPS 管理", Menu: models.Menu{
		MenuName: "新建 TCPS", Name: "TcpsProxyCreate", MicroApp: "ssl_proxy",
		OrderNum: 1, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:tcps:create",
	}},
	{ParentChain: "安全管理/业务管理/TCPS 管理", Menu: models.Menu{
		MenuName: "编辑 TCPS", Name: "TcpsProxyUpdate", MicroApp: "ssl_proxy",
		OrderNum: 2, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:tcps:update",
	}},
	{ParentChain: "安全管理/业务管理/TCPS 管理", Menu: models.Menu{
		MenuName: "删除 TCPS", Name: "TcpsProxyDelete", MicroApp: "ssl_proxy",
		OrderNum: 3, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:tcps:delete",
	}},
	{ParentChain: "安全管理/业务管理/TCPS 管理", Menu: models.Menu{
		MenuName: "启动 TCPS", Name: "TcpsProxyStart", MicroApp: "ssl_proxy",
		OrderNum: 4, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:tcps:start",
	}},
	{ParentChain: "安全管理/业务管理/TCPS 管理", Menu: models.Menu{
		MenuName: "停止 TCPS", Name: "TcpsProxyStop", MicroApp: "ssl_proxy",
		OrderNum: 5, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:tcps:stop",
	}},
	{ParentChain: "安全管理/业务管理/TCPS 管理", Menu: models.Menu{
		MenuName: "查看 TCPS 配置", Name: "TcpsProxyConfig", MicroApp: "ssl_proxy",
		OrderNum: 6, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:tcps:config",
	}},
	{ParentChain: "安全管理/业务管理/TCPS 管理", Menu: models.Menu{
		MenuName: "查看 TCPS 日志", Name: "TcpsProxyLogs", MicroApp: "ssl_proxy",
		OrderNum: 7, MenuType: "F", ModuleID: "ssl_proxy",
		Perms: "ssl_proxy:tcps:logs",
	}},

	// ========================================================================
	// 音视频管理（★ 本次新增，已按 license 约定修正）
	//
	// 关键字段约定（与 license 对齐）：
	//   1. component **不带 views/ 前缀**：
	//      - 子应用 resolveView 会拼 `../views/${component}.vue`
	//      - 错误值 views/media/index.vue → 子应用拼成 ../views/views/media/index.vue → 404
	//      - 正确值 media/index          → 子应用拼成 ../views/media/index.vue → ✓
	//
	//   2. path **不带 {microApp} 前缀**，仅表示子应用内部路由：
	//      - MediaList  : path=/media  → 主应用侧 URL /media/media → 子应用 view /media → 匹配 MediaList
	//      - MediaLive  : path=/live   → 主应用侧 URL /media/live  → 子应用 view /live  → 匹配 MediaLive
	//      - 错误值 /media/live → 主应用侧 URL /media/media/live → 子应用 view /media/live → 匹配不到
	//
	//   3. microApp 统一为 "media"，主应用据此加载 /sub-apps/media/
	//      （子应用入口由 module_manager_module.entry_frontend 提供）
	//
	//   4. perms 权限码已由 media.EnsureSeedData 注册到 auth_permission；
	//      若 admin 角色未同步，可用 auth.EnsureAdminRoleMenus 或手工授权补齐。
	//
	//   5. 父目录 path 保留 /media 作为分组锚点：
	//      - directory 不参与 vue-router addRoute；
	//      - 主应用侧边栏渲染时仅作为分组标题；
	//      - 若历史数据里父目录 name/path 与这里不一致（如 name=Stream），
	//        EnsureMenuSeedData 会按 (parent_id, menu_name) 判重跳过，
	//        修复历史数据请直接 UPDATE（见联调步骤）。
	// ========================================================================
	{ParentChain: "", Menu: models.Menu{
		MenuName: "音视频管理", Name: "Media", MicroApp: "media",
		OrderNum: 7, Path: "/media", MenuType: "M",
		Icon: "Video", ModuleID: "media",
	}},
	{ParentChain: "音视频管理", Menu: models.Menu{
		MenuName: "媒体库", Name: "MediaList", MicroApp: "media",
		OrderNum: 1, Path: "/", Component: "media/index",
		MenuType: "C", Icon: "FolderOpen", ModuleID: "media",
		Perms: "media:media:view",
	}},
	{ParentChain: "音视频管理", Menu: models.Menu{
		MenuName: "直播管理", Name: "MediaLive", MicroApp: "media",
		OrderNum: 2, Path: "/live", Component: "live/index",
		MenuType: "C", Icon: "Pulse", ModuleID: "media",
		Perms: "media:live:play",
	}},

	// ========================================================================
	// 音视频管理 按钮
	//
	// 与 media/live 后端 RequirePermission 一一对应，
	// 否则角色勾选页面后仍无法上传/删除/推流。
	// ========================================================================
	{ParentChain: "音视频管理/媒体库", Menu: models.Menu{
		MenuName: "上传媒体", Name: "MediaUpload", MicroApp: "media",
		OrderNum: 1, MenuType: "F", ModuleID: "media",
		Perms: "media:media:upload",
	}},
	{ParentChain: "音视频管理/媒体库", Menu: models.Menu{
		MenuName: "删除媒体", Name: "MediaDelete", MicroApp: "media",
		OrderNum: 2, MenuType: "F", ModuleID: "media",
		Perms: "media:media:delete",
	}},
	{ParentChain: "音视频管理/直播管理", Menu: models.Menu{
		MenuName: "创建推流", Name: "LivePush", MicroApp: "media",
		OrderNum: 1, MenuType: "F", ModuleID: "media",
		Perms: "media:live:push",
	}},
	{ParentChain: "音视频管理/直播管理", Menu: models.Menu{
		MenuName: "停止推流", Name: "LiveStop", MicroApp: "media",
		OrderNum: 2, MenuType: "F", ModuleID: "media",
		Perms: "media:live:stop",
	}},

	// ========================================================================
	// 渗透测试平台（pentest）
	//
	// 页面在主应用（microApp=main），component 相对 views/。
	// 权限码已由 auth.EnsureAuthSeedData 注册到 auth_permission。
	// ========================================================================
	{ParentChain: "", Menu: models.Menu{
		MenuName: "渗透测试", Name: "Pentest", MicroApp: "main",
		OrderNum: 8, Path: "/pentest", MenuType: "M",
		Icon: "Bug", ModuleID: "pentest",
	}},
	{ParentChain: "渗透测试", Menu: models.Menu{
		MenuName: "总览", Name: "PentestOverview", MicroApp: "main",
		OrderNum: 0, Path: "/pentest/overview", Component: "pentest/overview/index",
		MenuType: "C", Icon: "Dashboard", ModuleID: "pentest",
		Perms: "pentest:project:view",
	}},
	{ParentChain: "渗透测试", Menu: models.Menu{
		MenuName: "待办 Inbox", Name: "PentestInbox", MicroApp: "main",
		OrderNum: 1, Path: "/pentest/inbox", Component: "pentest/inbox/index",
		MenuType: "C", Icon: "CheckCircle", ModuleID: "pentest",
		Perms: "pentest:project:view",
	}},
	{ParentChain: "渗透测试", Menu: models.Menu{
		MenuName: "项目管理", Name: "PentestProjects", MicroApp: "main",
		OrderNum: 2, Path: "/pentest/projects", Component: "pentest/projects/index",
		MenuType: "C", Icon: "Folder", ModuleID: "pentest",
		Perms: "pentest:project:view",
	}},
	{ParentChain: "渗透测试", Menu: models.Menu{
		MenuName: "扫描任务", Name: "PentestRuns", MicroApp: "main",
		OrderNum: 2, Path: "/pentest/runs", Component: "pentest/runs/index",
		MenuType: "C", Icon: "PlayCircle", ModuleID: "pentest",
		Perms: "pentest:scan:view",
	}},
	{ParentChain: "渗透测试", Menu: models.Menu{
		MenuName: "发现与证据", Name: "PentestFindings", MicroApp: "main",
		OrderNum: 4, Path: "/pentest/findings", Component: "pentest/findings/index",
		MenuType: "C", Icon: "Search", ModuleID: "pentest",
		Perms: "pentest:finding:view",
	}},
	{ParentChain: "渗透测试", Menu: models.Menu{
		MenuName: "测试能力", Name: "PentestGroupTesting", MicroApp: "main",
		OrderNum: 5, Path: "/pentest/group-testing", MenuType: "M",
		Icon: "Grid", ModuleID: "pentest",
	}},
	{ParentChain: "渗透测试", Menu: models.Menu{
		MenuName: "网络与流量", Name: "PentestGroupNetwork", MicroApp: "main",
		OrderNum: 6, Path: "/pentest/group-network", MenuType: "M",
		Icon: "Connection", ModuleID: "pentest",
	}},
	{ParentChain: "渗透测试", Menu: models.Menu{
		MenuName: "交付与自动化", Name: "PentestGroupDelivery", MicroApp: "main",
		OrderNum: 7, Path: "/pentest/group-delivery", MenuType: "M",
		Icon: "CloudDownload", ModuleID: "pentest",
	}},
	{ParentChain: "渗透测试/交付与自动化", Menu: models.Menu{
		MenuName: "报告", Name: "PentestReports", MicroApp: "main",
		OrderNum: 1, Path: "/pentest/reports", Component: "pentest/reports/index",
		MenuType: "C", Icon: "FileText", ModuleID: "pentest",
		Perms: "pentest:report:view",
	}},
	{ParentChain: "渗透测试/测试能力", Menu: models.Menu{
		MenuName: "扩展测试", Name: "PentestFuzz", MicroApp: "main",
		OrderNum: 1, Path: "/pentest/fuzz", Component: "pentest/fuzz/index",
		MenuType: "C", Icon: "Filter", ModuleID: "pentest",
		Perms: "pentest:fuzz:view",
	}},
	{ParentChain: "渗透测试/测试能力", Menu: models.Menu{
		MenuName: "认证与越权", Name: "PentestAccess", MicroApp: "main",
		OrderNum: 2, Path: "/pentest/access", Component: "pentest/access/index",
		MenuType: "C", Icon: "LockOn", ModuleID: "pentest",
		Perms: "pentest:access:view",
	}},
	{ParentChain: "渗透测试/测试能力", Menu: models.Menu{
		MenuName: "基线检查", Name: "PentestBaseline", MicroApp: "main",
		OrderNum: 3, Path: "/pentest/baseline", Component: "pentest/baseline/index",
		MenuType: "C", Icon: "CheckCircle", ModuleID: "pentest",
		Perms: "pentest:baseline:view",
	}},
	{ParentChain: "渗透测试/测试能力", Menu: models.Menu{
		MenuName: "风险与复测", Name: "PentestRisk", MicroApp: "main",
		OrderNum: 4, Path: "/pentest/risk", Component: "pentest/risk/index",
		MenuType: "C", Icon: "ChartBubble", ModuleID: "pentest",
		Perms: "pentest:risk:view",
	}},
	{ParentChain: "渗透测试/测试能力", Menu: models.Menu{
		MenuName: "阶段4 能力工作台", Name: "PentestStage4", MicroApp: "main",
		OrderNum: 5, Path: "/pentest/stage4", Component: "pentest/stage4/index",
		MenuType: "C", Icon: "Layers", ModuleID: "pentest",
		Perms: "pentest:scan:view",
	}},
	{ParentChain: "渗透测试/网络与流量", Menu: models.Menu{
		MenuName: "网络通道", Name: "PentestNetwork", MicroApp: "main",
		OrderNum: 1, Path: "/pentest/network", Component: "pentest/network/index",
		MenuType: "C", Icon: "Internet", ModuleID: "pentest",
		Perms: "pentest:network:view",
	}},
	{ParentChain: "渗透测试/网络与流量", Menu: models.Menu{
		MenuName: "流量拦截", Name: "PentestTraffic", MicroApp: "main",
		OrderNum: 2, Path: "/pentest/traffic", Component: "pentest/traffic/index",
		MenuType: "C", Icon: "Swap", ModuleID: "pentest",
		Perms: "pentest:intercept:view",
	}},
	{ParentChain: "渗透测试/交付与自动化", Menu: models.Menu{
		MenuName: "导出与 MCP", Name: "PentestExport", MicroApp: "main",
		OrderNum: 2, Path: "/pentest/export", Component: "pentest/export/index",
		MenuType: "C", Icon: "CloudDownload", ModuleID: "pentest",
		Perms: "pentest:export:run",
	}},
	{ParentChain: "渗透测试/交付与自动化", Menu: models.Menu{
		MenuName: "通知与定时", Name: "PentestAutomation", MicroApp: "main",
		OrderNum: 3, Path: "/pentest/automation", Component: "pentest/automation/index",
		MenuType: "C", Icon: "Notification", ModuleID: "pentest",
		Perms: "pentest:schedule:view",
	}},
	{ParentChain: "渗透测试/交付与自动化", Menu: models.Menu{
		MenuName: "AI Copilot", Name: "PentestAI", MicroApp: "main",
		OrderNum: 4, Path: "/pentest/ai", Component: "pentest/ai/index",
		MenuType: "C", Icon: "Chat", ModuleID: "pentest",
		Perms: "pentest:ai:view",
	}},
	{ParentChain: "渗透测试/项目管理", Menu: models.Menu{
		MenuName: "创建项目", Name: "PentestProjectCreate", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:project:manage",
	}},
	{ParentChain: "渗透测试/项目管理", Menu: models.Menu{
		MenuName: "管理项目成员", Name: "PentestProjectMember", MicroApp: "main",
		OrderNum: 2, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:project:member",
	}},
	{ParentChain: "渗透测试/扫描任务", Menu: models.Menu{
		MenuName: "创建扫描", Name: "PentestRunCreate", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:scan:run",
	}},
	{ParentChain: "渗透测试/扫描任务", Menu: models.Menu{
		MenuName: "取消扫描", Name: "PentestRunCancel", MicroApp: "main",
		OrderNum: 2, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:scan:cancel",
	}},
	{ParentChain: "渗透测试/扫描任务", Menu: models.Menu{
		MenuName: "阶段重跑", Name: "PentestStageRerun", MicroApp: "main",
		OrderNum: 3, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:stage:rerun",
	}},
	{ParentChain: "渗透测试/网络与流量/网络通道", Menu: models.Menu{
		MenuName: "管理网络", Name: "PentestNetworkManage", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:network:manage",
	}},
	{ParentChain: "渗透测试/网络与流量/网络通道", Menu: models.Menu{
		MenuName: "测试网络", Name: "PentestNetworkTest", MicroApp: "main",
		OrderNum: 2, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:network:test",
	}},
	{ParentChain: "渗透测试/发现与证据", Menu: models.Menu{
		MenuName: "复核发现", Name: "PentestFindingReview", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:finding:review",
	}},
	{ParentChain: "渗透测试/发现与证据", Menu: models.Menu{
		MenuName: "评论发现", Name: "PentestFindingComment", MicroApp: "main",
		OrderNum: 2, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:comment:write",
	}},
	{ParentChain: "渗透测试/发现与证据", Menu: models.Menu{
		MenuName: "保存视图", Name: "PentestSavedView", MicroApp: "main",
		OrderNum: 3, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:view:manage",
	}},
	{ParentChain: "渗透测试/发现与证据", Menu: models.Menu{
		MenuName: "查看证据正文", Name: "PentestFindingEvidence", MicroApp: "main",
		OrderNum: 4, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:finding:evidence",
	}},
	{ParentChain: "渗透测试/测试能力/认证与越权", Menu: models.Menu{
		MenuName: "管理凭证", Name: "PentestAuthManage", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:auth:manage",
	}},
	{ParentChain: "渗透测试/测试能力/扩展测试", Menu: models.Menu{
		MenuName: "审批 risky payload", Name: "PentestApprovalManage", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:approval:manage",
	}},
	{ParentChain: "渗透测试/网络与流量/流量拦截", Menu: models.Menu{
		MenuName: "管理拦截", Name: "PentestInterceptManage", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:intercept:manage",
	}},
	{ParentChain: "渗透测试/网络与流量/流量拦截", Menu: models.Menu{
		MenuName: "管理 CA", Name: "PentestInterceptCA", MicroApp: "main",
		OrderNum: 2, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:intercept:ca",
	}},
	{ParentChain: "渗透测试/网络与流量/流量拦截", Menu: models.Menu{
		MenuName: "管理客户端", Name: "PentestInterceptClient", MicroApp: "main",
		OrderNum: 3, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:intercept:client",
	}},
	{ParentChain: "渗透测试/交付与自动化/AI Copilot", Menu: models.Menu{
		MenuName: "使用 AI", Name: "PentestAIUse", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:ai:use",
	}},
	{ParentChain: "渗透测试/交付与自动化/通知与定时", Menu: models.Menu{
		MenuName: "管理定时", Name: "PentestScheduleManage", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:schedule:manage",
	}},
	{ParentChain: "渗透测试/交付与自动化/通知与定时", Menu: models.Menu{
		MenuName: "管理通知", Name: "PentestNotificationManage", MicroApp: "main",
		OrderNum: 2, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:notification:manage",
	}},
	{ParentChain: "渗透测试/交付与自动化/导出与 MCP", Menu: models.Menu{
		MenuName: "管理 Token", Name: "PentestExportTokenManage", MicroApp: "main",
		OrderNum: 1, MenuType: "F", ModuleID: "pentest",
		Perms: "pentest:export:token",
	}},
}

// seedPermissions 菜单管理相关权限码，需在 auth.EnsureAuthSeedData 之后调用。
//
// 说明：仅"菜单管理"和"路由权限管理"自身接口需要的权限码，
// 其它业务模块的权限码（如 ssl_proxy:tcps:*、media:media:*）在各自模块的
// seed 文件里（media.EnsureSeedData / ssl_proxy.EnsureSeedData 等）。
var seedPermissions = []models.Permission{
	{Code: "auth:menu:view", Name: "菜单查询", ModuleID: "auth", Resource: "menu", Action: "view"},
	{Code: "auth:menu:create", Name: "菜单新增", ModuleID: "auth", Resource: "menu", Action: "create"},
	{Code: "auth:menu:update", Name: "菜单修改", ModuleID: "auth", Resource: "menu", Action: "update"},
	{Code: "auth:menu:delete", Name: "菜单删除", ModuleID: "auth", Resource: "menu", Action: "delete"},
	{Code: "auth:route_perm:view", Name: "路由权限查询", ModuleID: "auth", Resource: "route_perm", Action: "view"},
	{Code: "auth:route_perm:create", Name: "路由权限新增", ModuleID: "auth", Resource: "route_perm", Action: "create"},
	{Code: "auth:route_perm:update", Name: "路由权限修改", ModuleID: "auth", Resource: "route_perm", Action: "update"},
	{Code: "auth:route_perm:delete", Name: "路由权限删除", ModuleID: "auth", Resource: "route_perm", Action: "delete"},
}

// EnsureMenuSeedData 幂等地写入权限码与菜单种子数据。
//
// 顺序约束：seedMenuEntries 中父节点必须先于子节点，
// 这样 resolveParentChain 解析链时父节点已存在于数据库。
//
// 幂等：按 (parent_id, menu_name) upsert。
//   - 已存在且种子字段一致 → 不改动；
//   - 已存在但种子字段不一致 → 只更新种子拥有字段；
//   - visible / status / orderNum / remark 永远不被种子覆盖。
//
// ★ 历史背景：原实现是"已存在就跳过"，导致改种子的修正对老库完全无效
// （例如 component 带 views/ 前缀、path 带 /{microApp} 前缀这类历史脏数据，
// 以前必须手工 UPDATE 才能修，现在重启即自动纠正）。
func EnsureMenuSeedData(db *gorm.DB) error {
	if err := ensurePermissions(db); err != nil {
		return err
	}
	now := time.Now()

	stats := SeedStats{}
	skipped := 0
	// IA 重组：旧库里这些菜单仍平铺在“渗透测试”下。
	// 只把它们从旧根移到新分组；若运维已手工移动到别处，则不覆盖。
	flatRootID, hasFlatRoot := resolveParentChain(db, "渗透测试")
	for _, entry := range seedMenuEntries {
		parentID, ok := resolveParentChain(db, entry.ParentChain)
		if !ok {
			log.Warn().
				Str("parent_chain", entry.ParentChain).
				Str("menu_name", entry.Menu.MenuName).
				Msg("父菜单链不存在，跳过该菜单种子")
			skipped++
			continue
		}
		if hasFlatRoot && parentID != flatRootID && entry.Menu.MenuType != "F" {
			if err := reparentFromFlat(db, flatRootID, parentID, entry.Menu, now); err != nil {
				return err
			}
		}
		m := entry.Menu
		m.ParentID = parentID
		action, err := upsertOneMenu(db, &m, now)
		if err != nil {
			return err
		}
		switch action {
		case SeedCreated:
			stats.Created++
		case SeedUpdated:
			stats.Updated++
		default:
			stats.Unchanged++
		}
	}

	// 输出差异报告：日志里能直接看出"这次升级动了哪些菜单"，
	// 而不是只有一句"就绪"。
	log.Info().
		Int("created", stats.Created).
		Int("updated", stats.Updated).
		Int("unchanged", stats.Unchanged).
		Int("skipped", skipped).
		Msg("菜单种子已就绪（upsert）")
	return nil
}

// resolveParentChain 按菜单名链解析父节点 ID。
func resolveParentChain(db *gorm.DB, chain string) (uint, bool) {
	chain = strings.TrimSpace(chain)
	if chain == "" {
		return 0, true
	}
	parts := strings.Split(chain, "/")
	var cur uint
	for _, name := range parts {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		var m models.Menu
		if err := db.Where("parent_id = ? AND menu_name = ?", cur, name).
			First(&m).Error; err != nil {
			return 0, false
		}
		cur = m.ID
	}
	return cur, true
}

// reparentFromFlat 把仍平铺在旧根下的菜单移动到新分组。
//
// 仅当 name + module_id 全局唯一的记录当前 parent 仍是旧根时才移动：
//   - 新装库：菜单还没创建，不做任何事；
//   - 旧库升级：把平铺菜单一次性移到分组；
//   - 运维已手工移动：保持运维结果，不覆盖。
func reparentFromFlat(db *gorm.DB, flatRootID, parentID uint, m models.Menu, now time.Time) error {
	if parentID == 0 || parentID == flatRootID || m.Name == "" {
		return nil
	}
	var rows []models.Menu
	if err := db.Where("name = ? AND module_id = ?", m.Name, m.ModuleID).
		Limit(2).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].ParentID != flatRootID {
		return nil
	}
	return db.Model(&models.Menu{}).Where("id = ?", rows[0].ID).
		Updates(map[string]interface{}{
			"parent_id":   parentID,
			"update_by":   "system",
			"update_time": now,
		}).Error
}

// ensurePermissions 幂等地写入菜单/路由权限相关权限码。
func ensurePermissions(db *gorm.DB) error {
	for _, p := range seedPermissions {
		var exist models.Permission
		err := db.Where("code = ?", p.Code).First(&exist).Error
		if err == nil {
			continue
		}
		if err != gorm.ErrRecordNotFound {
			return err
		}
		if err := db.Create(&p).Error; err != nil {
			return err
		}
	}
	return nil
}

// SeedAction 种子对单个条目的处理结果。
type SeedAction string

const (
	// SeedCreated 新建。
	SeedCreated SeedAction = "created"
	// SeedUpdated 已存在且字段有变化，已更新。
	SeedUpdated SeedAction = "updated"
	// SeedUnchanged 已存在且无需变更。
	SeedUnchanged SeedAction = "unchanged"
)

// SeedStats 菜单种子的执行统计。
type SeedStats struct {
	Created   int
	Updated   int
	Unchanged int
}

// menuOwnedUpdates 计算"种子拥有字段"的差异。
//
// 只覆盖代码定义的结构字段，绝不包含 visible / status / orderNum / remark
// —— 那是运维在现场调优的东西，重启被覆盖会直接改变客户看到的界面。
//
// 同一个函数被 upsertOneMenu 与 DryRunMenuSeed 共用，
// 目的就是让"实际写入"和"差异报告"永远不会各算一套。
func menuOwnedUpdates(exist models.Menu, m models.Menu) map[string]interface{} {
	updates := map[string]interface{}{}
	if m.Name != "" && exist.Name != m.Name {
		updates["name"] = m.Name
	}
	if m.MicroApp != "" && exist.MicroApp != m.MicroApp {
		updates["micro_app"] = m.MicroApp
	}
	if exist.Path != m.Path {
		updates["path"] = m.Path
	}
	if exist.Component != m.Component {
		updates["component"] = m.Component
	}
	if exist.Query != m.Query {
		updates["query"] = m.Query
	}
	if exist.MenuType != m.MenuType {
		updates["menu_type"] = m.MenuType
	}
	if exist.Perms != m.Perms {
		updates["perms"] = m.Perms
	}
	if m.Icon != "" && exist.Icon != m.Icon {
		updates["icon"] = m.Icon
	}
	if exist.ModuleID != m.ModuleID {
		updates["module_id"] = m.ModuleID
	}
	return updates
}

// MenuSeedDiff 一条菜单种子与库中现状的差异。
type MenuSeedDiff struct {
	// Action created=库里没有，updated=有但字段不同。
	Action SeedAction
	// ParentID / MenuName 定位该菜单（与 upsert 的判重键一致）。
	ParentID uint
	MenuName string
	Path     string
	// Fields 将被写入的列名（已排序，便于稳定比较）。
	Fields []string
}

// DryRunMenuSeed 只读比对菜单种子与库中现状，**不写任何数据**。
//
// 用途：升级前先看"这次会改哪些菜单"，避免升级后才发现界面变了。
// 与线上 upsert 共用 menuOwnedUpdates，因此报告与实际写入一致。
func DryRunMenuSeed(db *gorm.DB) ([]MenuSeedDiff, error) {
	var out []MenuSeedDiff
	for _, entry := range seedMenuEntries {
		parentID, ok := resolveParentChain(db, entry.ParentChain)
		if !ok {
			// 父链缺失通常意味着这是空库（还没建父菜单），
			// 此时报告几千条 created 没有意义，跳过。
			continue
		}
		m := entry.Menu
		m.ParentID = parentID

		var exist models.Menu
		err := db.Where("parent_id = ? AND menu_name = ?", m.ParentID, m.MenuName).
			First(&exist).Error
		if err == gorm.ErrRecordNotFound {
			out = append(out, MenuSeedDiff{
				Action:   SeedCreated,
				ParentID: m.ParentID,
				MenuName: m.MenuName,
				Path:     m.Path,
			})
			continue
		}
		if err != nil {
			return nil, err
		}
		updates := menuOwnedUpdates(exist, m)
		if len(updates) == 0 {
			continue
		}
		out = append(out, MenuSeedDiff{
			Action:   SeedUpdated,
			ParentID: m.ParentID,
			MenuName: m.MenuName,
			Path:     m.Path,
			Fields:   sortedKeys(updates),
		})
	}
	return out, nil
}

func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// upsertOneMenu 按 (parent_id, menu_name) upsert 单个菜单。
//
// ★ 为什么要 upsert：原实现是"存在就跳过"，导致**改了种子对已有库完全无效**。
// 就曾经因为这个机制，权限码修正了但老库没变，表现为"登录正常、点进去 403"。
//
// 字段归属（关键）：
//
//   - 种子拥有：name / microApp / path / component / query /
//     menuType / perms / icon / moduleId
//     —— 这些是"代码定义的结构"，必须跟随代码变化；
//
//     ★ isFrame / isCache 不在其中：种子里这两个字段从不赋值（恒为 0），
//     而表结构默认 is_frame=1。GORM 插入零值时会跳过带 default 的列，
//     库里实际是 1 —— 若把 0 当作"种子权威值"，每次重启都会把 77 条菜单
//     的 is_frame 改写成 0，等于凭空改动客户配置。
//
//   - 运维拥有：visible / status / orderNum / remark
//     —— 这些是"现场调优"，重启不应被覆盖。
//
// 返回本次对该条目的处理结果。
func upsertOneMenu(db *gorm.DB, m *models.Menu, now time.Time) (SeedAction, error) {
	var exist models.Menu
	err := db.Where("parent_id = ? AND menu_name = ?", m.ParentID, m.MenuName).
		First(&exist).Error

	if err == gorm.ErrRecordNotFound {
		if m.Icon == "" {
			m.Icon = "#"
		}
		if m.Name == "" {
			m.Name = deriveRouteName(m.Path, 0)
		}
		if m.MicroApp == "" {
			m.MicroApp = "main"
		}
		m.CreateBy = "system"
		m.CreateTime = now
		m.UpdateBy = "system"
		m.UpdateTime = now
		if err := db.Create(m).Error; err != nil {
			return "", err
		}
		return SeedCreated, nil
	}
	if err != nil {
		return "", err
	}

	updates := menuOwnedUpdates(exist, *m)

	if len(updates) == 0 {
		return SeedUnchanged, nil
	}

	updates["update_by"] = "system"
	updates["update_time"] = now
	if err := db.Model(&models.Menu{}).Where("id = ?", exist.ID).
		Updates(updates).Error; err != nil {
		return "", err
	}
	return SeedUpdated, nil
}

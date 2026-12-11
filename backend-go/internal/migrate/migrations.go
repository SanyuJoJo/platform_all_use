package migrate

import (
	"fmt"
	"strings"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// All 返回全部内置数据迁移，按发布时间顺序排列。
//
// 新增迁移：在此追加，ID 用 `YYYYMMDD_snake_case`，并保证幂等。
func All() []Migration {
	return []Migration{
		{
			ID:          "20261127_rbac_list_to_view",
			Description: "权限码 list → view 归一，补齐模块/审计/License 菜单 perms",
			Run:         rbacListToView,
		},
		{
			ID:          "20261127_super_admin_bootstrap",
			Description: "确保至少存在一个超管账号（否则 admin 只能靠菜单快照取权）",
			Run:         superAdminBootstrap,
		},
		{
			ID:          "20261130_logs_menu_rename",
			Description: "日志审计 → 日志管理（切到主应用 /logs），否则旧菜单指向子应用旧页面",
			Run:         logsMenuRename,
		},
		{
			ID:          "20261209_pentest_search_backfill",
			Description: "回填渗透测试全局检索文档表（发现/资产/入口/run），并清理已软删除对象",
			Run:         pentestSearchBackfill,
		},
		{
			ID:          "20261210_pentest_project_member_backfill",
			Description: "把历史项目 owner/created_by 回填为项目成员（M2 影子模式）",
			Run:         pentestProjectMemberBackfill,
		},
	}
}

// logsMenuRename 把旧的"日志审计"菜单就地改名。
//
// 为什么必须用数据迁移而不是只改种子：菜单种子的稳定键是
// (parent_id, menu_name)。只改种子会"新建一条日志管理 + 旧日志审计留着"，
// 侧边栏出现两个日志入口，而且旧入口仍指向子应用的旧页面。
func logsMenuRename(db *gorm.DB) error {
	res := db.Exec(`UPDATE platform_menu
		SET menu_name = '日志管理', path = '/logs', micro_app = 'main',
		    update_by = 'migrate', update_time = CURRENT_TIMESTAMP
		WHERE path = '/audit-logs' AND menu_name = '日志审计'`)
	if res.Error != nil {
		return fmt.Errorf("日志菜单改名失败: %w", res.Error)
	}

	// 按钮/子菜单跟着父级一起切到主应用，避免出现"父在 main、按钮在子应用"。
	if err := db.Exec(`UPDATE platform_menu SET micro_app = 'main'
		WHERE perms IN ('audit_log:log:export')`).Error; err != nil {
		return fmt.Errorf("日志按钮 micro_app 同步失败: %w", err)
	}
	return nil
}

// rbacListToView 与 migrations/00012_rbac_normalize.sql 等价的数据修复。
//
// 为什么要在代码里再写一遍：00012 属于数据迁移，只由 goose 手工执行；
// 升级时忘记跑 `make migrate-up` 不会有任何报错，但普通角色会在
// 「用户 / 角色 / 权限 / 菜单 / 路由权限 / 模块 / 日志 / License / 媒体 / 直播」
// 这批页面上持续 403，排查成本极高。这里保证只要服务能起来，数据就是对的。
func rbacListToView(db *gorm.DB) error {
	// platform_menu.perms：list → view
	renames := []struct{ from, to string }{
		{"auth:user:list", "auth:user:view"},
		{"auth:role:list", "auth:role:view"},
		{"auth:permission:list", "auth:permission:view"},
		{"auth:menu:list", "auth:menu:view"},
		{"auth:route_perm:list", "auth:route_perm:view"},
	}
	for _, r := range renames {
		if err := db.Exec(
			"UPDATE platform_menu SET perms = ? WHERE perms = ?", r.to, r.from,
		).Error; err != nil {
			return fmt.Errorf("菜单 perms %s→%s 失败: %w", r.from, r.to, err)
		}
	}

	// platform_route_permission.permission_code：list → view
	for _, r := range renames {
		if err := db.Exec(
			"UPDATE platform_route_permission SET permission_code = ? WHERE permission_code = ?",
			r.to, r.from,
		).Error; err != nil {
			return fmt.Errorf("路由清单 %s→%s 失败: %w", r.from, r.to, err)
		}
	}

	// auth_permission.code：先改名，再清理同名残留，避免唯一索引冲突。
	for _, r := range renames {
		var exists int64
		if err := db.Table("auth_permission").
			Where("code = ?", r.to).
			Count(&exists).Error; err != nil {
			return fmt.Errorf("查询权限字典 %s 失败: %w", r.to, err)
		}
		if exists == 0 {
			if err := db.Exec(
				"UPDATE auth_permission SET code = ?, action = 'view' WHERE code = ?",
				r.to, r.from,
			).Error; err != nil {
				return fmt.Errorf("权限字典 %s→%s 失败: %w", r.from, r.to, err)
			}
			continue
		}
		// 目标已存在：删除旧码，并把它挂过的角色-权限关系指向新码。
		var oldID, newID uint
		if err := db.Table("auth_permission").Select("id").
			Where("code = ?", r.from).Scan(&oldID).Error; err != nil {
			return fmt.Errorf("查询旧权限码 %s 失败: %w", r.from, err)
		}
		if err := db.Table("auth_permission").Select("id").
			Where("code = ?", r.to).Scan(&newID).Error; err != nil {
			return fmt.Errorf("查询新权限码 %s 失败: %w", r.to, err)
		}
		if oldID != 0 && newID != 0 {
			if err := db.Exec(
				"UPDATE OR IGNORE auth_role_permission SET permission_id = ? WHERE permission_id = ?",
				newID, oldID,
			).Error; err != nil {
				return fmt.Errorf("迁移角色权限关联 %s 失败: %w", r.from, err)
			}
			if err := db.Exec(
				"DELETE FROM auth_role_permission WHERE permission_id = ?", oldID,
			).Error; err != nil {
				return fmt.Errorf("清理旧角色权限关联 %s 失败: %w", r.from, err)
			}
			if err := db.Exec(
				"DELETE FROM auth_permission WHERE id = ?", oldID,
			).Error; err != nil {
				return fmt.Errorf("清理旧权限码 %s 失败: %w", r.from, err)
			}
		}
	}

	// 补齐缺失页面级的 perms（只在为空时写，不覆盖运维自定义）。
	backfills := []struct{ moduleID, perms string }{
		{"module_manager", "module_manager:module:view"},
		{"audit_log", "audit_log:log:view"},
		{"license", "license:license:view"},
	}
	for _, b := range backfills {
		if err := db.Exec(
			"UPDATE platform_menu SET perms = ? WHERE menu_type = 'C' "+
				"AND module_id = ? AND (perms IS NULL OR perms = '')",
			b.perms, b.moduleID,
		).Error; err != nil {
			return fmt.Errorf("补齐菜单 %s 的 perms 失败: %w", b.moduleID, err)
		}
	}

	// crypto 通用权限码归并到 crypto_console:*（A-02 改动）。
	//
	// 这两条码原先只存在于路由清单的历史数据里：Handler 与种子早已改成
	// crypto_console:*，但旧行还在，导致一致性体检持续报
	// "路由有、菜单无"（严重）。种子按 (method,pattern,code) 判重、
	// 只增不改，因此必须在这里单独回填。
	codeMerges := []struct{ from, to string }{
		{"crypto:operation:execute", "crypto_console:operation:execute"},
		{"crypto:task:view", "crypto_console:task:view"},
		{"crypto:task:cancel", "crypto_console:task:cancel"},
	}
	for _, r := range codeMerges {
		if err := db.Exec(
			"UPDATE platform_route_permission SET permission_code = ? WHERE permission_code = ?",
			r.to, r.from,
		).Error; err != nil {
			return fmt.Errorf("路由清单 %s→%s 失败: %w", r.from, r.to, err)
		}
		// 清掉字典里已无人引用的旧码，避免体检持续报"僵尸权限码"。
		if err := db.Exec(
			"DELETE FROM auth_permission WHERE code = ?", r.from,
		).Error; err != nil {
			return fmt.Errorf("清理旧权限码 %s 失败: %w", r.from, err)
		}
	}

	return nil
}

// superAdminBootstrap 库里没有任何超管时，把 admin 用户提升为超管。
//
// 语义与 auth.ensureSuperAdminBootstrap 一致：只在"一个超管都没有"时生效，
// 运维手工撤销后不会被重启重新打开。
func superAdminBootstrap(db *gorm.DB) error {
	var count int64
	if err := db.Table("auth_user").
		Where("is_super_admin = ?", true).
		Count(&count).Error; err != nil {
		return fmt.Errorf("统计超管数量失败: %w", err)
	}
	if count > 0 {
		return nil
	}

	res := db.Exec("UPDATE auth_user SET is_super_admin = ? WHERE username = ?", true, "admin")
	if res.Error != nil {
		return fmt.Errorf("提升 admin 为超管失败: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("库中不存在 admin 用户，无法自动建立超管（请手工指定）")
	}
	log.Warn().
		Int64("rows", res.RowsAffected).
		Msg("库中无超管，已将 admin 提升为超管")
	return nil
}

// Summary 生成一行人类可读的汇总。
func (r *Report) Summary() string {
	if r == nil {
		return "迁移未执行"
	}
	parts := []string{fmt.Sprintf("本次执行 %d", r.Applied), fmt.Sprintf("跳过 %d", r.Skipped)}
	if r.FailCount > 0 {
		parts = append(parts, fmt.Sprintf("失败 %d", r.FailCount))
	}
	return strings.Join(parts, " / ") + fmt.Sprintf("（%dms）", r.DurationMS)
}

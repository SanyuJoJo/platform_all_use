package migrate

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/models"
)

func setupDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "mig.db") + "?_pragma=busy_timeout(5000)&journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return db
}

// seedLegacy 造一个"未执行 00012"的旧库：菜单与字典仍是 list 命名，
// 模块/审计/License 菜单没有 perms，且没有任何超管。
func seedLegacy(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(
		&models.Menu{}, &models.Permission{}, &models.User{},
		&models.RoutePermission{}, &models.AuthRoleMenu{}, &models.UserRole{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	menus := []models.Menu{
		{MenuName: "用户管理", Name: "U", MenuType: "C", ModuleID: "auth", Perms: "auth:user:list"},
		{MenuName: "角色管理", Name: "R", MenuType: "C", ModuleID: "auth", Perms: "auth:role:list"},
		{MenuName: "权限管理", Name: "P", MenuType: "C", ModuleID: "auth", Perms: "auth:permission:list"},
		{MenuName: "菜单管理", Name: "M", MenuType: "C", ModuleID: "auth", Perms: "auth:menu:list"},
		{MenuName: "路由权限", Name: "RP", MenuType: "C", ModuleID: "auth", Perms: "auth:route_perm:list"},
		{MenuName: "模块管理", Name: "Mod", MenuType: "C", ModuleID: "module_manager", Perms: ""},
		{MenuName: "日志审计", Name: "Audit", MenuType: "C", ModuleID: "audit_log", Perms: ""},
		{MenuName: "License 管理", Name: "Lic", MenuType: "C", ModuleID: "license", Perms: ""},
	}
	if err := db.Create(&menus).Error; err != nil {
		t.Fatalf("seed menus: %v", err)
	}

	perms := []models.Permission{
		{Code: "auth:user:list", Name: "旧", ModuleID: "auth", Resource: "user", Action: "list"},
		{Code: "auth:role:list", Name: "旧", ModuleID: "auth", Resource: "role", Action: "list"},
	}
	if err := db.Create(&perms).Error; err != nil {
		t.Fatalf("seed perms: %v", err)
	}

	routes := []models.RoutePermission{
		{HTTPMethod: "GET", RoutePattern: "/api/v1/auth/users", PermissionCode: "auth:user:list"},
	}
	if err := db.Create(&routes).Error; err != nil {
		t.Fatalf("seed routes: %v", err)
	}

	if err := db.Create(&models.User{
		Username: "admin", PasswordHash: "x", Nickname: "admin", Status: 1, IsSuperAdmin: false,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
}

// TestRunIsIdempotent 重复执行不应重复记录，也不应报错。
func TestRunIsIdempotent(t *testing.T) {
	db := setupDB(t)
	seedLegacy(t, db)

	rep1, err := Run(db, All())
	if err != nil {
		t.Fatalf("run1: %v", err)
	}
	if rep1.Applied == 0 {
		t.Fatal("首次执行应有迁移被应用")
	}
	if rep1.FailCount != 0 {
		t.Fatalf("首次执行不应失败: %+v", rep1)
	}

	rep2, err := Run(db, All())
	if err != nil {
		t.Fatalf("run2: %v", err)
	}
	if rep2.Applied != 0 {
		t.Errorf("第二次执行 applied = %d, want 0", rep2.Applied)
	}
	if rep2.Skipped != len(All()) {
		t.Errorf("第二次 skipped = %d, want %d", rep2.Skipped, len(All()))
	}

	var records int64
	if err := db.Table("platform_schema_migration").Count(&records).Error; err != nil {
		t.Fatalf("count records: %v", err)
	}
	if records != int64(len(All())) {
		t.Errorf("records = %d, want %d", records, len(All()))
	}
}

// TestRbacListToViewFixesLegacyDB 旧库执行后应全部归一到 view。
func TestRbacListToViewFixesLegacyDB(t *testing.T) {
	db := setupDB(t)
	seedLegacy(t, db)

	if _, err := Run(db, All()); err != nil {
		t.Fatalf("run: %v", err)
	}

	var stale []string
	if err := db.Model(&models.Menu{}).
		Where("perms LIKE ?", "auth:%:list").
		Pluck("perms", &stale).Error; err != nil {
		t.Fatalf("query menu: %v", err)
	}
	if len(stale) > 0 {
		t.Errorf("菜单仍有旧权限码: %v", stale)
	}

	for _, tbl := range []struct {
		name, col, want string
	}{
		{"platform_menu", "perms", "auth:user:view"},
		{"platform_route_permission", "permission_code", "auth:user:view"},
		{"auth_permission", "code", "auth:user:view"},
	} {
		var n int64
		if err := db.Table(tbl.name).Where(tbl.col+" = ?", tbl.want).Count(&n).Error; err != nil {
			t.Fatalf("query %s: %v", tbl.name, err)
		}
		if n == 0 {
			t.Errorf("%s.%s 未归一到 %s", tbl.name, tbl.col, tbl.want)
		}
	}

	// 空 perms 的页面菜单应被补齐
	backfills := map[string]string{
		"module_manager": "module_manager:module:view",
		"audit_log":      "audit_log:log:view",
		"license":        "license:license:view",
	}
	for mod, want := range backfills {
		var got string
		if err := db.Model(&models.Menu{}).
			Where("menu_type = 'C' AND module_id = ?", mod).
			Pluck("perms", &got).Error; err != nil {
			t.Fatalf("query menu %s: %v", mod, err)
		}
		if got != want {
			t.Errorf("菜单 %s perms = %q, want %q", mod, got, want)
		}
	}

	// 旧码记录应已清理
	var old int64
	if err := db.Model(&models.Permission{}).
		Where("code = ?", "auth:user:list").Count(&old).Error; err != nil {
		t.Fatalf("count old: %v", err)
	}
	if old != 0 {
		t.Errorf("旧权限码残留 %d 条", old)
	}
}

// TestSuperAdminBootstrap 无超管时提升 admin；已有超管时不动。
func TestSuperAdminBootstrap(t *testing.T) {
	db := setupDB(t)
	seedLegacy(t, db)

	if _, err := Run(db, All()); err != nil {
		t.Fatalf("run: %v", err)
	}
	var user models.User
	if err := db.Where("username = ?", "admin").First(&user).Error; err != nil {
		t.Fatalf("load admin: %v", err)
	}
	if !user.IsSuperAdmin {
		t.Fatal("admin 应被提升为超管")
	}

	// 反向场景：另有超管，运维刻意撤销 admin —— 重跑不应再打开
	if err := db.Create(&models.User{
		Username: "ops", PasswordHash: "x", Nickname: "ops", Status: 1, IsSuperAdmin: true,
	}).Error; err != nil {
		t.Fatalf("create ops: %v", err)
	}
	if err := db.Model(&models.User{}).
		Where("username = ?", "admin").
		Update("is_super_admin", false).Error; err != nil {
		t.Fatalf("revoke admin: %v", err)
	}

	trimmed := trimIDs(All(), "20261127_super_admin_bootstrap")
	if _, err := Run(db, trimmed); err != nil {
		t.Fatalf("re-run: %v", err)
	}

	if err := db.Where("username = ?", "admin").First(&user).Error; err != nil {
		t.Fatalf("reload admin: %v", err)
	}
	if user.IsSuperAdmin {
		t.Fatal("已有其它超管时，不应把被撤销的 admin 重新提升")
	}
}

// trimIDs 去掉指定 ID 的迁移，用于验证"只保留其它迁移"时的行为。
func trimIDs(list []Migration, drop ...string) []Migration {
	set := make(map[string]struct{}, len(drop))
	for _, d := range drop {
		set[d] = struct{}{}
	}
	out := make([]Migration, 0, len(list))
	for _, m := range list {
		if _, ok := set[m.ID]; ok {
			continue
		}
		out = append(out, m)
	}
	return out
}

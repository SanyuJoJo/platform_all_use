package menu

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/models"
)

// setupSeedTestDB 创建临时文件 SQLite 并建表。
func setupSeedTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "menu_seed.db")
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open test db failed: %v", err)
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := models.AutoMigrate(db); err != nil {
		t.Fatalf("migrate test db failed: %v", err)
	}
	return db
}

func menuPermsByPath(t *testing.T, db *gorm.DB, microApp, path string) string {
	t.Helper()
	var m models.Menu
	err := db.Where("micro_app = ? AND path = ?", microApp, path).First(&m).Error
	if err != nil {
		t.Fatalf("menu not found micro_app=%s path=%s: %v", microApp, path, err)
	}
	return m.Perms
}

// TestEnsureMenuSeedDataPermissions 校验权限码归一后的关键不变量：
//   - 系统管理页面使用 view 而不是 list；
//   - 模块/审计/License 页面自身带 view 权限；
//   - 音视频页面有可勾选的上传/删除/推流按钮；
//   - 证书控制台有执行密码操作按钮。
func TestEnsureMenuSeedDataPermissions(t *testing.T) {
	db := setupSeedTestDB(t)
	if err := EnsureMenuSeedData(db); err != nil {
		t.Fatalf("seed menu failed: %v", err)
	}

	cases := []struct {
		name     string
		microApp string
		path     string
		want     string
	}{
		{"用户管理", "auth", "/system/users", "auth:user:view"},
		{"角色管理", "auth", "/system/roles", "auth:role:view"},
		{"权限管理", "main", "/system/permissions", "auth:permission:view"},
		{"菜单管理", "auth", "/system/menus", "auth:menu:view"},
		{"模块管理", "module_manager", "/modules", "module_manager:module:view"},
		{"日志管理", "main", "/logs", ""},
		{"License 管理", "main", "/license", ""},
		{"License 客户端", "main", "/license/client", "license:license:view"},
		{"License 服务端", "main", "/license/server", "license:center:manage"},
		{"媒体库", "media", "/", "media:media:view"},
		{"直播管理", "media", "/live", "media:live:play"},
	}
	for _, tc := range cases {
		if got := menuPermsByPath(t, db, tc.microApp, tc.path); got != tc.want {
			t.Errorf("%s perms = %q, want %q", tc.name, got, tc.want)
		}
	}

	// 按钮权限必须存在，否则角色勾选页面后写接口仍 403。
	buttonPerms := []string{
		"media:media:upload",
		"media:media:delete",
		"media:live:push",
		"media:live:stop",
		"crypto_console:operation:execute",
		"crypto_console:task:cancel",
	}
	for _, code := range buttonPerms {
		var count int64
		if err := db.Model(&models.Menu{}).
			Where("menu_type = ? AND perms = ?", "F", code).
			Count(&count).Error; err != nil {
			t.Fatalf("count perms %s failed: %v", code, err)
		}
		if count == 0 {
			t.Errorf("missing F menu for permission %q", code)
		}
	}

	// 菜单里不允许再出现 auth:*:list 历史命名。
	var stale []string
	if err := db.Model(&models.Menu{}).
		Where("perms LIKE ?", "auth:%:list").
		Pluck("perms", &stale).Error; err != nil {
		t.Fatalf("query stale perms failed: %v", err)
	}
	if len(stale) > 0 {
		t.Errorf("stale list perms remain: %s", strings.Join(stale, ", "))
	}
}

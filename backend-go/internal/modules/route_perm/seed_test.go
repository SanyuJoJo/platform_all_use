package route_perm

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/models"
)

func setupSeedDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "rp.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if sqlDB, e := db.DB(); e == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(&models.RoutePermission{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// TestSeedMarksBuiltin 种子写入的行必须带 builtin 标记（否则永远无法清理）。
func TestSeedMarksBuiltin(t *testing.T) {
	db := setupSeedDB(t)
	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var total, builtin int64
	db.Model(&models.RoutePermission{}).Count(&total)
	db.Model(&models.RoutePermission{}).Where("seed_source = ?", SeedSourceBuiltin).Count(&builtin)
	if total == 0 {
		t.Fatal("种子未写入任何行")
	}
	if total != builtin {
		t.Errorf("total=%d builtin=%d，存在未标记的种子行", total, builtin)
	}
}

// TestSeedIsIdempotent 重复执行不产生重复行。
func TestSeedIsIdempotent(t *testing.T) {
	db := setupSeedDB(t)
	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed 1: %v", err)
	}
	var n1 int64
	db.Model(&models.RoutePermission{}).Count(&n1)

	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed 2: %v", err)
	}
	var n2 int64
	db.Model(&models.RoutePermission{}).Count(&n2)

	if n1 != n2 {
		t.Errorf("行数变化：%d -> %d", n1, n2)
	}
}

// TestSeedUpdatesOwnedFields 种子拥有的字段应被更新（这正是原实现的缺陷）。
func TestSeedUpdatesOwnedFields(t *testing.T) {
	db := setupSeedDB(t)
	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// 取一条种子行，人为篡改 description 与 module_id
	var row models.RoutePermission
	if err := db.Where("seed_source = ?", SeedSourceBuiltin).First(&row).Error; err != nil {
		t.Fatalf("load: %v", err)
	}
	origDesc, origModule := row.Description, row.ModuleID
	if err := db.Model(&models.RoutePermission{}).Where("id = ?", row.ID).
		Updates(map[string]interface{}{
			"description": "被人改坏的描述",
			"module_id":   "wrong_module",
		}).Error; err != nil {
		t.Fatalf("corrupt: %v", err)
	}

	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed again: %v", err)
	}

	var after models.RoutePermission
	db.First(&after, row.ID)
	if after.Description != origDesc {
		t.Errorf("description 未被种子修复：%q -> %q", "被人改坏的描述", after.Description)
	}
	if after.ModuleID != origModule {
		t.Errorf("module_id 未被种子修复：%q != %q", after.ModuleID, origModule)
	}
}

// TestSeedPreservesOperatorStatus 运维停用的行，重启不应被重新启用。
func TestSeedPreservesOperatorStatus(t *testing.T) {
	db := setupSeedDB(t)
	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var row models.RoutePermission
	db.Where("seed_source = ?", SeedSourceBuiltin).First(&row)
	if err := db.Model(&models.RoutePermission{}).Where("id = ?", row.ID).
		Update("status", 1).Error; err != nil {
		t.Fatalf("disable: %v", err)
	}

	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed again: %v", err)
	}

	var after models.RoutePermission
	db.First(&after, row.ID)
	if after.Status != 1 {
		t.Errorf("运维停用状态被种子覆盖：status=%d", after.Status)
	}
}

// TestSeedRemovesStaleBuiltin 代码里已不存在的种子行应被清理。
func TestSeedRemovesStaleBuiltin(t *testing.T) {
	db := setupSeedDB(t)
	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// 伪造一条"已从代码中删除"的种子行
	stale := models.RoutePermission{
		HTTPMethod:     "GET",
		RoutePattern:   "/api/v1/__stale__",
		PermissionCode: "stale:code:view",
		ModuleID:       "stale",
		SeedSource:     SeedSourceBuiltin,
	}
	if err := db.Create(&stale).Error; err != nil {
		t.Fatalf("create stale: %v", err)
	}

	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed again: %v", err)
	}

	var n int64
	db.Model(&models.RoutePermission{}).Where("route_pattern = ?", "/api/v1/__stale__").Count(&n)
	if n != 0 {
		t.Error("陈旧种子行未被清理")
	}
}

// TestSeedKeepsOperatorCustomRows 运维手工添加的行（seed_source 为空）绝不能被删。
func TestSeedKeepsOperatorCustomRows(t *testing.T) {
	db := setupSeedDB(t)
	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed: %v", err)
	}

	custom := models.RoutePermission{
		HTTPMethod:     "GET",
		RoutePattern:   "/api/v1/__custom__",
		PermissionCode: "custom:code:view",
		ModuleID:       "custom",
		// SeedSource 留空：表示运维手工添加
	}
	if err := db.Create(&custom).Error; err != nil {
		t.Fatalf("create custom: %v", err)
	}

	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed again: %v", err)
	}

	var n int64
	db.Model(&models.RoutePermission{}).Where("route_pattern = ?", "/api/v1/__custom__").Count(&n)
	if n != 1 {
		t.Error("运维自定义行被误删")
	}
}

// TestSeedBackfillsSourceOnLegacyRows 老库的种子行没有标记，命中种子后应补上。
func TestSeedBackfillsSourceOnLegacyRows(t *testing.T) {
	db := setupSeedDB(t)

	// 模拟老库：写入一条与种子三元组相同但无标记的行
	first := seedRoutePermissions[0]
	legacy := models.RoutePermission{
		HTTPMethod:     first.HTTPMethod,
		RoutePattern:   first.RoutePattern,
		PermissionCode: first.PermissionCode,
		ModuleID:       first.ModuleID,
		Description:    first.Description,
		SeedSource:     "",
	}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatalf("create legacy: %v", err)
	}

	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var after models.RoutePermission
	db.First(&after, legacy.ID)
	if after.SeedSource != SeedSourceBuiltin {
		t.Errorf("老库种子行未补上标记：%q", after.SeedSource)
	}
}

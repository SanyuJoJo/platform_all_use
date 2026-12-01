package route_perm

import (
	"testing"

	"backend-go/internal/models"
)

// TestDryRunSeedDataIsCleanAfterSeed 种子刚跑完，差异报告应为空。
func TestDryRunSeedDataIsCleanAfterSeed(t *testing.T) {
	db := setupSeedDB(t)
	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("种子失败: %v", err)
	}

	diffs, err := DryRunSeedData(db)
	if err != nil {
		t.Fatalf("差异比对失败: %v", err)
	}
	if len(diffs) != 0 {
		t.Errorf("刚跑完种子仍有 %d 条差异，首个：%+v", len(diffs), diffs[0])
	}
}

// TestDryRunSeedDataReportsStale 陈旧种子行必须以 removed 出现在报告里，且不被删除。
func TestDryRunSeedDataReportsStale(t *testing.T) {
	db := setupSeedDB(t)
	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("种子失败: %v", err)
	}

	stale := models.RoutePermission{
		HTTPMethod:     "GET",
		RoutePattern:   "/api/v1/__stale_drift__",
		PermissionCode: "stale:drift:view",
		ModuleID:       "stale",
		SeedSource:     SeedSourceBuiltin,
	}
	if err := db.Create(&stale).Error; err != nil {
		t.Fatalf("创建陈旧行失败: %v", err)
	}

	diffs, err := DryRunSeedData(db)
	if err != nil {
		t.Fatalf("差异比对失败: %v", err)
	}

	var hit *RoutePermSeedDiff
	for i := range diffs {
		if diffs[i].Pattern == "/api/v1/__stale_drift__" {
			hit = &diffs[i]
			break
		}
	}
	if hit == nil {
		t.Fatal("差异报告未检出陈旧种子行")
	}
	if hit.Action != SeedRemoved {
		t.Errorf("Action=%s，应为 removed", hit.Action)
	}

	var n int64
	db.Model(&models.RoutePermission{}).
		Where("route_pattern = ?", "/api/v1/__stale_drift__").Count(&n)
	if n != 1 {
		t.Error("DryRun 竟然删除了数据")
	}
}

// TestDryRunSeedDataReportsUpdate 种子字段被改坏时，报告应指出具体字段且不写库。
func TestDryRunSeedDataReportsUpdate(t *testing.T) {
	db := setupSeedDB(t)
	if err := EnsureSeedData(db); err != nil {
		t.Fatalf("种子失败: %v", err)
	}

	var row models.RoutePermission
	if err := db.Where("seed_source = ?", SeedSourceBuiltin).First(&row).Error; err != nil {
		t.Fatalf("加载种子行失败: %v", err)
	}
	if err := db.Model(&models.RoutePermission{}).Where("id = ?", row.ID).
		Update("description", "__drift__").Error; err != nil {
		t.Fatalf("制造差异失败: %v", err)
	}

	diffs, err := DryRunSeedData(db)
	if err != nil {
		t.Fatalf("差异比对失败: %v", err)
	}

	var hit *RoutePermSeedDiff
	for i := range diffs {
		if diffs[i].Code == row.PermissionCode && diffs[i].Pattern == row.RoutePattern {
			hit = &diffs[i]
			break
		}
	}
	if hit == nil {
		t.Fatal("差异报告未检出被修改的 description")
	}
	if hit.Action != SeedUpdated {
		t.Errorf("Action=%s，应为 updated", hit.Action)
	}
	hasDesc := false
	for _, f := range hit.Fields {
		if f == "description" {
			hasDesc = true
		}
	}
	if !hasDesc {
		t.Errorf("Fields=%v，应包含 description", hit.Fields)
	}

	var after models.RoutePermission
	if err := db.First(&after, row.ID).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if after.Description != "__drift__" {
		t.Errorf("DryRun 竟然修改了数据库：description=%q", after.Description)
	}
}

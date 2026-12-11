package menu

import (
	"testing"

	"gorm.io/gorm"

	"backend-go/internal/models"
)

// seedMenuWithComponent 找一条"有 component 的种子菜单"，返回库中该行。
//
// 用真实种子而非硬编码名称，避免种子调整后测试失效。
func seedMenuWithComponent(t *testing.T, db *gorm.DB) models.Menu {
	t.Helper()
	for _, entry := range seedMenuEntries {
		if entry.Menu.Component == "" {
			continue
		}
		parentID, ok := resolveParentChain(db, entry.ParentChain)
		if !ok {
			continue
		}
		var m models.Menu
		err := db.Where("parent_id = ? AND menu_name = ?", parentID, entry.Menu.MenuName).
			First(&m).Error
		if err != nil {
			continue
		}
		return m
	}
	t.Fatal("种子中找不到带 component 的可测试菜单")
	return models.Menu{}
}

// TestMenuSeedFixesOwnedField 种子字段被改坏后，重启应自动纠正。
//
// 这是 E-01 的核心验收项：原实现"存在就跳过"，改了种子对老库无效。
func TestMenuSeedFixesOwnedField(t *testing.T) {
	db := setupSeedTestDB(t)
	if err := EnsureMenuSeedData(db); err != nil {
		t.Fatalf("首次种子失败: %v", err)
	}

	target := seedMenuWithComponent(t, db)
	wantComponent := target.Component
	if wantComponent == "" {
		t.Fatal("测试前提取的 component 为空")
	}

	if err := db.Model(&models.Menu{}).Where("id = ?", target.ID).
		Update("component", "views/__corrupted__").Error; err != nil {
		t.Fatalf("制造脏数据失败: %v", err)
	}

	if err := EnsureMenuSeedData(db); err != nil {
		t.Fatalf("二次种子失败: %v", err)
	}

	var after models.Menu
	if err := db.First(&after, target.ID).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if after.Component != wantComponent {
		t.Errorf("component 未被修复：%q，应为 %q", after.Component, wantComponent)
	}
}

// TestMenuSeedPreservesOperatorFields 运维字段（visible/status/orderNum/remark）
// 必须原样保留 —— 重启把这个覆盖掉会直接改变客户看到的界面。
func TestMenuSeedPreservesOperatorFields(t *testing.T) {
	db := setupSeedTestDB(t)
	if err := EnsureMenuSeedData(db); err != nil {
		t.Fatalf("首次种子失败: %v", err)
	}

	target := seedMenuWithComponent(t, db)

	wantVisible, wantStatus, wantOrder, wantRemark := int8(1), int8(1), 99, "现场调优：置底"
	if err := db.Model(&models.Menu{}).Where("id = ?", target.ID).
		Updates(map[string]interface{}{
			"visible":   wantVisible,
			"status":    wantStatus,
			"order_num": wantOrder,
			"remark":    wantRemark,
		}).Error; err != nil {
		t.Fatalf("设置运维字段失败: %v", err)
	}

	if err := EnsureMenuSeedData(db); err != nil {
		t.Fatalf("二次种子失败: %v", err)
	}

	var after models.Menu
	if err := db.First(&after, target.ID).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if after.Visible != wantVisible || after.Status != wantStatus ||
		after.OrderNum != wantOrder || after.Remark != wantRemark {
		t.Errorf("运维字段被覆盖：visible=%d status=%d orderNum=%d remark=%q",
			after.Visible, after.Status, after.OrderNum, after.Remark)
	}
}

// TestMenuSeedRegroupsFlatPentestMenus IA 重组：
// 旧库里平铺在“渗透测试”下的专项菜单，重启后应移到分组，而不是复制一份。
func TestMenuSeedRegroupsFlatPentestMenus(t *testing.T) {
	db := setupSeedTestDB(t)
	if err := EnsureMenuSeedData(db); err != nil {
		t.Fatalf("首次种子失败: %v", err)
	}

	var root models.Menu
	if err := db.Where("menu_name = ? AND parent_id = 0", "渗透测试").First(&root).Error; err != nil {
		t.Fatalf("未找到渗透测试根: %v", err)
	}
	var group models.Menu
	if err := db.Where("menu_name = ? AND parent_id = ?", "网络与流量", root.ID).First(&group).Error; err != nil {
		t.Fatalf("未找到网络与流量分组: %v", err)
	}

	var netMenu models.Menu
	if err := db.Where("name = ?", "PentestNetwork").First(&netMenu).Error; err != nil {
		t.Fatalf("未找到网络通道菜单: %v", err)
	}
	if netMenu.ParentID != group.ID {
		t.Fatalf("首次种子后网络通道 parent=%d，应为分组 %d", netMenu.ParentID, group.ID)
	}

	// 模拟旧库：仍在根下平铺。
	if err := db.Model(&models.Menu{}).Where("id = ?", netMenu.ID).
		Update("parent_id", root.ID).Error; err != nil {
		t.Fatalf("模拟旧布局失败: %v", err)
	}
	if err := EnsureMenuSeedData(db); err != nil {
		t.Fatalf("二次种子失败: %v", err)
	}

	var after models.Menu
	if err := db.First(&after, netMenu.ID).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if after.ParentID != group.ID {
		t.Errorf("重启后未移入分组：parent=%d，应为 %d", after.ParentID, group.ID)
	}

	var duplicates int64
	if err := db.Model(&models.Menu{}).Where("name = ?", "PentestNetwork").Count(&duplicates).Error; err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if duplicates != 1 {
		t.Errorf("网络通道出现 %d 条重复菜单", duplicates)
	}

	diffs, err := DryRunMenuSeed(db)
	if err != nil {
		t.Fatalf("差异比对失败: %v", err)
	}
	if len(diffs) != 0 {
		t.Errorf("重组后仍有 %d 条差异，首个：%+v", len(diffs), diffs[0])
	}
}

// TestDryRunMenuSeedIsCleanAfterSeed 种子刚跑完，差异报告应为空。
func TestDryRunMenuSeedIsCleanAfterSeed(t *testing.T) {
	db := setupSeedTestDB(t)
	if err := EnsureMenuSeedData(db); err != nil {
		t.Fatalf("种子失败: %v", err)
	}

	diffs, err := DryRunMenuSeed(db)
	if err != nil {
		t.Fatalf("差异比对失败: %v", err)
	}
	if len(diffs) != 0 {
		t.Errorf("刚跑完种子仍有 %d 条差异，首个：%+v", len(diffs), diffs[0])
	}
}

// TestDryRunMenuSeedReportsWithoutWriting 差异报告必须只读。
func TestDryRunMenuSeedReportsWithoutWriting(t *testing.T) {
	db := setupSeedTestDB(t)
	if err := EnsureMenuSeedData(db); err != nil {
		t.Fatalf("种子失败: %v", err)
	}

	target := seedMenuWithComponent(t, db)
	if err := db.Model(&models.Menu{}).Where("id = ?", target.ID).
		Update("perms", "__drift__").Error; err != nil {
		t.Fatalf("制造差异失败: %v", err)
	}

	diffs, err := DryRunMenuSeed(db)
	if err != nil {
		t.Fatalf("差异比对失败: %v", err)
	}

	var found *MenuSeedDiff
	for i := range diffs {
		if diffs[i].MenuName == target.MenuName && diffs[i].ParentID == target.ParentID {
			found = &diffs[i]
			break
		}
	}
	if found == nil {
		t.Fatal("差异报告未检出被修改的 perms")
	}
	if found.Action != SeedUpdated {
		t.Errorf("Action=%s，应为 updated", found.Action)
	}
	hasPerms := false
	for _, f := range found.Fields {
		if f == "perms" {
			hasPerms = true
		}
	}
	if !hasPerms {
		t.Errorf("Fields=%v，应包含 perms", found.Fields)
	}

	// 关键：报告不得写库
	var after models.Menu
	if err := db.First(&after, target.ID).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if after.Perms != "__drift__" {
		t.Errorf("DryRun 竟然修改了数据库：perms=%q", after.Perms)
	}
}

package auth

import (
	"testing"

	"backend-go/internal/models"
)

// TestPermissionConsistencyReport 校验三方一致性检查的分级是否正确。
//
// 这个接口是权限页的"体检入口"，判错会直接误导运维，
// 所以对每条分支都单独构造数据验证。
func TestPermissionConsistencyReport(t *testing.T) {
	svc, db := setupTestService(t)

	// setupTestService 只跑 auth 种子（权限字典），
	// 菜单 / 路由清单种子在 menu、route_perm 包里，不能从这里调用。
	// 因此本测试自建一份"正确的三方数据"，再逐个注入异常形态验证分级。

	// 正常：字典 + 菜单 +的路由清单三方都有 → 不应被任何一项误报
	healthyPerm := models.Permission{
		Code: "healthy:item:view", Name: "健康权限",
		ModuleID: "healthy", Resource: "item", Action: "view",
	}
	if err := db.Create(&healthyPerm).Error; err != nil {
		t.Fatalf("create permission: %v", err)
	}
	healthyMenu := models.Menu{
		MenuName: "健康菜单", Name: "HealthyMenu", MenuType: "F",
		Perms: "healthy:item:view", ModuleID: "healthy", Status: 0,
	}
	if err := db.Create(&healthyMenu).Error; err != nil {
		t.Fatalf("create menu: %v", err)
	}
	if err := db.Create(&models.RoutePermission{
		HTTPMethod: "GET", RoutePattern: "/api/v1/healthy",
		PermissionCode: "healthy:item:view", ModuleID: "healthy",
	}).Error; err != nil {
		t.Fatalf("create route perm: %v", err)
	}

	// 1) 路由清单登记了、但没有任何菜单 → 严重（普通角色恒 403）
	if err := db.Create(&models.RoutePermission{
		HTTPMethod: "GET", RoutePattern: "/api/v1/orphan-probe",
		PermissionCode: "orphan:probe:view", ModuleID: "orphan",
	}).Error; err != nil {
		t.Fatalf("create route perm: %v", err)
	}
	// 让 orphan 同时存在于字典，隔离出"仅有路由、无菜单"这一种形态
	if err := db.Create(&models.Permission{
		Code: "orphan:probe:view", Name: "孤儿权限",
		ModuleID: "orphan", Resource: "probe", Action: "view",
	}).Error; err != nil {
		t.Fatalf("create orphan permission: %v", err)
	}

	// 2) 菜单声明了、但字典里没有 → 中
	menu := models.Menu{
		MenuName: "野菜单", Name: "WildMenu", MenuType: "F",
		Perms: "wild:menu:view", ModuleID: "wild", Status: 0,
	}
	if err := db.Create(&menu).Error; err != nil {
		t.Fatalf("create menu: %v", err)
	}

	// 3) 字典里有、但菜单和路由都没引用 → 低（僵尸码）
	if err := db.Create(&models.Permission{
		Code: "zombie:code:view", Name: "僵尸权限",
		ModuleID: "zombie", Resource: "code", Action: "view",
	}).Error; err != nil {
		t.Fatalf("create permission: %v", err)
	}

	report, err := svc.PermissionConsistencyReport()
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if report.Healthy {
		t.Error("healthy should be false when severe issues exist")
	}

	assertHas := func(name string, list []PermissionIssueOut, want string) {
		t.Helper()
		for _, it := range list {
			if it.Code == want {
				return
			}
		}
		t.Errorf("%s missing %q, got %+v", name, want, list)
	}
	assertNotHas := func(name string, list []PermissionIssueOut, bad string) {
		t.Helper()
		for _, it := range list {
			if it.Code == bad {
				t.Errorf("%s should not contain %q", name, bad)
				return
			}
		}
	}

	assertHas("OrphanInRoute", report.OrphanInRoute, "orphan:probe:view")
	assertHas("OrphanInMenu", report.OrphanInMenu, "wild:menu:view")
	assertHas("UnreferencedInDict", report.UnreferencedInDict, "zombie:code:view")

	// 三方齐备的权限码不应被任何一项误报
	assertNotHas("OrphanInRoute", report.OrphanInRoute, "healthy:item:view")
	assertNotHas("OrphanInMenu", report.OrphanInMenu, "healthy:item:view")
	assertNotHas("OrphanInDictionary", report.OrphanInDictionary, "healthy:item:view")
	assertNotHas("UnreferencedInDict", report.UnreferencedInDict, "healthy:item:view")
	assertNotHas("RouteWithoutPermission", report.RouteWithoutPermission, "healthy:item:view")

	// "仅路由、无菜单"应归入 OrphanInDictionary，而不是 UnreferencedInDict
	assertHas("OrphanInDictionary", report.OrphanInDictionary, "orphan:probe:view")
	assertNotHas("UnreferencedInDict", report.UnreferencedInDict, "orphan:probe:view")
}

// TestListPermissionsEnrichesRefs 校验权限列表带上了菜单/角色/路由引用数。
func TestListPermissionsEnrichesRefs(t *testing.T) {
	svc, db := setupTestService(t)

	// 自建一条三方齐备的权限码，验证计数与去重。
	const code = "smoke:ref:view"
	perm := models.Permission{
		Code: code, Name: "引用统计", ModuleID: "smoke",
		Resource: "ref", Action: "view",
	}
	if err := db.Create(&perm).Error; err != nil {
		t.Fatalf("create permission: %v", err)
	}

	// 同一权限码声明在 3 个菜单上 → menu_count = 3
	var menuIDs []uint
	for _, name := range []string{"引用菜单A", "引用菜单B", "引用菜单C"} {
		m := models.Menu{
			MenuName: name, Name: "Ref" + name, MenuType: "F",
			Perms: code, ModuleID: "smoke", Status: 0,
		}
		if err := db.Create(&m).Error; err != nil {
			t.Fatalf("create menu %s: %v", name, err)
		}
		menuIDs = append(menuIDs, m.ID)
	}

	// 两个角色都挂了菜单 A；一个角色挂 A 和 B → role_count 去重后应为 区别2
	roleA := models.Role{Name: "引用角色A", Code: "ref_role_a"}
	roleB := models.Role{Name: "引用角色B", Code: "ref_role_b"}
	for _, r := range []*models.Role{&roleA, &roleB} {
		if err := db.Create(r).Error; err != nil {
			t.Fatalf("create role: %v", err)
		}
	}
	pairs := []models.AuthRoleMenu{
		{RoleID: roleA.ID, MenuID: menuIDs[0]},
		{RoleID: roleA.ID, MenuID: menuIDs[1]},
		{RoleID: roleB.ID, MenuID: menuIDs[0]},
	}
	for i := range pairs {
		if err := db.Create(&pairs[i]).Error; err != nil {
			t.Fatalf("create role menu: %v", err)
		}
	}

	// 路由清单登记 2 条
	for _, pattern := range []string{"/api/v1/smoke/a", "/api/v1/smoke/b"} {
		if err := db.Create(&models.RoutePermission{
			HTTPMethod: "GET", RoutePattern: pattern,
			PermissionCode: code, ModuleID: "smoke",
		}).Error; err != nil {
			t.Fatalf("create route perm: %v", err)
		}
	}

	list, err := svc.ListPermissions("smoke", "ref")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("len = %d, want 1", len(list))
	}
	got := list[0]
	if got.Code != code {
		t.Fatalf("code = %q", got.Code)
	}
	if got.MenuCount != 3 {
		t.Errorf("menu_count = %d, want 3", got.MenuCount)
	}
	if got.RoleCount != 2 {
		t.Errorf("role_count = %d, want 2（同一角色多菜单应去重）", got.RoleCount)
	}
	if got.RouteCount != 2 {
		t.Errorf("route_count = %d, want 2", got.RouteCount)
	}
	if len(got.MenuNames) != 3 {
		t.Errorf("menu_names = %v, want 3", got.MenuNames)
	}
}

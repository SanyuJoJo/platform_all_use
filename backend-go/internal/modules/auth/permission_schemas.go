package auth

// PermissionOut 权限响应对象。
type PermissionOut struct {
	ID        uint   `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	ModuleID  string `json:"module_id"`
	Resource  string `json:"resource"`
	Action    string `json:"action"`
	CreatedAt string `json:"created_at"`

	// MenuCount 引用该权限码的菜单数（platform_menu.perms）。
	//
	// 这是鉴权的真正来源：LoadUserPermissions 按菜单 perms 汇总。
	// MenuCount == 0 表示该权限码没有任何菜单可勾选，普通角色永远拿不到。
	MenuCount int64 `json:"menu_count"`
	// MenuNames 引用该权限码的菜单名预览��最多 5 个），便于定位。
	MenuNames []string `json:"menu_names"`
	// RoleCount 通过菜单间接拥有该权限的角色数。
	RoleCount int64 `json:"role_count"`
	// RouteCount 路由清单（platform_route_permission）中登记该码的条目数。
	RouteCount int64 `json:"route_count"`
}

// PermissionConsistencyReport 权限一致性报告。
//
// 三方来源：
//   - dictionary：auth_permission（权限字典）
//   - menu      ：platform_menu.perms（可勾选，实际鉴权来源）
//   - route     ：platform_route_permission.permission_code（接口清单）
type PermissionConsistencyReport struct {
	DictionaryCount        int64                `json:"dictionary_count"`
	MenuCount              int64                `json:"menu_count"`
	RouteCount             int64                `json:"route_count"`
	OrphanInRoute          []PermissionIssueOut `json:"orphan_in_route"`
	OrphanInMenu           []PermissionIssueOut `json:"orphan_in_menu"`
	OrphanInDictionary     []PermissionIssueOut `json:"orphan_in_dictionary"`
	UnreferencedInDict     []PermissionIssueOut `json:"unreferenced_in_dictionary"`
	RouteWithoutPermission []PermissionIssueOut `json:"route_without_permission"`
	Healthy                bool                 `json:"healthy"`
}

// PermissionIssueOut 一致性报告中的单条问题。
type PermissionIssueOut struct {
	Code  string `json:"code"`
	Hint  string `json:"hint"`
	Extra string `json:"extra,omitempty"`
}

// PermissionRegisterItem 权限注册项（内部调用）。
type PermissionRegisterItem struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Resource string `json:"resource"`
	Action   string `json:"action"`
}

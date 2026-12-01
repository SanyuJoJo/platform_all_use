package auth

// CreateRoleRequest 新增角色请求。
type CreateRoleRequest struct {
	Name        string `json:"name" binding:"required,min=1,max=50"`
	Code        string `json:"code" binding:"required,min=2,max=50"`
	Description string `json:"description" binding:"max=255"`
	MenuIDs     []uint `json:"menuIds"`
}

// UpdateRoleRequest 修改角色请求。
//
// menuIds 语义：
//   - 字段缺失 / null → 不更新菜单（保留原有）
//   - []              → 清空所有菜单
//   - [1,2]           → 全量替换
type UpdateRoleRequest struct {
	Name        string  `json:"name" binding:"required,min=1,max=50"`
	Description string  `json:"description" binding:"max=255"`
	MenuIDs     *[]uint `json:"menuIds"`
}

// RoleListItem 角色列表项。
type RoleListItem struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	Description string `json:"description"`
	IsSystem    bool   `json:"is_system"`
	MenuCount   int64  `json:"menuCount"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// RoleDetail 角色详情。
type RoleDetail struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	Description string `json:"description"`
	IsSystem    bool   `json:"is_system"`
	MenuIDs     []uint `json:"menuIds"`
	// UserCount 该角色下已关联的用户数；>0 时 DeleteRole 会拒绝删除。
	// 前端据此在删除前提示影响面，避免“点了删除才知道删不掉”。
	UserCount int64 `json:"userCount"`
	// Usernames 受影响用户名的预览（最多 20 个），仅供确认弹窗展示。
	Usernames []string `json:"usernames"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
}

// RoleListData 角色列表响应数据。
type RoleListData struct {
	Items    []RoleListItem `json:"items"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
	Pages    int            `json:"pages"`
}

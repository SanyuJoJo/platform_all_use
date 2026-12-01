package auth

import (
	"sort"
	"strings"

	"backend-go/internal/exception"
	"backend-go/internal/models"
)

// menuNamePreviewLimit 引用菜单名预览上限。
const menuNamePreviewLimit = 5

// enrichPermissionRefs 批量填充权限的引用信息（菜单 / 角色 / 路由清单）。
//
// 权限总量在百级，这里一次性把三张关联表读进内存做 map 聚合，
// 不按权限逐条查库，避免 N+1。
func (s *Service) enrichPermissionRefs(perms []*PermissionOut) error {
	if len(perms) == 0 {
		return nil
	}

	codes := make([]string, 0, len(perms))
	for _, p := range perms {
		codes = append(codes, p.Code)
	}

	// ---- 菜单引用：platform_menu.perms ----
	var menus []models.Menu
	if err := s.db.Select("id, menu_name, perms").
		Where("perms IN ?", codes).
		Find(&menus).Error; err != nil {
		return exception.New(exception.CodeInternalError, "查询菜单引用失败："+err.Error(), 500, nil)
	}

	menuByCode := make(map[string][]models.Menu, len(menus))
	menuIDs := make([]uint, 0, len(menus))
	for _, m := range menus {
		if m.Perms == "" {
			continue
		}
		menuByCode[m.Perms] = append(menuByCode[m.Perms], m)
		menuIDs = append(menuIDs, m.ID)
	}

	// ---- 角色引用：auth_role_menu → 菜单 perms ----
	roleByMenu := make(map[uint][]uint, len(menuIDs))
	if len(menuIDs) > 0 {
		var rms []models.AuthRoleMenu
		if err := s.db.Where("menu_id IN ?", menuIDs).Find(&rms).Error; err != nil {
			return exception.New(exception.CodeInternalError, "查询角色菜单引用失败："+err.Error(), 500, nil)
		}
		for _, rm := range rms {
			roleByMenu[rm.MenuID] = append(roleByMenu[rm.MenuID], rm.RoleID)
		}
	}

	// ---- 路由清单引用 ----
	var routes []models.RoutePermission
	if err := s.db.Select("permission_code").
		Where("permission_code IN ?", codes).
		Find(&routes).Error; err != nil {
		return exception.New(exception.CodeInternalError, "查询路由清单失败："+err.Error(), 500, nil)
	}
	routeByCode := make(map[string]int64, len(routes))
	for _, r := range routes {
		routeByCode[r.PermissionCode]++
	}

	for _, p := range perms {
		ms := menuByCode[p.Code]
		p.MenuCount = int64(len(ms))
		names := make([]string, 0, menuNamePreviewLimit)
		for _, m := range ms {
			if len(names) >= menuNamePreviewLimit {
				break
			}
			names = append(names, m.MenuName)
		}
		sort.Strings(names)
		p.MenuNames = names

		roleSet := make(map[uint]struct{})
		for _, m := range ms {
			for _, rid := range roleByMenu[m.ID] {
				roleSet[rid] = struct{}{}
			}
		}
		p.RoleCount = int64(len(roleSet))
		p.RouteCount = routeByCode[p.Code]
	}
	return nil
}

// PermissionConsistencyReport 生成权限三方一致性报告。
//
// 问题分级：
//   - OrphanInRoute      ：路由清单登记了、但没有任何菜单 → 普通角色永远 403（严重）
//   - OrphanInMenu       ：菜单声明了、但字典里没有 → 权限页看不到，难以解释（中）
//   - OrphanInDictionary ：字典里有、但菜单和路由都没有 → 僵尸权限码（低）
//   - RouteWithoutPermission：路由清单里的码在字典中不存在（与上条部分重叠，单独列便于核对）
func (s *Service) PermissionConsistencyReport() (*PermissionConsistencyReport, error) {
	dictCodes, err := s.allCodes(models.Permission{}, "code")
	if err != nil {
		return nil, err
	}
	menuCodes, err := s.allCodes(models.Menu{}, "perms")
	if err != nil {
		return nil, err
	}
	routeCodes, err := s.allCodes(models.RoutePermission{}, "permission_code")
	if err != nil {
		return nil, err
	}

	report := &PermissionConsistencyReport{
		DictionaryCount: int64(len(dictCodes)),
		MenuCount:       int64(len(menuCodes)),
		RouteCount:      int64(len(routeCodes)),
	}

	for code := range routeCodes {
		if _, ok := menuCodes[code]; !ok {
			report.OrphanInRoute = append(report.OrphanInRoute, PermissionIssueOut{
				Code: code,
				Hint: "路由清单已登记，但没有菜单引用：普通角色无法勾选，接口对其恒为 403",
			})
		}
		if _, ok := dictCodes[code]; !ok {
			report.RouteWithoutPermission = append(report.RouteWithoutPermission, PermissionIssueOut{
				Code: code,
				Hint: "路由清单中的权限码不在权限字典内",
			})
		}
	}

	for code := range menuCodes {
		if _, ok := dictCodes[code]; !ok {
			report.OrphanInMenu = append(report.OrphanInMenu, PermissionIssueOut{
				Code: code,
				Hint: "菜单声明了该权限码，但权限字典中没有对应记录",
			})
		}
	}

	for code := range dictCodes {
		_, inMenu := menuCodes[code]
		_, inRoute := routeCodes[code]
		if !inMenu && !inRoute {
			report.UnreferencedInDict = append(report.UnreferencedInDict, PermissionIssueOut{
				Code: code,
				Hint: "字典中存在，但菜单与路由清单均未引用（可能已废弃）",
			})
		} else if !inMenu {
			report.OrphanInDictionary = append(report.OrphanInDictionary, PermissionIssueOut{
				Code: code,
				Hint: "仅路由清单引用，没有可勾选菜单",
			})
		}
	}

	sortIssues := func(list []PermissionIssueOut) {
		sort.Slice(list, func(i, j int) bool { return list[i].Code < list[j].Code })
	}
	sortIssues(report.OrphanInRoute)
	sortIssues(report.OrphanInMenu)
	sortIssues(report.OrphanInDictionary)
	sortIssues(report.UnreferencedInDict)
	sortIssues(report.RouteWithoutPermission)

	report.Healthy = len(report.OrphanInRoute) == 0 &&
		len(report.OrphanInMenu) == 0 &&
		len(report.RouteWithoutPermission) == 0

	// 空切片会序列化成 null，前端做 .length / .map 会炸；
	// 统一归一为 []，保证响应结构稳定。
	normalize := func(list *[]PermissionIssueOut) {
		if *list == nil {
			*list = []PermissionIssueOut{}
		}
	}
	normalize(&report.OrphanInRoute)
	normalize(&report.OrphanInMenu)
	normalize(&report.OrphanInDictionary)
	normalize(&report.UnreferencedInDict)
	normalize(&report.RouteWithoutPermission)

	return report, nil
}

// allCodes 取出某列的全部非空、去重值。
func (s *Service) allCodes(model interface{}, column string) (map[string]struct{}, error) {
	var values []string
	if err := s.db.Model(model).
		Where(column+" IS NOT NULL AND "+column+" <> ''").
		Distinct().
		Pluck(column, &values).Error; err != nil {
		return nil, exception.New(
			exception.CodeInternalError, "查询权限码失败："+err.Error(), 500, nil,
		)
	}
	out := make(map[string]struct{}, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		out[v] = struct{}{}
	}
	return out, nil
}

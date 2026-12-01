import request from '@/utils/request';
import type { Permission } from '@/types';

/** 权限条目（含引用统计，与后端 auth.PermissionOut 对齐）。 */
export interface PermissionRef extends Permission {
  /** 引用该权限码的菜单数（platform_menu.perms）——实际鉴权来源 */
  menu_count: number;
  /** 引用该权限码的菜单名预览（最多 5 个） */
  menu_names: string[];
  /** 通过菜单间接拥有该权限的角色数 */
  role_count: number;
  /** 路由清单（platform_route_permission）登记该码的条目数 */
  route_count: number;
}

export interface PermissionIssue {
  code: string;
  hint: string;
  extra?: string;
}

/** 三方一致性报告：字典 / 菜单 / 路由清单。 */
export interface PermissionConsistencyReport {
  dictionary_count: number;
  menu_count: number;
  route_count: number;
  /// 路由清单有、菜单没有：普通角色无法勾选，接口对其恒 403（严重）
  orphan_in_route: PermissionIssue[];
  /// 菜单声明、字典没有
  orphan_in_menu: PermissionIssue[];
  /// 字典有、仅路由有，没有可勾选菜单
  orphan_in_dictionary: PermissionIssue[];
  /// 字典有、菜单和路由都没有（僵尸权限码）
  unreferenced_in_dictionary: PermissionIssue[];
  /// 路由清单里的码不在字典中
  route_without_permission: PermissionIssue[];
  healthy: boolean;
}

export const permissionApi = {
  getList(params?: { module_id?: string; resource?: string }) {
    return request.get<PermissionRef[]>('/auth/permissions', { params });
  },
  getByModule(moduleId: string) {
    return request.get<PermissionRef[]>(`/auth/permissions/modules/${moduleId}`);
  },
  /** 三方一致性检查（只读） */
  consistency() {
    return request.get<PermissionConsistencyReport>('/auth/permissions/consistency');
  },
};

/**
 * 系统管理各页的状态列文案统一。
 *
 * 背景：同一套后台里存在三种“状态”语义，且数值方向不同，
 * 很容易在排查线上问题或新增页面时写反：
 *
 *   - 用户（auth_user.status）  ：1 = 启用，0 = 禁用
 *   - 菜单（platform_menu.status）：0 = 正常，1 = 停用
 *   - 路由清单（platform_route_permission.status）：0 = 启用，1 = 停用
 *
 * 这里集中用语义枚举描述，调用方只传枚举名，不直接写 0/1，
 * 从机制上避免“数值方向靠记忆”的错误。
 */

export type StatusSemantic = 'user' | 'menu' | 'route';

export interface StatusView {
  /** 展示文案 */
  text: string;
  /** tdesign tag theme */
  theme: 'success' | 'danger' | 'warning' | 'default';
  /** 是否处于“可用/正常”态 */
  productive: boolean;
}

/** 用户 status：1 = 启用，其余 = 禁用 */
export function userStatusView(status: number | null | undefined): StatusView {
  return status === 1
    ? { text: '启用', theme: 'success', productive: true }
    : { text: '禁用', theme: 'danger', productive: false };
}

/** 菜单 status：0 = 正常，1 = 停用 */
export function menuStatusView(status: number | null | undefined): StatusView {
  return Number(status) === 0
    ? { text: '正常', theme: 'success', productive: true }
    : { text: '停用', theme: 'default', productive: false };
}

/** 路由清单 status：0 = 启用，1 = 停用 */
export function routeStatusView(status: number | null | undefined): StatusView {
  return Number(status) === 0
    ? { text: '启用', theme: 'success', productive: true }
    : { text: '停用', theme: 'default', productive: false };
}

/** 状态筛选下拉项（用户页用，保持原有“全部/启用/禁用”语义）。 */
export const USER_STATUS_OPTIONS = [
  { label: '全部', value: -1 },
  { label: '启用', value: 1 },
  { label: '禁用', value: 0 },
];

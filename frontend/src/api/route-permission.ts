import request from '@/utils/request';

/**
 * 路由权限清单项（与后端 models.RoutePermission 对齐）。
 *
 * 注意：这是**清单**而非运行时放行规则。
 * 实际鉴权由各 Handler 注册路由时的 RequirePermission 完成，
 * 本页面用于核对“代码校验了什么”与“清单登记了什么”是否一致。
 */
export interface RoutePermission {
  id: number;
  httpMethod: string;
  routePattern: string;
  permissionCode: string;
  moduleId: string;
  /** 0=启用，1=停用 */
  status: number;
  description: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface RoutePermissionForm {
  httpMethod: string;
  routePattern: string;
  permissionCode: string;
  moduleId: string;
  description: string;
}

export const routePermApi = {
  list(params?: { moduleId?: string }) {
    return request.get<RoutePermission[]>('/route-permissions', { params });
  },
  create(data: RoutePermissionForm) {
    return request.post<RoutePermission>('/route-permissions', data);
  },
  update(id: number, data: RoutePermissionForm, status?: number) {
    return request.put<RoutePermission>(`/route-permissions/${id}`, data, {
      params: status === undefined ? undefined : { status },
    });
  },
  remove(id: number) {
    return request.delete(`/route-permissions/${id}`);
  },
};

import request from '@/utils/request';
import type { SystemLog, SystemLogQuery } from '@/types';

/** 应用系统日志（WARN/ERROR 入库）。 */
export const systemLogApi = {
  list(params: SystemLogQuery) {
    return request.get<{
      items: SystemLog[];
      total: number;
      page: number;
      page_size: number;
    }>('/system-logs', { params });
  },

  modules() {
    return request.get<string[]>('/system-logs/modules');
  },

  get(id: number) {
    return request.get<SystemLog>(`/system-logs/${id}`);
  },
};

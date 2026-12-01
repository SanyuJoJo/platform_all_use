/** 应用系统日志（platform_system_log）。 */
export interface SystemLog {
  id: number;
  level: 'info' | 'warn' | 'error';
  module: string;
  message: string;
  request_id: string;
  user_id: number | null;
  method: string;
  path: string;
  client_ip: string;
  status: number;
  error: string;
  detail: string;
  created_at: string;
}

export interface SystemLogQuery {
  page?: number;
  page_size?: number;
  level?: string;
  module?: string;
  keyword?: string;
  request_id?: string;
  start_time?: string;
  end_time?: string;
}

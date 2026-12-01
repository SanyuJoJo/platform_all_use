import request from '@/utils/request';
import type {
  AvailableCertsResp,
  BatchReq,
  BatchResp,
  DomainsResp,
  PlatformSSLProxy,
  PortCheckReq,
  PortCheckResult,
  ProxyCreateReq,
  ProxyListQuery,
  ProxyListItem,
  ProxyLogFile,
  ProxyLogKind,
  ProxyLogQuery,
  ProxyLogResult,
  ProxyProtocol,
  ProxyUpdateReq,
} from '@/types';

export const proxyApi = {
  list(params: ProxyListQuery) {
    return request.get<{
      items: ProxyListItem[];
      total: number;
      page: number;
      size: number;
    }>('/ssl-proxies', { params });
  },

  create(req: ProxyCreateReq) {
    return request.post<PlatformSSLProxy>('/ssl-proxies', req);
  },

  get(serviceId: string) {
    return request.get<PlatformSSLProxy>(`/ssl-proxies/${serviceId}`);
  },

  update(serviceId: string, req: ProxyUpdateReq) {
    return request.put<PlatformSSLProxy>(`/ssl-proxies/${serviceId}`, req);
  },

  remove(serviceId: string) {
    return request.delete<{ service_id: string }>(`/ssl-proxies/${serviceId}`);
  },

  start(serviceId: string) {
    return request.post<{ service_id: string; status: string }>(
      `/ssl-proxies/${serviceId}/start`,
    );
  },

  stop(serviceId: string) {
    return request.post<{ service_id: string; status: string }>(
      `/ssl-proxies/${serviceId}/stop`,
    );
  },

  restart(serviceId: string) {
    return request.post<{ service_id: string; status: string }>(
      `/ssl-proxies/${serviceId}/restart`,
    );
  },

  checkPort(req: PortCheckReq) {
    return request.post<PortCheckResult>('/ssl-proxies/check-port', req);
  },

  listAvailableCerts(params: {
    purpose: 'sign' | 'enc';
    protocol: ProxyProtocol;
  }) {
    return request.get<AvailableCertsResp>('/ssl-proxies/available-certs', {
      params,
    });
  },

  listCADomains() {
    return request.get<DomainsResp | { data?: { domains?: string[] } }>(
      '/cas/domains',
    );
  },

  getConfig(serviceId: string) {
    return request.get<{ kv: string; nginx: string }>(
      `/ssl-proxies/${serviceId}/config`,
    );
  },

  /**
   * 读取代理日志尾部。
   *
   * 支持 kind / keyword / level / tail，过滤在后端做：
   * 前端拿到的已经是"要显示的那一屏"，不需要再全量拉取。
   */
  getLogs(serviceId: string, params: ProxyLogQuery = {}) {
    return request.get<ProxyLogResult>(`/ssl-proxies/${serviceId}/logs`, {
      params: { kind: 'error', tail: 200, ...params },
    });
  },

  /** 列出有日志的服务（不区分服务是否存在，仅看文件）。 */
  getLogSources() {
    return request.get<{ root: string; files: ProxyLogFile[] }>(
      '/ssl-proxies/logs/sources',
    );
  },

  /**
   * 日志下载 / 实时跟随的 URL。
   *
   * 不直接用 <a href>：接口需要 Authorization 头，
   * 由调用方 fetch 后转 blob（下载）或用 EventSource 替代方案（SSE）。
   */
  getLogUrl(
    serviceId: string,
    kind: ProxyLogKind,
    action: 'download' | 'stream',
  ) {
    const base = import.meta.env.VITE_API_BASE_URL || '';
    return `${base}/api/v1/ssl-proxies/${serviceId}/logs/${action}?kind=${kind}`;
  },

  batchStart(req: BatchReq) {
    return request.post<BatchResp>('/ssl-proxies/batch/start', req);
  },

  batchStop(req: BatchReq) {
    return request.post<BatchResp>('/ssl-proxies/batch/stop', req);
  },
};

export default proxyApi;
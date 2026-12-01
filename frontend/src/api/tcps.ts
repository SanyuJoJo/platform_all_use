import request from '@/utils/request';
import type {
  ProxyLogFile,
  ProxyLogKind,
  ProxyLogQuery,
  ProxyLogResult,
  TcpsAvailableCertsResp,
  TcpsBatchReq,
  TcpsBatchResp,
  TcpsCreateReq,
  TcpsDomainsResp,
  TcpsListQuery,
  TcpsListItem,
  TcpsPortCheckReq,
  TcpsPortCheckResult,
  TcpsProxy,
  TcpsUpdateReq,
} from '@/types';

const BASE = '/tcps-proxies';

export const tcpsApi = {
  list(params: TcpsListQuery) {
    return request.get<{
      items: TcpsListItem[];
      total: number;
      page: number;
      size: number;
    }>(BASE, { params });
  },
  create(req: TcpsCreateReq) {
    return request.post<TcpsProxy>(BASE, req);
  },
  get(serviceId: string) {
    return request.get<TcpsProxy>(`${BASE}/${serviceId}`);
  },
  update(serviceId: string, req: TcpsUpdateReq) {
    return request.put<TcpsProxy>(`${BASE}/${serviceId}`, req);
  },
  remove(serviceId: string) {
    return request.delete<{ service_id: string }>(`${BASE}/${serviceId}`);
  },
  start(serviceId: string) {
    return request.post<{ service_id: string; status: string }>(
      `${BASE}/${serviceId}/start`,
    );
  },
  stop(serviceId: string) {
    return request.post<{ service_id: string; status: string }>(
      `${BASE}/${serviceId}/stop`,
    );
  },
  restart(serviceId: string) {
    return request.post<{ service_id: string; status: string }>(
      `${BASE}/${serviceId}/restart`,
    );
  },
  checkPort(req: TcpsPortCheckReq) {
    return request.post<TcpsPortCheckResult>(`${BASE}/check-port`, req);
  },
  listAvailableCerts(params: {
    purpose: 'sign' | 'enc';
    protocol: 'tls' | 'gmssl' | 'pqc';
  }) {
    return request.get<TcpsAvailableCertsResp>(`${BASE}/available-certs`, {
      params,
    });
  },
  listCADomains() {
    return request.get<TcpsDomainsResp | { data?: { domains?: string[] } }>(
      '/cas/domains',
    );
  },
  getConfig(serviceId: string) {
    return request.get<{ kv: string; nginx: string }>(
      `${BASE}/${serviceId}/config`,
    );
  },
  /** 读取 TCP 代理日志尾部（kind/keyword/level/tail 与 SSL 侧一致）。 */
  getLogs(serviceId: string, params: ProxyLogQuery = {}) {
    return request.get<ProxyLogResult>(`${BASE}/${serviceId}/logs`, {
      params: { kind: 'error', tail: 200, ...params },
    });
  },

  /** 列出有日志的服务。 */
  getLogSources() {
    return request.get<{ root: string; files: ProxyLogFile[] }>(
      `${BASE}/logs/sources`,
    );
  },

  /** 日志下载 / 实时跟随 URL（需要带 Authorization，由调用方 fetch）。 */
  getLogUrl(
    serviceId: string,
    kind: ProxyLogKind,
    action: 'download' | 'stream',
  ) {
    const base = import.meta.env.VITE_API_BASE_URL || '';
    return `${base}/api/v1${BASE}/${serviceId}/logs/${action}?kind=${kind}`;
  },
  batchStart(req: TcpsBatchReq) {
    return request.post<TcpsBatchResp>(`${BASE}/batch/start`, req);
  },
  batchStop(req: TcpsBatchReq) {
    return request.post<TcpsBatchResp>(`${BASE}/batch/stop`, req);
  },
};

export default tcpsApi;
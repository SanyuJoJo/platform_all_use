import request from '@/utils/request';
import type {
  IssueLicenseReq,
  IssueLicenseResult,
  IssuedLicense,
  LicenseCRLResult,
  LicenseQuotasReq,
} from '@/types';

/**
 * License 签发中心（产品内置服务端）。
 *
 * 与 `licenseApi` 的区别：
 *   - licenseApi   是"客户端"：查看本机授权、导入 .lic、在线激活；
 *   - licenseCenter 是"服务端"：签发/续期/吊销/换绑/调配额。
 */
export const licenseCenterApi = {
  list(params: { page?: number; page_size?: number; keyword?: string } = {}) {
    return request.get<{
      items: IssuedLicense[];
      total: number;
      page: number;
      page_size: number;
    }>('/license-center', { params });
  },

  get(key: string) {
    return request.get<IssuedLicense>(`/license-center/${key}`);
  },

  issue(req: IssueLicenseReq) {
    return request.post<IssueLicenseResult>('/license-center', req);
  },

  renew(key: string, req: { expires_at: string; grace_days?: number }) {
    return request.post<IssueLicenseResult>(`/license-center/${key}/renew`, req);
  },

  rebind(key: string, machineCode: string, installPub?: string, installID?: string, fpVersion?: number) {
    return request.post<IssueLicenseResult>(
      `/license-center/${key}/rebind`,
      {
        machine_code: machineCode,
        install_pub: installPub,
        install_id: installID,
        machine_fp_version: fpVersion,
      },
    );
  },

  revoke(key: string, reason: string) {
    return request.post<null>(`/license-center/${key}/revoke`, { reason });
  },

  delete(key: string) {
    return request.delete<null>(`/license-center/${key}`);
  },

  setQuotas(key: string, req: LicenseQuotasReq) {
    return request.put<IssueLicenseResult>(
      `/license-center/${key}/quotas`,
      req,
    );
  },

  generateCRL() {
    return request.post<LicenseCRLResult>('/license-center/crl/generate');
  },

  currentCRL() {
    return request.get<LicenseCRLResult>('/license-center/crl/current');
  },
};

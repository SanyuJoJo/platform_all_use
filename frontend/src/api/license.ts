import request from '@/utils/request';
import type { LicenseStatus, ModuleAuthStatus } from '@/types';

export const licenseApi = {
  /** 本机申请文件（交给签发端绑定机器）。content 为可读文本。 */
  getMachineRequest() {
    return request.get<{
      content: string;
      filename: string;
      format?: string;
      machine_code: string;
      fp_version?: number;
      install_id?: string;
      recipient?: string;
      hostname: string;
    }>('/license/machine-request');
  },

  /** 本机机器码（签发时用于绑定）。 */
  getMachineCode() {
    return request.get<{ machine_code: string }>('/license/machine-code');
  },

  /** 解析申请串：返回机器码与完整性状态（服务端 HMAC 校验）。 */
  parseRequest(requestString: string) {
    return request.post<{
      format?: string;
      machine_code: string;
      fp_version?: number;
      install_pub?: string;
      install_id?: string;
      hostname: string;
      platform?: string;
      integrity_ok: boolean;
      signature_ok?: boolean;
    }>('/license/parse-request', { request_string: requestString });
  },

  getStatus() {
    return request.get<LicenseStatus>('/license/status');
  },
  importLicenseFile(file: File) {
    const formData = new FormData();
    formData.append('license_file', file);
    return request.post<unknown>('/license/import', formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
    });
  },
  /** 粘贴 License 文本导入（签发端返回的可读 .lic/.plic 内容）。 */
  importLicenseText(licenseText: string) {
    return request.post<unknown>('/license/import', {
      license_text: licenseText,
    });
  },
  getModulesAuth() {
    return request.get<ModuleAuthStatus[]>('/license/modules');
  },
};
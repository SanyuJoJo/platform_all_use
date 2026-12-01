import request from '@/utils/request';
import type { LicenseStatus, ModuleAuthStatus } from '@/types';

export const licenseApi = {
  /** 本机申请文件（交给签发端绑定机器）。content 为可读文本。 */
  getMachineRequest() {
    return request.get<{
      content: string;
      filename: string;
      machine_code: string;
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
      machine_code: string;
      hostname: string;
      integrity_ok: boolean;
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
  importLicenseCode(activationCode: string) {
    return request.post<unknown>('/license/import', {
      activation_code: activationCode,
    });
  },
  /** 粘贴 License 文本导入（签发端返回的可读 .lic 内容）。 */
  importLicenseText(licenseText: string) {
    return request.post<unknown>('/license/import', {
      license_text: licenseText,
    });
  },
  activate(activationCode: string, machineCode: string) {
    return request.post<unknown>('/license/activate', {
      activation_code: activationCode,
      machine_code: machineCode,
    });
  },
  getModulesAuth() {
    return request.get<ModuleAuthStatus[]>('/license/modules');
  },
};
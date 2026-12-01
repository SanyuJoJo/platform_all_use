/* ============================================================================
 * License 类型
 * ==========================================================================*/

export interface LicenseStatus {
  is_valid: boolean;
  license_type: string;
  expires_at: string | null;
  days_remaining: number | null;
  max_users: number | null;
  current_users: number | null;
  authorized_modules: string[];
  is_expired: boolean;
  is_expiring_soon: boolean;
}

export interface ModuleAuthStatus {
  module_id: string;
  module_name: string;
  is_authorized: boolean;
  expires_at: string | null;
}

/** 已签发 License 存根（签发中心）。 */
export interface IssuedLicense {
  id: number;
  license_key: string;
  customer: string;
  license_type: string;
  machine_code: string;
  issued_at: string;
  not_before: string;
  expires_at: string;
  grace_days: number;
  max_services: number;
  service_quotas: Record<string, number> | null;
  max_users: number;
  modules: string[] | null;
  issuer: string;
  revoked: boolean;
  revoked_at?: string | null;
  revoke_reason: string;
  last_signature: string;
  created_at: string;
  updated_at: string;
}

/** 签发请求。 */
export interface IssueLicenseReq {
  customer?: string;
  license_type: string;
  machine_code?: string;
  not_before?: string | null;
  expires_at: string;
  grace_days?: number;
  max_services?: number;
  service_quotas?: Record<string, number>;
  max_users?: number;
  authorized_modules?: string[];
  issuer?: string;
  license_key?: string;
}

/** 签发结果：content 即 .lic 文件内容。 */
export interface IssueLicenseResult {
  license_key: string;
  content: string;
  activation_code?: string;
  record: IssuedLicense;
}

/** 调整配额请求。 */
export interface LicenseQuotasReq {
  service_quotas?: Record<string, number>;
  max_services?: number;
  max_users?: number;
}

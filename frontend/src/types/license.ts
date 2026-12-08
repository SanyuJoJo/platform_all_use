/* ============================================================================
 * License 类型
 * ==========================================================================*/

export interface LicenseStatus {
  is_valid: boolean;
  state: string;
  license_type: string;
  expires_at: string | null;
  days_remaining: number | null;
  max_users: number | null;
  current_users: number | null;
  authorized_modules: string[];
  service_quotas?: Record<string, number>;
  features?: Record<string, boolean>;
  limits?: Record<string, number>;
  is_expired: boolean;
  is_expiring_soon: boolean;
  is_in_grace: boolean;
  machine_matched: boolean;
  clock_source: string;
  clock_watermark?: string;
  clock_anomaly?: string;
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
  license_id?: string;
  license_key: string;
  nonce?: string;
  customer: string;
  license_type: string;
  machine_code: string;
  machine_fp_version?: number;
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
  format_version?: number;
  activation_count?: number;
  created_at: string;
  updated_at: string;
}

/** 签发请求。 */
export interface IssueLicenseReq {
  customer?: string;
  license_type: string;
  machine_code?: string;
  machine_fp_version?: number;
  install_pub?: string;
  install_id?: string;
  not_before?: string | null;
  expires_at: string;
  grace_days?: number;
  max_services?: number;
  service_quotas?: Record<string, number>;
  max_users?: number;
  authorized_modules?: string[];
  features?: Record<string, boolean>;
  limits?: Record<string, number>;
  issuer?: string;
  license_key?: string;
}

/** 签发结果：content 即 .lic 文件内容。 */
export interface IssueLicenseResult {
  license_key: string;
  format?: string;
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

/** CRL 条目（服务端吊销列表）。 */
export interface LicenseCRLEntry {
  license_id: string;
  license_key: string;
  revoked_at: string;
  reason: string;
}

export interface LicenseCRLDocument {
  schema: string;
  version: number;
  kid: string;
  generated_at: string;
  next_update: string;
  entries: LicenseCRLEntry[];
}

export interface LicenseCRLResult {
  document: LicenseCRLDocument;
  signature: string;
}

export interface LicenseHealthAlert {
  severity: 'info' | 'warning' | 'critical' | string;
  code: string;
  message: string;
}

export interface LicenseHealth {
  state: string;
  is_valid: boolean;
  days_remaining: number;
  clock: {
    effective_now: string;
    source: string;
    watermark: string;
    anomaly?: { type: string } | null;
  };
  crl: {
    version: number;
    entries: number;
    stale: boolean;
  };
  quotas: Array<{
    dimension: string;
    used: number;
    limit: number;
    unlimited: boolean;
    percent: number;
  }>;
  alerts: LicenseHealthAlert[];
  audit_24h: Array<{ event: string; result: string; count: number }>;
}

package models

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"gorm.io/gorm"
)

// StringArray 字符串数组，序列化为 JSON 存储。
//
// 对应 Python SQLAlchemy 的 JSON 字段（authorized_modules）。
// 支持 nil → SQL NULL，非 nil → JSON 数组字符串。
type StringArray []string

// Value 实现 driver.Valuer。
func (a StringArray) Value() (driver.Value, error) {
	if a == nil {
		return nil, nil
	}
	return json.Marshal(a)
}

// Scan 实现 sql.Scanner。
func (a *StringArray) Scan(value interface{}) error {
	if value == nil {
		*a = nil
		return nil
	}
	var bytes []byte
	switch v := value.(type) {
	case []byte:
		bytes = v
	case string:
		bytes = []byte(v)
	default:
		return nil
	}
	if len(bytes) == 0 {
		*a = nil
		return nil
	}
	return json.Unmarshal(bytes, a)
}

// IntMap 整数 map，序列化为 JSON 存储（服务配额）。
//
// 对应 v2 License payload 的 service_quotas：
//
//	{"ssl_proxy": 5, "tcps_proxy": 2}
//
// 未出现的键表示"该服务未授权"，与"授权 0 个"语义不同。
type IntMap map[string]int

// Value 实现 driver.Valuer。
func (m IntMap) Value() (driver.Value, error) {
	if m == nil {
		return nil, nil
	}
	return json.Marshal(m)
}

// Scan 实现 sql.Scanner。
func (m *IntMap) Scan(value interface{}) error {
	if value == nil {
		*m = nil
		return nil
	}
	var bytes []byte
	switch v := value.(type) {
	case []byte:
		bytes = v
	case string:
		bytes = []byte(v)
	default:
		return nil
	}
	if len(bytes) == 0 {
		*m = nil
		return nil
	}
	return json.Unmarshal(bytes, m)
}

// BoolMap 布尔 map，序列化为 JSON 存储（功能开关）。
type BoolMap map[string]bool

// Value 实现 driver.Valuer。
func (m BoolMap) Value() (driver.Value, error) {
	if m == nil {
		return nil, nil
	}
	return json.Marshal(m)
}

// Scan 实现 sql.Scanner。
func (m *BoolMap) Scan(value interface{}) error {
	if value == nil {
		*m = nil
		return nil
	}
	var bytes []byte
	switch v := value.(type) {
	case []byte:
		bytes = v
	case string:
		bytes = []byte(v)
	default:
		return nil
	}
	if len(bytes) == 0 {
		*m = nil
		return nil
	}
	return json.Unmarshal(bytes, m)
}

// License License 表（license_license）。
//
// 字段说明：
//   - v1 字段（license_key / max_users / authorized_modules ...）沿用；
//   - v2 新增字段（service_quotas / not_before / grace_days / max_services）
//     用于服务数量与生效时间管控，来源于 SM2 签名的 v2 payload。
//
// 部分唯一索引 uq_license_license_active（WHERE is_active = 1）由 goose
// 迁移脚本创建；GORM AutoMigrate 不支持带 WHERE 子句的唯一索引。
type License struct {
	ID                uint        `gorm:"primaryKey;autoIncrement" json:"id"`
	LicenseKey        string      `gorm:"size:255;not null;uniqueIndex:ix_license_license_license_key" json:"license_key"`
	LicenseType       string      `gorm:"size:50;not null" json:"license_type"`
	MaxUsers          *int        `json:"max_users"`
	AuthorizedModules StringArray `gorm:"type:json" json:"authorized_modules"`
	MachineCode       *string     `gorm:"size:255" json:"machine_code"`
	MachineFPVersion  int         `gorm:"not null;default:1" json:"machine_fp_version"`
	IssuedAt          time.Time   `gorm:"not null" json:"issued_at"`
	ExpiresAt         time.Time   `gorm:"not null;index:ix_license_license_expires_at" json:"expires_at"`
	IsActive          int8        `gorm:"not null;default:1" json:"is_active"`
	ActivatedAt       *time.Time  `json:"activated_at"`
	CreatedAt         time.Time   `gorm:"not null;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt         time.Time   `gorm:"not null;default:CURRENT_TIMESTAMP" json:"updated_at"`

	// ---------- v2 新增 ----------

	// ServiceQuotas 每类服务的实例数上限；键缺失表示未授权该服务。
	ServiceQuotas IntMap `gorm:"type:json" json:"service_quotas"`
	// NotBefore 生效时间；零值表示与 IssuedAt 相同（兼容 v1）。
	NotBefore *time.Time `json:"not_before"`
	// GraceDays 到期后的宽限天数。
	GraceDays int `gorm:"not null;default:0" json:"grace_days"`
	// MaxServices 允许启用的服务种类上限；0 表示不限制。
	MaxServices int `gorm:"not null;default:0" json:"max_services"`
	// Features 功能开关。
	Features BoolMap `gorm:"type:json" json:"features"`
	// Limits 节点/并发等扩展限制。
	Limits IntMap `gorm:"type:json" json:"limits"`

	// ---------- 授权事实与防篡改 ----------

	// LicenseID 全局唯一授权 ID（签发侧生成，续期保持不变）。
	LicenseID string `gorm:"size:64;default:'';index:ix_license_license_id" json:"license_id"`
	// Nonce 每次签发的唯一随机数，防重放。
	Nonce string `gorm:"size:64;default:''" json:"nonce"`
	// Sequence 同一 license_id 的签发序号，用于拒绝旧文件降级。
	Sequence int64 `gorm:"not null;default:0" json:"sequence"`
	// PayloadJSON 已验签的授权 payload 原文（运行时重新验签，不信任解析列）。
	PayloadJSON string `gorm:"type:text" json:"-"`
	// Signature 授权签名原文（hex/base64），与 PayloadJSON 配对。
	Signature string `gorm:"type:text" json:"-"`
	// Kid 签名密钥 ID，用于密钥轮换。
	Kid string `gorm:"size:64;default:''" json:"kid"`
	// FormatVersion 授权文件版本：1=HMAC，2=SM2 单行，3=密封。
	FormatVersion int `gorm:"not null;default:1" json:"format_version"`
	// FileSHA256 授权文件/信封的 SHA-256，用于重复导入检测与审计。
	FileSHA256 string `gorm:"size:64;default:''" json:"file_sha256"`
	// EnvelopeText 密封授权原文（PLIC1.xxx）；为空表示旧格式。
	EnvelopeText string `gorm:"type:text" json:"-"`

	// RevokedAt 本地吊销时间（由在线吊销/CRL 同步写入）。
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	// RevokeReason 吊销原因。
	RevokeReason string `gorm:"size:255;default:''" json:"revoke_reason"`
}

// LicenseClockState 授权时钟水位（单行表，id 固定 1）。
//
// 水位单调不减：回拨系统时间不能把已过去的时间"退回去"。
// 多副本（DB + 文件 + 安全存储）由 license 包负责合并。
type LicenseClockState struct {
	ID                uint       `gorm:"primaryKey" json:"id"`
	LicenseID         string     `gorm:"size:64;default:''" json:"license_id"`
	WatermarkUTC      time.Time  `gorm:"not null" json:"watermark_utc"`
	WatermarkSource   string     `gorm:"size:32;not null;default:''" json:"watermark_source"`
	LastWallUTC       time.Time  `gorm:"not null" json:"last_wall_utc"`
	LastMonotonicNS   int64      `gorm:"not null;default:0" json:"last_monotonic_ns"`
	BootID            string     `gorm:"size:128;default:''" json:"boot_id"`
	BootWallUTC       *time.Time `json:"boot_wall_utc,omitempty"`
	LastTrustedUTC    *time.Time `json:"last_trusted_utc,omitempty"`
	LastTokenID       string     `gorm:"size:64;default:''" json:"last_token_id"`
	LastTokenIssuedAt *time.Time `json:"last_token_issued_at,omitempty"`
	AnomalyState      string     `gorm:"size:32;default:''" json:"anomaly_state"`
	AnomalySince      *time.Time `json:"anomaly_since,omitempty"`
	AnomalyDetail     string     `gorm:"type:text" json:"anomaly_detail"`
	Checksum          string     `gorm:"size:64;default:''" json:"checksum"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// TableName 指定表名。
func (LicenseClockState) TableName() string { return "license_clock_state" }

// LicenseQuotaUsage 配额原子计数器。
//
// dimension：users / service:ssl_proxy / service:tcps_proxy / service:live ...
// limit < 0 表示不限；limit = 0 表示禁用；limit > 0 表示上限。
type LicenseQuotaUsage struct {
	Dimension string    `gorm:"size:64;primaryKey" json:"dimension"`
	Used      int64     `gorm:"not null;default:0" json:"used"`
	Limit     int64     `gorm:"column:limit;not null;default:0" json:"limit"`
	UpdatedAt time.Time `gorm:"not null" json:"updated_at"`
}

// TableName 指定表名。
func (LicenseQuotaUsage) TableName() string { return "license_quota_usage" }

// LicenseCRLCache 产品侧 CRL 缓存（单行）。
//
// CRL 的权威数据在厂商 License 服务端；产品侧只缓存最近一次导入的签名 CRL。
type LicenseCRLCache struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Version     uint      `gorm:"not null;uniqueIndex:ix_license_crl_version" json:"version"`
	Kid         string    `gorm:"size:64;default:''" json:"kid"`
	Document    string    `gorm:"type:text;not null" json:"-"`
	Signature   string    `gorm:"type:text;not null" json:"-"`
	GeneratedAt time.Time `gorm:"not null" json:"generated_at"`
	NextUpdate  time.Time `gorm:"not null" json:"next_update"`
	FetchedAt   time.Time `gorm:"not null" json:"fetched_at"`
}

// TableName 指定表名。
func (LicenseCRLCache) TableName() string { return "license_crl_cache" }

// LicenseAudit 产品侧授权审计事件。
//
// 与 auth 审计分开：这里只记录 License 生命周期、时钟、CRL、配额拒绝等。
type LicenseAudit struct {
	ID         uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Event      string    `gorm:"size:50;not null;index:ix_license_audit_event" json:"event"`
	Result     string    `gorm:"size:20;not null;default:''" json:"result"`
	LicenseKey string    `gorm:"size:255;not null;default:'';index" json:"license_key"`
	ModuleID   string    `gorm:"size:64;not null;default:''" json:"module_id"`
	Service    string    `gorm:"size:64;not null;default:''" json:"service"`
	Operator   string    `gorm:"size:100;not null;default:''" json:"operator"`
	IP         string    `gorm:"size:64;not null;default:''" json:"ip"`
	Detail     string    `gorm:"type:text" json:"detail"`
	CreatedAt  time.Time `gorm:"not null;default:CURRENT_TIMESTAMP;index" json:"created_at"`
}

// TableName 指定表名。
func (LicenseAudit) TableName() string { return "license_audit" }

// LicenseState 客户端授权序号状态（单行）。
//
// 用于在 license_license 历史行被删除时仍能拒绝旧文件回滚。
type LicenseState struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	LicenseID string    `gorm:"size:64;not null;default:''" json:"license_id"`
	Sequence  int64     `gorm:"not null;default:0" json:"sequence"`
	UpdatedAt time.Time `gorm:"not null" json:"updated_at"`
}

// TableName 指定表名。
func (LicenseState) TableName() string { return "license_state" }

// TableName 指定表名。
func (License) TableName() string { return "license_license" }

// EffectiveNotBefore 返回实际生效时间（零值时回退 IssuedAt）。
func (l *License) EffectiveNotBefore() time.Time {
	if l.NotBefore != nil && !l.NotBefore.IsZero() {
		return *l.NotBefore
	}
	return l.IssuedAt
}

// GraceEnd 返回宽限期结束时间。
func (l *License) GraceEnd() time.Time {
	if l.GraceDays <= 0 {
		return l.ExpiresAt
	}
	return l.ExpiresAt.AddDate(0, 0, l.GraceDays)
}

// ServiceQuota 返回某服务配额。
//
// authorized=false 表示该服务不在配额表中，即从未授权。
func (l *License) ServiceQuota(service string) (quota int, authorized bool) {
	if l == nil || l.ServiceQuotas == nil {
		return 0, false
	}
	q, ok := l.ServiceQuotas[service]
	return q, ok
}

// EnsureLicenseTable 开发环境确保 License 表存在。
//
// 注意：部分唯一索引 uq_license_license_active 无法通过 GORM AutoMigrate
// 创建，必须通过 goose 迁移脚本创建。
func EnsureLicenseTable(db *gorm.DB) error {
	// CRL/审计表为历史客户端残留，已无接口使用；新安装不再创建。
	return db.AutoMigrate(&License{}, &LicenseClockState{}, &LicenseQuotaUsage{}, &LicenseState{})
}

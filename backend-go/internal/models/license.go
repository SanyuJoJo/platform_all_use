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
}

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
	return db.AutoMigrate(&License{})
}

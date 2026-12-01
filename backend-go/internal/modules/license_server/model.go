package license_server

import (
	"time"

	"gorm.io/gorm"

	"backend-go/internal/models"
)

// IssuedLicense 已签发 License 的存根。
//
// 只存"授权内容"，不存私钥。重新签发（续期/换绑/调配额）时由本表内容
// 重新生成 payload 并再次签名，因此本表就是授权的唯一事实来源。
type IssuedLicense struct {
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// LicenseKey 授权标识，全局唯一。
	LicenseKey string `gorm:"size:255;not null;uniqueIndex:ix_issued_license_key" json:"license_key"`
	// Customer 客户名称。
	Customer string `gorm:"size:200;not null;default:''" json:"customer"`
	// LicenseType trial / standard / enterprise。
	LicenseType string `gorm:"size:50;not null" json:"license_type"`
	// MachineCode 绑定的机器码；空表示不限机器。
	MachineCode string `gorm:"size:255;not null;default:''" json:"machine_code"`

	IssuedAt  time.Time `gorm:"not null" json:"issued_at"`
	NotBefore time.Time `gorm:"not null" json:"not_before"`
	ExpiresAt time.Time `gorm:"not null;index:ix_issued_expires_at" json:"expires_at"`
	GraceDays int       `gorm:"not null;default:0" json:"grace_days"`

	MaxServices   int                `gorm:"not null;default:0" json:"max_services"`
	ServiceQuotas models.IntMap      `gorm:"type:json" json:"service_quotas"`
	MaxUsers      int                `gorm:"not null;default:0" json:"max_users"`
	Modules       models.StringArray `gorm:"type:json" json:"modules"`

	// Issuer 签发方标识（区分测试与正式）。
	Issuer string `gorm:"size:100;not null;default:''" json:"issuer"`

	// Revoked 是否已吊销。吊销后不再允许重新签发。
	Revoked      bool       `gorm:"not null;default:false;index:ix_issued_revoked" json:"revoked"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	RevokeReason string     `gorm:"size:255;not null;default:''" json:"revoke_reason"`

	// ActivationCode 一次性激活码（下发后客户端凭此换取 .lic）。
	// 存明文会让拿到数据库的人直接激活，因此只存 SHA-256 摘要。
	ActivationCodeHash string `gorm:"size:64;not null;default:'';index:ix_issued_activation" json:"-"`

	// LastSignature 最近一次签名的 hex，便于排查"文件与存根是否同源"。
	LastSignature string `gorm:"size:512;not null;default:''" json:"last_signature"`

	CreatedAt time.Time `gorm:"not null;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt time.Time `gorm:"not null;default:CURRENT_TIMESTAMP" json:"updated_at"`
}

// TableName 指定表名。
func (IssuedLicense) TableName() string { return "license_server_issued" }

// EnsureTables 建表（内部服务专用库，随启动执行）。
//
// 必须含 AuditEvent：审计表缺失时写入会失败，
// 而 audit() 对失败只打印不报错，会导致"审计静默全丢"。
func EnsureTables(db *gorm.DB) error {
	return db.AutoMigrate(&IssuedLicense{}, &AuditEvent{})
}

// AuditEvent 签发侧审计事件。
//
// 与产品侧审计表刻意分开：签发服务是内部系统，数据不应混入客户环境。
type AuditEvent struct {
	ID         uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Action     string    `gorm:"size:50;not null;index" json:"action"`
	LicenseKey string    `gorm:"size:255;not null;index" json:"license_key"`
	Operator   string    `gorm:"size:100;not null;default:''" json:"operator"`
	Detail     string    `gorm:"type:text" json:"detail"`
	Success    bool      `gorm:"not null;default:true" json:"success"`
	CreatedAt  time.Time `gorm:"not null;default:CURRENT_TIMESTAMP;index" json:"created_at"`
}

// TableName 指定表名。
func (AuditEvent) TableName() string { return "license_server_audit" }

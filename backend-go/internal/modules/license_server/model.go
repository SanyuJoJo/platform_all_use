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
	// LicenseID 全局唯一授权 ID；续期/换绑保持不变。
	LicenseID string `gorm:"size:64;not null;default:'';index:ix_issued_license_id" json:"license_id"`
	// LicenseKey 授权标识，全局唯一。
	LicenseKey string `gorm:"size:255;not null;uniqueIndex:ix_issued_license_key" json:"license_key"`
	// Nonce 每次签发的唯一随机数，防重放。
	Nonce string `gorm:"size:64;not null;default:''" json:"nonce"`
	// Sequence 同一 license_id 的签发序号，单调递增。
	Sequence int64 `gorm:"not null;default:1" json:"sequence"`
	// Customer 客户名称。
	Customer string `gorm:"size:200;not null;default:''" json:"customer"`
	// LicenseType trial / standard / enterprise。
	LicenseType string `gorm:"size:50;not null" json:"license_type"`
	// MachineCode 绑定的机器码；空表示不限机器。
	MachineCode string `gorm:"size:255;not null;default:''" json:"machine_code"`
	// MachineFPVersion 机器指纹版本。
	MachineFPVersion int `gorm:"not null;default:3" json:"machine_fp_version"`
	// InstallPub 客户安装公钥（PEM），用于密封授权；空表示旧明文格式。
	InstallPub string `gorm:"type:text" json:"-"`
	// InstallID 客户安装标识（短码），写入授权 payload。
	InstallID string `gorm:"size:64;not null;default:''" json:"install_id"`

	IssuedAt  time.Time `gorm:"not null" json:"issued_at"`
	NotBefore time.Time `gorm:"not null" json:"not_before"`
	ExpiresAt time.Time `gorm:"not null;index:ix_issued_expires_at" json:"expires_at"`
	GraceDays int       `gorm:"not null;default:0" json:"grace_days"`

	MaxServices   int                `gorm:"not null;default:0" json:"max_services"`
	ServiceQuotas models.IntMap      `gorm:"type:json" json:"service_quotas"`
	MaxUsers      int                `gorm:"not null;default:0" json:"max_users"`
	Modules       models.StringArray `gorm:"type:json" json:"modules"`
	Features      models.BoolMap     `gorm:"type:json" json:"features"`
	Limits        models.IntMap      `gorm:"type:json" json:"limits"`

	// Issuer 签发方标识（区分测试与正式）。
	Issuer string `gorm:"size:100;not null;default:''" json:"issuer"`

	// Revoked 是否已吊销。吊销后不再允许重新签发。
	Revoked      bool       `gorm:"not null;default:false;index:ix_issued_revoked" json:"revoked"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	RevokeReason string     `gorm:"size:255;not null;default:''" json:"revoke_reason"`

	// ActivationCode 一次性激活码（下发后客户端凭此换取 .lic）。
	// 存明文会让拿到数据库的人直接激活，因此只存 SHA-256 摘要。
	ActivationCodeHash string `gorm:"size:64;not null;default:'';index:ix_issued_activation" json:"-"`
	// ActivationUsedAt 首次激活时间；为空表示未使用。
	ActivationUsedAt *time.Time `json:"activation_used_at,omitempty"`
	// ActivationUsedMachine 首次激活机器码；用于阻止激活码跨机复用。
	ActivationUsedMachine string `gorm:"size:255;not null;default:''" json:"activation_used_machine"`
	// ActivationCount 激活次数（同机器重复下载允许，换机拒绝）。
	ActivationCount int `gorm:"not null;default:0" json:"activation_count"`

	// FormatVersion 授权文件版本：1=HMAC，2=SM2 单行，3=密封。
	FormatVersion int `gorm:"not null;default:2" json:"format_version"`
	// EnvelopeText 最近一次签发的授权原文（便于审计/重发）。
	EnvelopeText string `gorm:"type:text" json:"-"`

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
	return db.AutoMigrate(&IssuedLicense{}, &LicenseCRL{}, &AuditEvent{})
}

// LicenseCRL 已生成的吊销列表版本。
type LicenseCRL struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Version     uint      `gorm:"not null;uniqueIndex:ix_crl_version" json:"version"`
	Kid         string    `gorm:"size:64;not null;default:''" json:"kid"`
	Document    string    `gorm:"type:text;not null" json:"document"`
	Signature   string    `gorm:"type:text;not null" json:"signature"`
	GeneratedAt time.Time `gorm:"not null" json:"generated_at"`
	NextUpdate  time.Time `gorm:"not null" json:"next_update"`
	CreatedAt   time.Time `gorm:"not null;default:CURRENT_TIMESTAMP" json:"created_at"`
}

// TableName 指定表名。
func (LicenseCRL) TableName() string { return "license_server_crl" }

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

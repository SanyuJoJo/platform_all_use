package license

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// FormatVersion License 文件格式版本。
//
// v1 = 旧版：共享密钥 HMAC-SHA256。签发侧与产品侧持有同一 secret，
// 二进制一旦泄漏即可自行签发；也不支持"服务数量""授权时间窗口"等维度。
// v2 = 新版：SM2-SM3 非对称签名。私钥只在签发服务端，产品只内嵌公钥。
const (
	FormatVersionV1 = 1
	FormatVersionV2 = 2

	// FormatVersionCurrent 当前签发版本。
	FormatVersionCurrent = FormatVersionV2
)

// SignatureAlgorithmSM2SM3 v2 License 使用的签名算法标识。
const SignatureAlgorithmSM2SM3 = "SM2-SM3"

// GraceDaysDefault 默认宽限天数（到期后允许继续运行的天数）。
const GraceDaysDefault = 0

// ServiceQuotas 每类服务的最大实例数。
//
// 未出现的服务按"未授权"处理（而不是 0 个授权，两者语义不同）。
// 用 map 而非固定字段，便于后续新增服务类型而无需改结构。
type ServiceQuotas map[string]int

// FeatureFlags 功能开关类授权（非数量型）。
type FeatureFlags map[string]bool

// PayloadV2 v2 License 的 payload 结构。
//
// 字段顺序不影响签名：签名针对 canonical JSON 的字节序列，
// 只要签发方与验证方使用同一套 canonical 规则即可逐字节一致。
type PayloadV2 struct {
	// ---- 以下字段参与签名 ----

	// LicenseKey 授权标识（唯一，用于落库与去重）。
	LicenseKey string `json:"license_key"`
	// LicenseType 授权类型：trial / standard / enterprise。
	LicenseType string `json:"license_type"`
	// Customer 客户名称（展示与审计用）。
	Customer string `json:"customer"`
	// MachineCode 绑定的机器码；空字符串表示不限机器。
	MachineCode string `json:"machine_code"`
	// MachineFPVersion 机器指纹算法版本（v2 扩展，旧文件为空/1）。
	MachineFPVersion int `json:"machine_fp_version,omitempty"`
	// IssuedAt 签发时间。
	IssuedAt time.Time `json:"issued_at"`
	// NotBefore 生效时间；早于该时间视为未授权。
	NotBefore time.Time `json:"not_before"`
	// ExpiresAt 到期时间。
	ExpiresAt time.Time `json:"expires_at"`
	// GraceDays 到期后的宽限天数。
	GraceDays int `json:"grace_days"`
	// MaxServices 允许启用的服务"种类"上限。
	MaxServices int `json:"max_services"`
	// ServiceQuotas 每类服务的实例数上限。
	ServiceQuotas ServiceQuotas `json:"service_quotas"`
	// MaxUsers 用户数上限；0 表示不限。
	MaxUsers int `json:"max_users"`
	// AuthorizedModules 已授权的业务模块 ID（不含核心模块）。
	AuthorizedModules []string `json:"authorized_modules"`
	// Features 功能开关。
	Features FeatureFlags `json:"features"`
	// Limits 节点/并发等扩展限制（v2 扩展，旧文件为空）。
	Limits map[string]int `json:"limits,omitempty"`
	// Issuer 签发方标识（排障用：区分测试签发与正式签发）。
	Issuer string `json:"issuer"`
	// LicenseID 全局唯一授权 ID（v2 扩展，旧文件为空）。
	LicenseID string `json:"license_id,omitempty"`
	// Nonce 每次签发唯一随机数（v2 扩展，旧文件为空）。
	Nonce string `json:"nonce,omitempty"`
	// Sequence 同一 license_id 的签发序号（v2 扩展，旧文件为空）。
	Sequence int `json:"sequence,omitempty"`

	// ---- 以下字段不参与签名 ----

	// Signature 签名值（hex），独立存放，不参与 canonical 计算。
	Signature string `json:"signature,omitempty"`
	// FormatVersion 格式版本，固定为 2，仅作读取时的版本判定。
	FormatVersion int `json:"format_version,omitempty"`
}

// jsonTime RFC3339（秒级 UTC），保证不同语言/版本序列化结果一致。
//
// time.Time 默认 JSON 编码会带时区与纳秒，同一时刻在不同机器上
// 可能序列化成不同字符串，进而让验签随机失败。
func jsonTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

// canonicalMap 把 PayloadV2 转成 canonical 序列化用的有序 map。
//
// 采用"逐字段显式构造"而非直接 marshal 结构体：
// 结构体字段顺序、omitempty 语义、后续增删字段都不会影响
// 已签发 License 的验签结果。
func (p *PayloadV2) canonicalMap() map[string]interface{} {
	quotas := make(map[string]interface{}, len(p.ServiceQuotas))
	for k, v := range p.ServiceQuotas {
		quotas[k] = v
	}
	features := make(map[string]interface{}, len(p.Features))
	for k, v := range p.Features {
		features[k] = v
	}
	limits := make(map[string]interface{}, len(p.Limits))
	for k, v := range p.Limits {
		limits[k] = int64(v)
	}
	modules := make([]interface{}, 0, len(p.AuthorizedModules))
	for _, m := range p.AuthorizedModules {
		modules = append(modules, m)
	}

	m := map[string]interface{}{
		"license_key":        p.LicenseKey,
		"license_type":       p.LicenseType,
		"customer":           p.Customer,
		"machine_code":       p.MachineCode,
		"issued_at":          jsonTime(p.IssuedAt),
		"not_before":         jsonTime(p.NotBefore),
		"expires_at":         jsonTime(p.ExpiresAt),
		"grace_days":         float64(p.GraceDays),
		"max_services":       float64(p.MaxServices),
		"service_quotas":     quotas,
		"max_users":          float64(p.MaxUsers),
		"authorized_modules": modules,
		"features":           features,
		"issuer":             p.Issuer,
	}
	// v2 扩展字段：只在非空时参与 canonical，保证旧授权的 canonical 不变。
	if p.LicenseID != "" {
		m["license_id"] = p.LicenseID
	}
	if p.Nonce != "" {
		m["nonce"] = p.Nonce
	}
	if p.Sequence > 0 {
		m["sequence"] = float64(p.Sequence)
	}
	if len(p.Limits) > 0 {
		m["limits"] = limits
	}
	if p.MachineFPVersion > 0 {
		m["machine_fp_version"] = float64(p.MachineFPVersion)
	}
	return m
}

// Canonical 返回参与签名的规范化 JSON 字符串。
func (p *PayloadV2) Canonical() (string, error) {
	return CanonicalJSON(p.canonicalMap())
}

// UnmarshalV2Payload 从原始 JSON 还原 PayloadV2。
func UnmarshalV2Payload(raw []byte) (*PayloadV2, error) {
	var payload PayloadV2
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("解析 License payload 失败: %w", err)
	}
	return &payload, nil
}

// ToMap 把 PayloadV2 转成 map[string]interface{}，供 v1 共用校验。
//
// 字段名与 v1 的 payload（ParseLicenseContent 产物）保持一致，
// 这样 persistLicense 的"类型白名单 / 时间逻辑 / 机器码 / 配额自洽"
// 对 v1 与 v2 完全复用，避免同一套校验复制两份后漂移。
func (p *PayloadV2) ToMap() map[string]interface{} {
	quotas := make(map[string]interface{}, len(p.ServiceQuotas))
	for k, v := range p.ServiceQuotas {
		quotas[k] = v
	}
	features := make(map[string]interface{}, len(p.Features))
	for k, v := range p.Features {
		features[k] = v
	}
	limits := make(map[string]interface{}, len(p.Limits))
	for k, v := range p.Limits {
		limits[k] = int64(v)
	}
	modules := make([]interface{}, 0, len(p.AuthorizedModules))
	for _, m := range p.AuthorizedModules {
		modules = append(modules, m)
	}
	return map[string]interface{}{
		"license_key":        p.LicenseKey,
		"license_type":       p.LicenseType,
		"customer":           p.Customer,
		"machine_code":       p.MachineCode,
		"issued_at":          jsonTime(p.IssuedAt),
		"not_before":         jsonTime(p.NotBefore),
		"expires_at":         jsonTime(p.ExpiresAt),
		"grace_days":         float64(p.GraceDays),
		"max_services":       float64(p.MaxServices),
		"service_quotas":     quotas,
		"max_users":          float64(p.MaxUsers),
		"authorized_modules": modules,
		"features":           features,
		"limits":             limits,
		"issuer":             p.Issuer,
		"license_id":         p.LicenseID,
		"nonce":              p.Nonce,
		"sequence":           float64(p.Sequence),
		"machine_fp_version": float64(p.MachineFPVersion),
	}
}

// ValidateV2Payload 校验 payload 的内部一致性（不涉及签名与机器码）。
//
// 签名通过不代表内容合法：签发服务若存在 bug，也可能签出一份
// "到期早于生效""配额与种类上限矛盾"的授权，这里逐项兜住。
func ValidateV2Payload(p *PayloadV2) error {
	if p == nil {
		return newInvalidFileError("License payload 为空")
	}
	if strings.TrimSpace(p.LicenseKey) == "" {
		return newInvalidFileError("License 缺少 license_key")
	}
	if strings.TrimSpace(p.LicenseType) == "" {
		return newInvalidFileError("License 缺少 license_type")
	}
	if p.IssuedAt.IsZero() {
		return newInvalidFileError("License 缺少 issued_at")
	}
	if p.ExpiresAt.IsZero() {
		return newInvalidFileError("License 缺少 expires_at")
	}

	// NotBefore 允许缺省，缺省视为与 IssuedAt 相同。
	if p.NotBefore.IsZero() {
		p.NotBefore = p.IssuedAt
	}
	if !p.ExpiresAt.After(p.NotBefore) {
		return newInvalidFileError("License 过期时间必须晚于生效时间")
	}
	if p.GraceDays < 0 || p.GraceDays > 365 {
		return newInvalidFileError(fmt.Sprintf(
			"License 宽限天数超出允许范围（0-365）：%d", p.GraceDays))
	}
	if p.MaxServices < 0 {
		return newInvalidFileError(fmt.Sprintf(
			"License 服务种类上限不能为负数：%d", p.MaxServices))
	}
	if p.MaxUsers < 0 {
		return newInvalidFileError(fmt.Sprintf(
			"License 用户数上限不能为负数：%d", p.MaxUsers))
	}
	if p.MachineFPVersion < 0 || p.MachineFPVersion > DefaultMachineFPVersion {
		return newInvalidFileError(fmt.Sprintf(
			"License machine_fp_version 不支持：%d", p.MachineFPVersion))
	}

	for service, quota := range p.ServiceQuotas {
		if strings.TrimSpace(service) == "" {
			return newInvalidFileError("License 服务配额存在空服务名")
		}
		if quota < 0 {
			return newInvalidFileError(fmt.Sprintf(
				"License 服务配额不能为负数：%s=%d", service, quota))
		}
	}

	// 服务种类上限与显式配额必须自洽，否则是签发侧的 bug。
	if p.MaxServices > 0 && len(p.ServiceQuotas) > p.MaxServices {
		return newInvalidFileError(fmt.Sprintf(
			"License 声明的服务种类上限(%d)少于已列举配额的服务数(%d)",
			p.MaxServices, len(p.ServiceQuotas)))
	}

	for _, moduleID := range p.AuthorizedModules {
		if strings.TrimSpace(moduleID) == "" {
			return newInvalidFileError("License 授权模块列表存在空值")
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 机器码
// ---------------------------------------------------------------------------

// MachineCodeFingerprintLen 指纹长度（hex 字符数，128 bit）。
const MachineCodeFingerprintLen = 32

// MachineCodeFingerprint 返回机器码的可读指纹（大写 hex，前 32 位）。
//
// 报错信息、审计日志与运维工单应展示该短指纹，而不是完整机器码。
func MachineCodeFingerprint(machineCode string) string {
	digest := sha256Hex(machineCode)
	if len(digest) > MachineCodeFingerprintLen {
		digest = digest[:MachineCodeFingerprintLen]
	}
	return digest
}

// MachineCodeMatches License 是否绑定当前机器。
//
//   - License 未填 machine_code → 不校验机器，视为匹配（显式放行，受签名保护）；
//   - 填了 → 必须与当前机器码完全一致。
func MachineCodeMatches(licensed, current string) bool {
	licensed = strings.TrimSpace(licensed)
	if licensed == "" {
		return true
	}
	return licensed == strings.TrimSpace(current)
}

// ---------------------------------------------------------------------------
// 服务配额
// ---------------------------------------------------------------------------

// ServiceQuota 返回某类服务的实例数上限。
//
// authorized=false 表示该服务未出现在配额表中，即"未授权"；
// 这与"授权为 0 个"语义不同，调用方必须区分：未授权应提示购买，
// 配额为 0 应提示该服务已禁用。
func (p *PayloadV2) ServiceQuota(service string) (quota int, authorized bool) {
	if p == nil {
		return 0, false
	}
	q, ok := p.ServiceQuotas[service]
	if !ok {
		return 0, false
	}
	return q, true
}

// CanCreateService 判断是否还能再创建一个新实例。
//
// current 为该服务当前已存在的实例数。
func (p *PayloadV2) CanCreateService(service string, current int) error {
	if p == nil {
		return newLicenseRequiredError("未加载 License，无法创建服务")
	}
	quota, authorized := p.ServiceQuota(service)
	if !authorized {
		return newServiceNotAuthError(fmt.Sprintf("服务未授权：%s", service))
	}
	if quota <= 0 {
		return newServiceQuotaError(fmt.Sprintf("服务 %s 已禁用（配额为 0）", service))
	}
	if current >= quota {
		return newServiceQuotaError(fmt.Sprintf(
			"服务 %s 实例数已达上限：%d/%d", service, current, quota))
	}
	return nil
}

// CanCreateUser 判断是否可以再创建一个用户。MaxUsers 为 0 表示不限。
func (p *PayloadV2) CanCreateUser(current int) error {
	if p == nil {
		return newLicenseRequiredError("未加载 License，无法创建用户")
	}
	if p.MaxUsers == 0 {
		return nil
	}
	if current >= p.MaxUsers {
		return newServiceQuotaError(fmt.Sprintf(
			"用户数已达上限：%d/%d", current, p.MaxUsers))
	}
	return nil
}

// ---------------------------------------------------------------------------
// 有效期状态机
// ---------------------------------------------------------------------------

// LicenseState License 生命周期状态。
type LicenseState string

const (
	// StatePending 未到生效时间。
	StatePending LicenseState = "pending"
	// StateActive 正常可用。
	StateActive LicenseState = "active"
	// StateExpiringSoon 即将到期（仍可用）。
	StateExpiringSoon LicenseState = "expiring_soon"
	// StateGrace 已过期但在宽限期内（可用，需显著提示）。
	StateGrace LicenseState = "grace"
	// StateExpired 过期且宽限期已过（不可用）。
	StateExpired LicenseState = "expired"
	// StateMissing 未导入授权。
	StateMissing LicenseState = "missing"
	// StateRevoked 授权已吊销。
	StateRevoked LicenseState = "revoked"
	// StateInvalid 授权内容/机器绑定无效。
	StateInvalid LicenseState = "invalid"
)

// Status 计算在给定时刻 now 的状态。
func (p *PayloadV2) Status(now time.Time) LicenseState {
	if p == nil {
		return StateExpired
	}
	now = now.UTC()
	notBefore := p.NotBefore
	if notBefore.IsZero() {
		notBefore = p.IssuedAt
	}

	if now.Before(notBefore) {
		return StatePending
	}
	if !now.After(p.ExpiresAt) {
		// 到期前 7 天提示续费，与既有 ExpiringSoonDays 保持一致。
		if p.ExpiresAt.Sub(now) <= time.Duration(ExpiringSoonDays)*24*time.Hour {
			return StateExpiringSoon
		}
		return StateActive
	}

	graceEnd := p.ExpiresAt.AddDate(0, 0, p.GraceDays)
	if p.GraceDays > 0 && !now.After(graceEnd) {
		return StateGrace
	}
	return StateExpired
}

// Usable 报告当前状态是否允许业务运行。
//
// grace 允许运行，但必须伴随显著提示；pending 与 expired 不允许。
func (s LicenseState) Usable() bool {
	return s == StateActive || s == StateExpiringSoon || s == StateGrace
}

// ---------------------------------------------------------------------------
// 签名校验
// ---------------------------------------------------------------------------

// SignatureVerifier 抽象签名验证，供产品侧与测试替身共用。
type SignatureVerifier interface {
	// Verify 验证 data 的 signature 是否由对应私钥签发。
	Verify(data, signature []byte) (bool, error)
}

// VerifyLicenseDocument 校验一份 v2 License 文档的签名与内容。
//
// raw 为整份 License 文件内容；verifier 为产品侧内嵌公钥的实现。
//
// 顺序（安全相关，不可调换）：
//  1. 解析 JSON，取 payload；
//  2. 由 payload 重算 canonical 序列化——不使用文件里自带的 canonical，
//     否则攻击者可保留原 canonical、只改 payload 明文；
//  3. 验签；
//  4. 验签通过后才做内容校验。
func VerifyLicenseDocument(raw []byte, verifier SignatureVerifier) (*PayloadV2, error) {
	payload, canonical, sigHex, err := decodeDocument(raw)
	if err != nil {
		return nil, err
	}

	sigBytes, err := hex.DecodeString(strings.TrimSpace(sigHex))
	if err != nil {
		return nil, newInvalidFileError("signature 不是合法的 hex 字符串")
	}

	ok, err := verifier.Verify([]byte(canonical), sigBytes)
	if err != nil {
		return nil, fmt.Errorf("验签失败: %w", err)
	}
	if !ok {
		return nil, newSignatureError("License 签名验证失败")
	}

	if err := ValidateV2Payload(payload); err != nil {
		return nil, err
	}

	payload.FormatVersion = FormatVersionV2
	payload.Signature = sigHex
	return payload, nil
}

// decodeDocument 从 License 内容中取出 payload、canonical 与签名 hex。
//
// 支持两种载体：
//   - 单行格式（新）：`v2|<canonical>|<sigHex>`；
//   - JSON 格式（旧）：`{format_version,payload,signature}`。
//
// 兼容策略：新格式是第一选择；旧 JSON 仍可导入（存量授权不失效）。
func decodeDocument(raw []byte) (*PayloadV2, string, string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "2|") {
		payload, canonical, sigHex, err := ParseSingleLineLicense(trimmed)
		if err != nil {
			return nil, "", "", newInvalidFileError(err.Error())
		}
		return payload, canonical, sigHex, nil
	}

	var doc struct {
		Payload   json.RawMessage `json:"payload"`
		Signature string          `json:"signature"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, "", "", newInvalidFileError(
			fmt.Sprintf("License 既不是单行格式也不是合法 JSON：%v", err))
	}
	if len(doc.Payload) == 0 {
		return nil, "", "", newInvalidFileError("License 文件缺少 payload")
	}
	if strings.TrimSpace(doc.Signature) == "" {
		return nil, "", "", newInvalidFileError("License 文件缺少 signature")
	}

	payload, err := UnmarshalV2Payload(doc.Payload)
	if err != nil {
		return nil, "", "", newInvalidFileError(err.Error())
	}

	canonical, err := payload.Canonical()
	if err != nil {
		return nil, "", "", newInvalidFileError(fmt.Sprintf("规范化 payload 失败：%v", err))
	}
	return payload, canonical, strings.TrimSpace(doc.Signature), nil
}

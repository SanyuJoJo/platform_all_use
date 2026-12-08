package licenseclient

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// 状态枚举与平台侧保持一致，避免两侧判断口径漂移。
const (
	StatePending      = "pending"
	StateActive       = "active"
	StateExpiringSoon = "expiring_soon"
	StateGrace        = "grace"
	StateExpired      = "expired"
)

// ExpiringSoonDays 到期前多少天开始提示续费。
const ExpiringSoonDays = 7

// ServiceQuotas 每类服务的最大实例数。
//
// 未出现的键表示"未授权"（与"授权 0 个"语义不同），调用方需区分：
// 未授权通常应提示购买，配额为 0 应提示该服务已禁用。
type ServiceQuotas map[string]int

// Features 功能开关。
type Features map[string]bool

// Payload License 授权内容（v2）。
//
// 字段与平台侧 license.PayloadV2 一一对应；客户端只读取与判定，不负责签发。
type Payload struct {
	LicenseKey        string         `json:"license_key"`
	LicenseType       string         `json:"license_type"`
	Customer          string         `json:"customer"`
	MachineCode       string         `json:"machine_code"`
	MachineFPVersion  int            `json:"machine_fp_version,omitempty"`
	IssuedAt          time.Time      `json:"issued_at"`
	NotBefore         time.Time      `json:"not_before"`
	ExpiresAt         time.Time      `json:"expires_at"`
	GraceDays         int            `json:"grace_days"`
	MaxServices       int            `json:"max_services"`
	ServiceQuotas     ServiceQuotas  `json:"service_quotas"`
	MaxUsers          int            `json:"max_users"`
	AuthorizedModules []string       `json:"authorized_modules"`
	Features          Features       `json:"features"`
	Limits            map[string]int `json:"limits,omitempty"`
	Issuer            string         `json:"issuer"`
	LicenseID         string         `json:"license_id,omitempty"`
	Nonce             string         `json:"nonce,omitempty"`
	Sequence          int            `json:"sequence,omitempty"`
}

// document License 文件的外层结构。
type document struct {
	FormatVersion int             `json:"format_version"`
	Payload       json.RawMessage `json:"payload"`
	Signature     string          `json:"signature"`
}

// ParsedDocument 解析结果。
type ParsedDocument struct {
	Payload *Payload
	// PayloadBytes 参与签名的原始字节，供验签使用。
	PayloadBytes []byte
	// SignatureHex 签名原文（hex）。
	SignatureHex string
}

// ParseDocument 解析 License 文件。
//
// PayloadBytes 是**原始字节**而不是重序列化结果：验签必须针对签发方
// 当初签的那串字节，任何一次重新序列化（键顺序、空值省略、数字格式）
// 都可能让它与签名不匹配。
func ParseDocument(raw []byte) (*ParsedDocument, error) {
	content := strings.TrimSpace(string(raw))
	if content == "" {
		return nil, newErr(CodeLicenseMissing, "License 文件为空")
	}

	// 单行格式（新）：v2|<canonical>|<sigHex>
	if strings.HasPrefix(content, "2|") {
		parts := strings.Split(content, "|")
		if len(parts) != 3 {
			return nil, newErr(CodeLicenseInvalid, "License 不是合法的单行格式")
		}
		canonical := parts[1]
		sigHex := parts[2]
		if canonical == "" || sigHex == "" {
			return nil, newErr(CodeLicenseInvalid, "License 缺少 payload 或签名")
		}
		payload, err := ParseCanonical(canonical)
		if err != nil {
			return nil, newErr(CodeLicenseInvalid, "License payload 解析失败")
		}
		return &ParsedDocument{
			Payload:      payload,
			PayloadBytes: []byte(canonical),
			SignatureHex: sigHex,
		}, nil
	}

	// JSON 格式（旧，兼容）：{format_version,payload,signature}
	var doc document
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, newErr(CodeLicenseInvalid, "License 文件不是合法 JSON")
	}
	if len(doc.Payload) == 0 {
		return nil, newErr(CodeLicenseInvalid, "License 缺少 payload")
	}
	if strings.TrimSpace(doc.Signature) == "" {
		return nil, newErr(CodeLicenseInvalid, "License 缺少 signature")
	}

	var p Payload
	if err := json.Unmarshal(doc.Payload, &p); err != nil {
		return nil, newErr(CodeLicenseInvalid, "License payload 解析失败")
	}

	return &ParsedDocument{
		Payload:      &p,
		PayloadBytes: doc.Payload,
		SignatureHex: doc.Signature,
	}, nil
}

// ParseCanonical 解析单行 License 的 canonical 载体（k=v&k=v）为 Payload。
func ParseCanonical(canonical string) (*Payload, error) {
	p := &Payload{
		ServiceQuotas:     ServiceQuotas{},
		AuthorizedModules: []string{},
		Features:          Features{},
	}
	for _, pair := range strings.Split(canonical, "&") {
		if pair == "" {
			continue
		}
		idx := strings.Index(pair, "=")
		if idx < 0 {
			return nil, newErr(CodeLicenseInvalid, "canonical 字段缺少 '='")
		}
		key := pair[:idx]
		val, err := url.QueryUnescape(pair[idx+1:])
		if err != nil {
			return nil, newErr(CodeLicenseInvalid, "canonical 字段值转义非法")
		}
		if err := setPayloadField(p, key, val); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func setPayloadField(p *Payload, key, val string) error {
	switch key {
	case "license_key":
		p.LicenseKey = val
	case "license_type":
		p.LicenseType = val
	case "customer":
		p.Customer = val
	case "machine_code":
		p.MachineCode = val
	case "machine_fp_version":
		_, err := fmt.Sscanf(val, "%d", &p.MachineFPVersion)
		if err != nil {
			return newErr(CodeLicenseInvalid, "machine_fp_version 非法")
		}
	case "issued_at":
		t, err := time.Parse(time.RFC3339, val)
		if err != nil {
			return newErr(CodeLicenseInvalid, "issued_at 非法")
		}
		p.IssuedAt = t
	case "not_before":
		if val != "" {
			t, err := time.Parse(time.RFC3339, val)
			if err != nil {
				return newErr(CodeLicenseInvalid, "not_before 非法")
			}
			p.NotBefore = t
		}
	case "expires_at":
		t, err := time.Parse(time.RFC3339, val)
		if err != nil {
			return newErr(CodeLicenseInvalid, "expires_at 非法")
		}
		p.ExpiresAt = t
	case "grace_days":
		_, err := fmt.Sscanf(val, "%d", &p.GraceDays)
		if err != nil {
			return newErr(CodeLicenseInvalid, "grace_days 非法")
		}
	case "max_services":
		_, err := fmt.Sscanf(val, "%d", &p.MaxServices)
		if err != nil {
			return newErr(CodeLicenseInvalid, "max_services 非法")
		}
	case "max_users":
		_, err := fmt.Sscanf(val, "%d", &p.MaxUsers)
		if err != nil {
			return newErr(CodeLicenseInvalid, "max_users 非法")
		}
	case "service_quotas":
		var m map[string]int
		if err := json.Unmarshal([]byte(val), &m); err != nil {
			return newErr(CodeLicenseInvalid, "service_quotas 非法")
		}
		p.ServiceQuotas = ServiceQuotas(m)
	case "authorized_modules":
		var arr []string
		if err := json.Unmarshal([]byte(val), &arr); err != nil {
			return newErr(CodeLicenseInvalid, "authorized_modules 非法")
		}
		p.AuthorizedModules = arr
	case "features":
		var m map[string]bool
		if err := json.Unmarshal([]byte(val), &m); err != nil {
			return newErr(CodeLicenseInvalid, "features 非法")
		}
		p.Features = Features(m)
	case "issuer":
		p.Issuer = val
	case "license_id":
		p.LicenseID = val
	case "nonce":
		p.Nonce = val
	case "sequence":
		_, err := fmt.Sscanf(val, "%d", &p.Sequence)
		if err != nil {
			return newErr(CodeLicenseInvalid, "sequence 非法")
		}
	case "limits":
		var m map[string]int
		if err := json.Unmarshal([]byte(val), &m); err != nil {
			return newErr(CodeLicenseInvalid, "limits 非法")
		}
		p.Limits = m
	}
	return nil
}

// Validate 校验 payload 内部一致性（不涉及签名与机器码）。
//
// 签名有效不代表内容合理：签发服务若有 bug，也可能签出
// "到期早于生效"这类授权，所以这里逐项兜住。
func (p *Payload) Validate() error {
	if p == nil {
		return newErr(CodeLicenseInvalid, "License 为空")
	}
	if strings.TrimSpace(p.LicenseKey) == "" {
		return newErr(CodeLicenseInvalid, "License 缺少 license_key")
	}
	if strings.TrimSpace(p.LicenseType) == "" {
		return newErr(CodeLicenseInvalid, "License 缺少 license_type")
	}
	if p.IssuedAt.IsZero() {
		return newErr(CodeLicenseInvalid, "License 缺少 issued_at")
	}
	if p.ExpiresAt.IsZero() {
		return newErr(CodeLicenseInvalid, "License 缺少 expires_at")
	}

	// NotBefore 允许缺省，视为与 IssuedAt 相同。
	if p.NotBefore.IsZero() {
		p.NotBefore = p.IssuedAt
	}
	if !p.ExpiresAt.After(p.NotBefore) {
		return newErr(CodeLicenseInvalid, "License 过期时间必须晚于生效时间")
	}
	if p.GraceDays < 0 || p.GraceDays > 365 {
		return newErr(CodeLicenseInvalid, "License 宽限天数超出允许范围（0-365）")
	}
	if p.MaxServices < 0 {
		return newErr(CodeLicenseInvalid, "License 服务种类上限不能为负数")
	}
	if p.MaxUsers < 0 {
		return newErr(CodeLicenseInvalid, "License 用户数上限不能为负数")
	}

	if p.MaxServices > 0 && len(p.ServiceQuotas) > p.MaxServices {
		return newErr(CodeLicenseInvalid, "License 声明的服务种类上限少于已列举配额的服务数")
	}
	for service, quota := range p.ServiceQuotas {
		if strings.TrimSpace(service) == "" {
			return newErr(CodeLicenseInvalid, "License 服务配额存在空服务名")
		}
		if quota < 0 {
			return newErr(CodeLicenseInvalid, "License 服务配额不能为负数")
		}
	}
	for _, m := range p.AuthorizedModules {

		if strings.TrimSpace(m) == "" {
			return newErr(CodeLicenseInvalid, "License 授权模块列表存在空值")
		}
	}
	return nil
}

// State 计算在 now 时刻的状态。
func (p *Payload) State(now time.Time) string {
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
		if p.ExpiresAt.Sub(now) <= time.Duration(ExpiringSoonDays)*24*time.Hour {
			return StateExpiringSoon
		}
		return StateActive
	}
	if p.GraceDays > 0 {
		graceEnd := p.ExpiresAt.AddDate(0, 0, p.GraceDays)
		if !now.After(graceEnd) {
			return StateGrace
		}
	}
	return StateExpired
}

// Usable 当前状态是否允许业务运行。
func (p *Payload) Usable(now time.Time) bool {
	switch p.State(now) {
	case StateActive, StateExpiringSoon, StateGrace:
		return true
	}
	return false
}

// DaysRemaining 距到期还有多少天（已过期为负）。
func (p *Payload) DaysRemaining(now time.Time) int {
	if p == nil || p.ExpiresAt.IsZero() {
		return 0
	}
	return int(p.ExpiresAt.Sub(now.UTC()).Hours() / 24)
}

// HasModule 是否授权某模块。
func (p *Payload) HasModule(moduleID string) bool {
	if p == nil {
		return false
	}
	for _, m := range p.AuthorizedModules {
		if m == moduleID {
			return true
		}
	}
	return false
}

// QuotaOf 返回某服务配额；authorized=false 表示该服务从未授权。
func (p *Payload) QuotaOf(service string) (quota int, authorized bool) {
	if p == nil {
		return 0, false
	}
	q, ok := p.ServiceQuotas[service]
	return q, ok
}

// HexToBytes 解析 hex 字符串（容忍 0x 前缀）。
func HexToBytes(s string) ([]byte, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "0x")
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, newErr(CodeLicenseInvalid, "signature 不是合法的 hex 字符串")
	}
	return b, nil
}

package license

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// singleLineSeparator 外层三段分隔符。
	singleLineSeparator = "|"
	// KeyValueSep 键值分隔符。
	KeyValueSep = "="
	// fieldSep 字段之间分隔符。
	fieldSep = "&"
)

// canonicalFieldOrder 签名载体固定字段顺序（一旦发布不可改）。
var canonicalFieldOrder = []string{
	"license_key",
	"license_type",
	"customer",
	"machine_code",
	"issued_at",
	"not_before",
	"expires_at",
	"grace_days",
	"max_services",
	"service_quotas",
	"max_users",
	"authorized_modules",
	"features",
	"issuer",
	"license_id",
	"nonce",
	"sequence",
	"limits",
	"machine_fp_version",
}

// CanonicalString 返回 v2 payload 的单行 canonical 载体（参与签名）。
func (p *PayloadV2) CanonicalString() (string, error) {
	vals := make([]string, 0, len(canonicalFieldOrder))
	for _, key := range canonicalFieldOrder {
		v, err := p.fieldValue(key)
		if err != nil {
			return "", err
		}
		// 扩展字段为空时不出现在 canonical 中，保证旧授权签名不变。
		if key == "sequence" && p.Sequence == 0 {
			continue
		}
		if key == "limits" && len(p.Limits) == 0 {
			continue
		}
		if key == "machine_fp_version" && p.MachineFPVersion == 0 {
			continue
		}
		if (key == "license_id" || key == "nonce") && v == "" {
			continue
		}
		vals = append(vals, key+KeyValueSep+v)
	}
	return strings.Join(vals, fieldSep), nil
}

func (p *PayloadV2) fieldValue(key string) (string, error) {
	switch key {
	case "license_key":
		return url.QueryEscape(p.LicenseKey), nil
	case "license_type":
		return url.QueryEscape(p.LicenseType), nil
	case "customer":
		return url.QueryEscape(p.Customer), nil
	case "machine_code":
		return url.QueryEscape(p.MachineCode), nil
	case "issued_at":
		return url.QueryEscape(jsonTime(p.IssuedAt)), nil
	case "not_before":
		return url.QueryEscape(jsonTime(p.NotBefore)), nil
	case "expires_at":
		return url.QueryEscape(jsonTime(p.ExpiresAt)), nil
	case "grace_days":
		return fmt.Sprint(p.GraceDays), nil
	case "max_services":
		return fmt.Sprint(p.MaxServices), nil
	case "service_quotas":
		b, err := json.Marshal(p.ServiceQuotas)
		if err != nil {
			return "", fmt.Errorf("序列化 service_quotas 失败: %w", err)
		}
		return url.QueryEscape(string(b)), nil
	case "max_users":
		return fmt.Sprint(p.MaxUsers), nil
	case "authorized_modules":
		b, err := json.Marshal(p.AuthorizedModules)
		if err != nil {
			return "", fmt.Errorf("序列化 authorized_modules 失败: %w", err)
		}
		return url.QueryEscape(string(b)), nil
	case "features":
		b, err := json.Marshal(p.Features)
		if err != nil {
			return "", fmt.Errorf("序列化 features 失败: %w", err)
		}
		return url.QueryEscape(string(b)), nil
	case "issuer":
		return url.QueryEscape(p.Issuer), nil
	case "license_id":
		return url.QueryEscape(p.LicenseID), nil
	case "nonce":
		return url.QueryEscape(p.Nonce), nil
	case "sequence":
		return fmt.Sprint(p.Sequence), nil
	case "limits":
		b, err := json.Marshal(p.Limits)
		if err != nil {
			return "", fmt.Errorf("序列化 limits 失败: %w", err)
		}
		return url.QueryEscape(string(b)), nil
	case "machine_fp_version":
		return fmt.Sprint(p.MachineFPVersion), nil
	default:
		return "", fmt.Errorf("未知 canonical 字段: %s", key)
	}
}

// UnmarshalCanonicalString 把 canonical 载体还原成 PayloadV2。
func UnmarshalCanonicalString(canonical string) (*PayloadV2, error) {
	p := &PayloadV2{
		ServiceQuotas:     ServiceQuotas{},
		AuthorizedModules: []string{},
		Features:          FeatureFlags{},
	}
	seen := map[string]bool{}
	if canonical == "" {
		return nil, fmt.Errorf("canonical 载体为空")
	}
	for _, pair := range strings.Split(canonical, fieldSep) {
		if pair == "" {
			continue
		}
		idx := strings.Index(pair, KeyValueSep)
		if idx < 0 {
			return nil, fmt.Errorf("canonical 字段缺少 '=': %q", pair)
		}
		key := pair[:idx]
		rawVal := pair[idx+1:]
		val, err := url.QueryUnescape(rawVal)
		if err != nil {
			return nil, fmt.Errorf("canonical 字段值转义非法: %s=%q", key, rawVal)
		}
		if err := p.setField(key, val); err != nil {
			return nil, err
		}
		seen[key] = true
	}

	for _, req := range []string{"license_key", "license_type", "issued_at", "expires_at"} {
		if !seen[req] {
			return nil, fmt.Errorf("canonical 载体缺少必需字段: %s", req)
		}
	}
	if p.NotBefore.IsZero() {
		p.NotBefore = p.IssuedAt
	}
	return p, nil
}

func (p *PayloadV2) setField(key, val string) error {
	switch key {
	case "license_key":
		p.LicenseKey = val
	case "license_type":
		p.LicenseType = val
	case "customer":
		p.Customer = val
	case "machine_code":
		p.MachineCode = val
	case "issued_at":
		t, err := parseCanonicalTime(val)
		if err != nil {
			return err
		}
		p.IssuedAt = t
	case "not_before":
		t, err := parseCanonicalTime(val)
		if err != nil {
			return err
		}
		p.NotBefore = t
	case "expires_at":
		t, err := parseCanonicalTime(val)
		if err != nil {
			return err
		}
		p.ExpiresAt = t
	case "grace_days":
		var v int
		if _, err := fmt.Sscanf(val, "%d", &v); err != nil {
			return fmt.Errorf("grace_days 非法: %q", val)
		}
		p.GraceDays = v
	case "max_services":
		var v int
		if _, err := fmt.Sscanf(val, "%d", &v); err != nil {
			return fmt.Errorf("max_services 非法: %q", val)
		}
		p.MaxServices = v
	case "max_users":
		var v int
		if _, err := fmt.Sscanf(val, "%d", &v); err != nil {
			return fmt.Errorf("max_users 非法: %q", val)
		}
		p.MaxUsers = v
	case "service_quotas":
		var m map[string]int
		if err := json.Unmarshal([]byte(val), &m); err != nil {
			return fmt.Errorf("service_quotas 非法: %w", err)
		}
		p.ServiceQuotas = ServiceQuotas(m)
	case "authorized_modules":
		var arr []string
		if err := json.Unmarshal([]byte(val), &arr); err != nil {
			return fmt.Errorf("authorized_modules 非法: %w", err)
		}
		p.AuthorizedModules = arr
	case "features":
		var m map[string]bool
		if err := json.Unmarshal([]byte(val), &m); err != nil {
			return fmt.Errorf("features 非法: %w", err)
		}
		p.Features = FeatureFlags(m)
	case "issuer":
		p.Issuer = val
	case "license_id":
		p.LicenseID = val
	case "nonce":
		p.Nonce = val
	case "sequence":
		var v int
		if _, err := fmt.Sscanf(val, "%d", &v); err != nil {
			return fmt.Errorf("sequence 非法: %q", val)
		}
		p.Sequence = v
	case "limits":
		var m map[string]int
		if err := json.Unmarshal([]byte(val), &m); err != nil {
			return fmt.Errorf("limits 非法: %w", err)
		}
		p.Limits = m
	case "machine_fp_version":
		var v int
		if _, err := fmt.Sscanf(val, "%d", &v); err != nil {
			return fmt.Errorf("machine_fp_version 非法: %q", val)
		}
		p.MachineFPVersion = v
	default:
		// 未知字段：为兼容未来新增字段，跳过。
	}
	return nil
}

func parseCanonicalTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, s)
}

// BuildSingleLineLicense 把 payload + 签名 hex 拼成一行 License。
//
// 结构：v2|<canonical>|<sigHex>。整行以 \n 结尾（文件格式）。
func BuildSingleLineLicense(p *PayloadV2, sigHex string) (string, error) {
	canonical, err := p.CanonicalString()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d%s%s%s%s\n",
		FormatVersionV2, singleLineSeparator, canonical,
		singleLineSeparator, sigHex), nil
}

// ParseSingleLineLicense 解析单行 License，返回 payload 与签名 hex。
//
// 不验签，只拆分；验签由调用方用返回的 canonical 与 sigHex 完成。
func ParseSingleLineLicense(line string) (*PayloadV2, string, string, error) {
	line = strings.TrimSpace(line)
	if line == "" {
		return nil, "", "", fmt.Errorf("License 内容为空")
	}
	parts := strings.Split(line, singleLineSeparator)
	if len(parts) != 3 {
		return nil, "", "", fmt.Errorf("License 不是合法的单行格式（期望 3 段，实际 %d 段）", len(parts))
	}
	if parts[0] != fmt.Sprint(FormatVersionV2) {
		return nil, "", "", fmt.Errorf("不支持的 License 格式版本: %s", parts[0])
	}
	canonical := parts[1]
	sigHex := parts[2]
	if canonical == "" || sigHex == "" {
		return nil, "", "", fmt.Errorf("License 缺少 payload 或签名")
	}
	payload, err := UnmarshalCanonicalString(canonical)
	if err != nil {
		return nil, "", "", err
	}
	return payload, canonical, sigHex, nil
}

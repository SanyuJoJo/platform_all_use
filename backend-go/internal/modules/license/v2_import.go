package license

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"backend-go/internal/exception"
	"backend-go/internal/models"
	"backend-go/pkg/licenseclient"
)

// coreVerifierAdapter 把带 context 的 CoreVerifier 适配成 SignatureVerifier。
//
// v2 的 VerifyLicenseDocument 只接受 (data, sig)，而 CoreVerifier 需要 ctx；
// 验签是本地子进程调用，5 秒超时足够，这里固定用 Background。
type coreVerifierAdapter struct {
	inner *licenseclient.CoreVerifier
}

// Verify 实现 license.SignatureVerifier。
func (a coreVerifierAdapter) Verify(data, signature []byte) (bool, error) {
	return a.inner.Verify(context.Background(), data, signature)
}

// IsV2Document 判断 License 文件是否 v2（format_version >= 2）。
//
// 只认显式版本号：不能靠"字段像不像"猜，否则 v1 文件被篡改一个字
// 就可能走进 v2 分支，得到一条毫无意义的错误信息。
func IsV2Document(content []byte) bool {
	trimmed := strings.TrimSpace(string(content))
	// 单行格式：v2|...
	if strings.HasPrefix(trimmed, "2|") {
		return true
	}
	var doc struct {
		FormatVersion int `json:"format_version"`
	}
	if err := json.Unmarshal(content, &doc); err != nil {
		return false
	}
	return doc.FormatVersion >= 2
}

// verifyV2Document 用产品侧公钥验签，并返回可直接交给 persistLicense 的 payload。
//
// 返回 map 而不是 PayloadV2：persistLicense 对 v1/v2 共用一套校验
// （类型白名单、时间逻辑、机器码、配额自洽），转换一次比复制一套校验更安全。
func (s *Service) verifyV2Document(content []byte) (map[string]interface{}, error) {
	pub := strings.TrimSpace(s.cfg.LicensePublicKey)
	if pub == "" {
		return nil, errors.New("未配置 License 公钥（PLATS_LICENSE_PUBLIC_KEY）")
	}
	if _, err := os.Stat(pub); err != nil {
		return nil, fmt.Errorf("License 公钥不可读: %w", err)
	}

	verifier := coreVerifierAdapter{
		inner: licenseclient.NewCoreVerifier(s.cfg.LicenseSignBin, pub),
	}
	payload, err := VerifyLicenseDocument(content, verifier)
	if err != nil {
		return nil, err
	}

	// 统一转成 map，让 persistLicense 的 v1/v2 共用校验继续生效。
	return normalizeV2PayloadMap(payload.ToMap()), nil
}

// normalizeV2PayloadMap 去掉"零值但会让 v1 校验误判"的字段。
//
//   - max_users=0 在 v2 里表示"不限"，但 v1 的 validateMaxUsers 认为
//     必须为正整数，因此为 0 时直接删除该键（语义等价于 null）。
//   - not_before 为零值时间（0001-01-01）时删除，否则会被解析成一个
//     早得离谱的生效时间。
func normalizeV2PayloadMap(m map[string]interface{}) map[string]interface{} {
	if m == nil {
		return nil
	}
	if v, ok := m["max_users"].(float64); ok && v == 0 {
		delete(m, "max_users")
	}
	if s, ok := m["not_before"].(string); ok {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || strings.HasPrefix(trimmed, "0001-01-01") {
			delete(m, "not_before")
		}
	}
	return m
}

// importContent 统一处理 v1(HMAC) 与 v2(SM2) 两种 License 文件。
//
// 顺序：
//  1. 先按 v1 验签（存量授权必须继续可用）；
//  2. v1 不通过且文件显式声明 v2 时，用公钥走 SM2 验签；
//  3. 两者都不通过才报签名错误。
func (s *Service) importContent(
	content []byte,
	operatorID uint,
	operatorName string,
) (*models.License, error) {
	// 单行格式（新）先判：v2|<canonical>|<sigHex>
	if strings.HasPrefix(strings.TrimSpace(string(content)), "2|") {
		v2Payload, v2err := s.verifyV2Document(content)
		if v2err != nil {
			return nil, exception.New(
				exception.CodeLicenseSignatureFailed,
				"License 签名验证失败："+v2err.Error(),
				400, nil,
			)
		}
		return s.persistLicense(v2Payload, operatorID, operatorName)
	}

	payload, signature, err := ParseLicenseContent(content)
	if err != nil {
		return nil, err
	}

	if valid, verr := VerifySignature(payload, signature, s.cfg.LicenseSecretKey); verr == nil && valid {
		return s.persistLicense(payload, operatorID, operatorName)
	}

	if !IsV2Document(content) {
		return nil, exception.New(
			exception.CodeLicenseSignatureFailed,
			"License 签名验证失败",
			400, nil,
		)
	}

	v2Payload, v2err := s.verifyV2Document(content)
	if v2err != nil {
		return nil, exception.New(
			exception.CodeLicenseSignatureFailed,
			"License 签名验证失败："+v2err.Error(),
			400, nil,
		)
	}
	return s.persistLicense(v2Payload, operatorID, operatorName)
}

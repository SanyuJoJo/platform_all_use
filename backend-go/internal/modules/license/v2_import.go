package license

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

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

// verifiedLicense 一份已通过验签的授权文件。
//
// RawDocument 是唯一事实来源：运行时必须重新验签，不能只信 DB 解析列。
type verifiedLicense struct {
	Payload     map[string]interface{}
	PayloadJSON []byte
	RawDocument []byte
	Signature   string
	Kid         string
	Format      int
	FileSHA256  string
	LicenseID   string
	Nonce       string
	Sequence    int64
}

// IsV2Document 判断 License 文件是否 v2（format_version >= 2）。
func IsV2Document(content []byte) bool {
	trimmed := strings.TrimSpace(string(content))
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

// IsSealedDocument 判断是否为密封格式（PLIC1 / PLRQ1）。
func IsSealedDocument(content []byte) bool {
	trimmed := strings.TrimSpace(string(content))
	return strings.HasPrefix(trimmed, "PLIC1.") ||
		strings.HasPrefix(trimmed, "PLIC1-") ||
		strings.HasPrefix(trimmed, "PLRQ1.") ||
		strings.HasPrefix(trimmed, "PLRQ1-")
}

// verifyV2Document 用产品侧公钥验签，返回可落库的 verifiedLicense。
func (s *Service) verifyV2Document(content []byte) (*verifiedLicense, error) {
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

	payloadMap := normalizeV2PayloadMap(payload.ToMap())
	seq, _ := asInt(payloadMap["sequence"])
	payloadJSON, err := json.Marshal(payloadMap)
	if err != nil {
		return nil, fmt.Errorf("序列化 payload 失败: %w", err)
	}
	return &verifiedLicense{
		Payload:     payloadMap,
		PayloadJSON: payloadJSON,
		RawDocument: content,
		Signature:   payload.Signature,
		Kid:         "",
		Format:      FormatVersionV2,
		FileSHA256:  sha256HexBytes(content),
		LicenseID:   payload.LicenseID,
		Nonce:       payload.Nonce,
		Sequence:    int64(seq),
	}, nil
}

// verifySealedDocument 解封 PLIC1 并转成统一 verifiedLicense。
func (s *Service) verifySealedDocument(content []byte) (*verifiedLicense, error) {
	payload, err := s.OpenSealedLicense(string(content))
	if err != nil {
		if errors.Is(err, ErrMachineCodeMismatch) {
			return nil, exception.New(exception.CodeLicenseMachineMismatch,
				"授权文件与本机机器码不匹配", 400, nil)
		}
		if errors.Is(err, ErrInstallIDMismatch) {
			return nil, exception.New(exception.CodeLicenseInstallMismatch,
				"授权文件与本机安装标识不匹配", 400, nil)
		}
		return nil, exception.New(
			exception.CodeLicenseDecryptFailed,
			"授权文件无效或与本机不匹配",
			400, nil,
		)
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("序列化 payload 失败: %w", err)
	}
	licenseID, _ := payload["license_id"].(string)
	nonce, _ := payload["nonce"].(string)
	seq, _ := asInt(payload["sequence"])
	return &verifiedLicense{
		Payload:     payload,
		PayloadJSON: payloadJSON,
		RawDocument: content,
		Signature:   "",
		Format:      3,
		FileSHA256:  sha256HexBytes(content),
		LicenseID:   licenseID,
		Nonce:       nonce,
		Sequence:    int64(seq),
	}, nil
}

// allowV1Import 是否允许导入 v1(HMAC) 旧格式。
//
// 只限制"新导入"；已落库的旧授权仍按兼容路径验签，避免升级后立即失效。
func (s *Service) allowV1Import() bool {
	return s != nil && s.cfg != nil && s.cfg.LicenseAllowV1 != nil && *s.cfg.LicenseAllowV1
}

// allowPlaintextV2Import 是否允许导入未密封的 v2 明文格式。
func (s *Service) allowPlaintextV2Import() bool {
	return s != nil && s.cfg != nil &&
		s.cfg.LicenseAllowPlaintextV2 != nil && *s.cfg.LicenseAllowPlaintextV2
}

// verifyRawDocument 按显式格式分派验签。
//
// 顺序：密封（未支持）→ v2 单行 → v1 HMAC → v2 JSON。
// 不靠"字段像不像"猜版本。
func (s *Service) verifyRawDocument(content []byte) (*verifiedLicense, error) {
	return s.verifyRawDocumentFor(content, false)
}

// verifyRawDocumentFor forImport=true 时额外执行格式开关策略。
func (s *Service) verifyRawDocumentFor(content []byte, forImport bool) (*verifiedLicense, error) {
	trimmed := strings.TrimSpace(string(content))
	if IsSealedDocument(content) {
		if strings.HasPrefix(trimmed, "PLRQ1.") || strings.HasPrefix(trimmed, "PLRQ1-") {
			return nil, exception.New(
				exception.CodeLicenseInvalidFile,
				"这是申请文件，不是授权文件",
				400, nil,
			)
		}
		return s.verifySealedDocument(content)
	}
	if strings.HasPrefix(trimmed, "2|") {
		if forImport && !s.allowPlaintextV2Import() {
			return nil, exception.New(
				exception.CodeLicenseVersionUnsupported,
				"已禁用明文 v2 授权导入，请使用密封格式（PLIC1）",
				400, nil,
			)
		}
		return s.verifyV2Document(content)
	}

	payload, signature, err := ParseLicenseContent(content)
	if err != nil {
		return nil, err
	}
	// 明文 v2 JSON 也由 ParseLicenseContent 成功解析，先按版本分流。
	if IsV2Document(content) {
		if forImport && !s.allowPlaintextV2Import() {
			return nil, exception.New(
				exception.CodeLicenseVersionUnsupported,
				"已禁用明文 v2 授权导入，请使用密封格式（PLIC1）",
				400, nil,
			)
		}
		return s.verifyV2Document(content)
	}
	if forImport && !s.allowV1Import() {
		return nil, exception.New(
			exception.CodeLicenseVersionUnsupported,
			"已禁用 v1 授权导入，请升级到密封格式（PLIC1）",
			400, nil,
		)
	}
	if valid, verr := VerifySignature(payload, signature, s.cfg.LicenseSecretKey); verr == nil && valid {
		payloadJSON, _ := json.Marshal(payload)
		return &verifiedLicense{
			Payload:     payload,
			PayloadJSON: payloadJSON,
			RawDocument: content,
			Signature:   signature,
			Format:      FormatVersionV1,
			FileSHA256:  sha256HexBytes(content),
		}, nil
	}

	if !IsV2Document(content) {
		return nil, exception.New(
			exception.CodeLicenseSignatureFailed,
			"授权文件签名验证失败",
			400, nil,
		)
	}
	if forImport && !s.allowPlaintextV2Import() {
		return nil, exception.New(
			exception.CodeLicenseVersionUnsupported,
			"已禁用明文 v2 授权导入，请使用密封格式（PLIC1）",
			400, nil,
		)
	}
	return s.verifyV2Document(content)
}

// verifyStoredLicense 运行时重新验签 DB 中的授权原文。
//
// 旧记录没有原文时返回 nil（兼容），但调用方应记录告警。
func (s *Service) verifyStoredLicense(lic *models.License) (*verifiedLicense, error) {
	if lic == nil {
		return nil, nil
	}
	if strings.TrimSpace(lic.EnvelopeText) == "" {
		return nil, nil
	}
	v, err := s.verifyRawDocument([]byte(lic.EnvelopeText))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(lic.LicenseKey) != "" && v.Payload != nil {
		if key, _ := v.Payload["license_key"].(string); key != lic.LicenseKey {
			return nil, exception.New(
				exception.CodeLicenseInvalidFile,
				"授权文件与数据库记录不匹配", 400, nil)
		}
	}
	return v, nil
}

// normalizeV2PayloadMap 去掉"零值但会让 v1 校验误判"的字段。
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

// importContent 统一处理 v1(HMAC)、v2(SM2)、v3(密封) 授权文件。
func (s *Service) importContent(
	content []byte,
	operatorID uint,
	operatorName string,
) (*models.License, error) {
	verified, err := s.verifyRawDocumentFor(content, true)
	if err != nil {
		return nil, err
	}
	return s.persistLicense(verified, operatorID, operatorName)
}

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// newNonce 生成 128 bit 随机数（hex）。
func newNonce() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return sha256HexBytes([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))[:32]
	}
	return hex.EncodeToString(b)
}

// licenseIDFor 为旧格式生成稳定的本地授权 ID。
//
// 新签发应使用 UUIDv7；旧文件没有 license_id 时用 license_key 派生，
// 保证同一份授权重复导入得到同一个 ID。
func licenseIDFor(licenseKey string, now time.Time) string {
	sum := sha256.Sum256([]byte("plats-license-id-v1|" + licenseKey))
	return hex.EncodeToString(sum[:16])
}

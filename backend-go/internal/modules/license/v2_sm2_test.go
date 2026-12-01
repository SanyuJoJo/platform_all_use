package license

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// sm2Signer 用外部 license_sign 二进制实现 SignatureVerifier，
// 让 Go 侧校验逻辑与实际 C 工具闭环验证。
type sm2Signer struct {
	bin string
	pub string
}

func (s *sm2Signer) Verify(data, sig []byte) (bool, error) {
	dir, err := os.MkdirTemp("", "licverify")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)

	dataPath := filepath.Join(dir, "data")
	sigPath := filepath.Join(dir, "sig")
	if err := os.WriteFile(dataPath, data, 0o600); err != nil {
		return false, err
	}
	if err := os.WriteFile(sigPath, sig, 0o600); err != nil {
		return false, err
	}

	cmd := exec.Command(s.bin, "verify",
		"--pub", s.pub, "--in", dataPath, "--sig", sigPath)
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 5 {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// signPayload 用私钥对 canonical 字节签名，返回 DER 签名。
func signPayload(t *testing.T, bin, key, canonical string) []byte {
	t.Helper()
	dir := t.TempDir()
	canonPath := filepath.Join(dir, "canonical.json")
	if err := os.WriteFile(canonPath, []byte(canonical), 0o600); err != nil {
		t.Fatal(err)
	}
	sigPath := filepath.Join(dir, "sig.der")
	out, err := exec.Command(bin, "sign",
		"--key", key, "--in", canonPath, "--out", sigPath).CombinedOutput()
	if err != nil {
		t.Fatalf("签名失败: %v\n%s", err, out)
	}
	sig, err := os.ReadFile(sigPath)
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

// buildSignedDocument 生成 v2 License 文档。
//
// payload 用 json.Marshal 产出（外层容器读取），
// signature 为对 canonical 字节的 SM2 签名（hex）。
func buildSignedDocument(t *testing.T, p *PayloadV2, sig []byte) []byte {
	t.Helper()
	doc := map[string]interface{}{
		"format_version": FormatVersionV2,
		"payload":        p,
		"signature":      hex.EncodeToString(sig),
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal doc: %v", err)
	}
	return raw
}

// TestVerifyLicenseDocumentWithSM2 真实 C 工具的端到端验签。
//
// 环境变量：LICENSE_SIGN_BIN / LICENSE_SIGN_PUB / LICENSE_SIGN_KEY
func TestVerifyLicenseDocumentWithSM2(t *testing.T) {
	bin := os.Getenv("LICENSE_SIGN_BIN")
	pub := os.Getenv("LICENSE_SIGN_PUB")
	key := os.Getenv("LICENSE_SIGN_KEY")
	if bin == "" || pub == "" || key == "" {
		t.Skip("未设置 LICENSE_SIGN_*，跳过 SM2 端到端测试")
	}

	payload := &PayloadV2{
		LicenseKey:        "LIC-TEST-001",
		LicenseType:       "standard",
		Customer:          "ACME",
		MachineCode:       "AABBCCDD",
		IssuedAt:          time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC),
		NotBefore:         time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC),
		ExpiresAt:         time.Date(2027, 5, 29, 0, 0, 0, 0, time.UTC),
		GraceDays:         7,
		MaxServices:       2,
		ServiceQuotas:     ServiceQuotas{"ssl_proxy": 5, "tcps_proxy": 2},
		MaxUsers:          50,
		AuthorizedModules: []string{"ssl_proxy"},
		Features:          FeatureFlags{"ha": true},
		Issuer:            "license-server",
	}

	canonical, err := payload.Canonical()
	if err != nil || canonical == "" {
		t.Fatalf("canonical: %v %q", err, canonical)
	}
	t.Logf("canonical = %s", canonical)

	sig := signPayload(t, bin, key, canonical)
	verifier := &sm2Signer{bin: bin, pub: pub}

	got, err := VerifyLicenseDocument(buildSignedDocument(t, payload, sig), verifier)
	if err != nil {
		t.Fatalf("验签应通过，却失败: %v", err)
	}
	if got.LicenseKey != payload.LicenseKey || got.MaxUsers != 50 {
		t.Errorf("解析结果不符: %+v", got)
	}

	// 篡改 max_users 但沿用原签名 → 必须失败
	tampered := *payload
	tampered.MaxUsers = 999
	_, err = VerifyLicenseDocument(buildSignedDocument(t, &tampered, sig), verifier)
	if err == nil {
		t.Fatal("篡改后验签应失败，却通过了")
	}
	t.Logf("篡改被正确拒绝: %v", err)
}

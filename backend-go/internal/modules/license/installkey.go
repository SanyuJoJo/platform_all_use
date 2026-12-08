package license

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"backend-go/pkg/licensecodec"
)

// installIdentity 本机安装密钥与标识。
type installIdentity struct {
	PrivPEM   []byte
	PubPEM    []byte
	InstallID string
	Recipient string // SM3(pub) 短指纹
	FPVersion int
}

type installMeta struct {
	FPVersion int `json:"fp_version"`
}

// ensureInstallIdentity 读取或首次生成安装密钥对。
//
// 当前实现使用 0600 文件；后续可替换为 TPM/DPAPI/keyring。
func (s *Service) ensureInstallIdentity() (*installIdentity, error) {
	if s == nil || s.cfg == nil {
		return nil, fmt.Errorf("License 配置为空")
	}
	dir := strings.TrimSpace(s.cfg.LicenseInstallDir)
	if dir == "" {
		return nil, fmt.Errorf("未配置安装密钥目录")
	}
	privPath := filepath.Join(dir, "install_priv.pem")
	pubPath := filepath.Join(dir, "install_pub.pem")
	metaPath := filepath.Join(dir, "install_meta.json")

	priv, privErr := os.ReadFile(privPath)
	pub, pubErr := os.ReadFile(pubPath)
	if privErr == nil && pubErr == nil && len(priv) > 0 && len(pub) > 0 {
		version := 1
		if b, err := os.ReadFile(metaPath); err == nil {
			var m installMeta
			if json.Unmarshal(b, &m) == nil && m.FPVersion > 0 {
				version = m.FPVersion
			}
		}
		return s.identityFromKey(priv, pub, version)
	}
	if privErr == nil || pubErr == nil {
		return nil, fmt.Errorf("安装密钥不完整，请恢复或删除后重新生成")
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建安装密钥目录失败: %w", err)
	}
	bin := strings.TrimSpace(s.cfg.LicenseSignBin)
	if bin == "" {
		return nil, fmt.Errorf("未配置 license_core 路径")
	}
	cmd := exec.CommandContext(context.Background(), bin, "keygen", "--out", privPath, "--pub-out", pubPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("生成安装密钥失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	_ = os.Chmod(privPath, 0o600)
	_ = os.Chmod(pubPath, 0o644)
	metaBytes, _ := json.Marshal(installMeta{FPVersion: DefaultMachineFPVersion})
	_ = os.WriteFile(metaPath, metaBytes, 0o600)

	priv, err := os.ReadFile(privPath)
	if err != nil {
		return nil, err
	}
	pub, err = os.ReadFile(pubPath)
	if err != nil {
		return nil, err
	}
	return s.identityFromKey(priv, pub, DefaultMachineFPVersion)
}

func (s *Service) identityFromKey(priv, pub []byte, version int) (*installIdentity, error) {
	machine := GetMachineCodeForVersion(version)
	idData := []byte("plats-install-v1|" + string(pub) + "|" + machine)
	sum := s.sm3(idData)
	if len(sum) != 32 {
		return nil, fmt.Errorf("SM3 不可用，无法计算 install_id")
	}
	ridSum := s.sm3(pub)
	if len(ridSum) != 32 {
		return nil, fmt.Errorf("SM3 不可用，无法计算安装指纹")
	}
	return &installIdentity{
		PrivPEM:   priv,
		PubPEM:    pub,
		InstallID: strings.ToUpper(hex.EncodeToString(sum[:8])),
		Recipient: strings.ToUpper(hex.EncodeToString(ridSum[:8])),
		FPVersion: version,
	}, nil
}

func (s *Service) sm3(data []byte) []byte {
	cc := licensecodec.NewCoreCrypto(s.cfg.LicenseSignBin, "", "", "")
	return cc.SM3(data)
}

// CurrentMachineCode 返回本机当前安装身份对应的机器码。
//
// 新安装使用 v3 复合指纹；旧安装沿用 install_meta.json 记录的版本，
// 避免升级后机器码变化导致存量授权失效。
func (s *Service) CurrentMachineCode() string {
	if id, err := s.ensureInstallIdentity(); err == nil && id != nil {
		return GetMachineCodeForVersion(id.FPVersion)
	}
	return GetMachineCode()
}

func (s *Service) installIDFor(pub []byte, version int) (string, error) {
	machine := GetMachineCodeForVersion(version)
	sum := s.sm3([]byte("plats-install-v1|" + string(pub) + "|" + machine))
	if len(sum) != 32 {
		return "", fmt.Errorf("SM3 不可用")
	}
	return strings.ToUpper(hex.EncodeToString(sum[:8])), nil
}

// MachineRequestResult 申请文件结果。
type MachineRequestResult struct {
	Content     string `json:"content"`
	Filename    string `json:"filename"`
	Format      string `json:"format"`
	MachineCode string `json:"machine_code"`
	FPVersion   int    `json:"fp_version"`
	InstallID   string `json:"install_id"`
	Recipient   string `json:"recipient"`
	Hostname    string `json:"hostname"`
}

// BuildMachineRequest 生成申请文件：优先 PLRQ1，未配置厂商加密公钥时由 handler 回退旧格式。
func (s *Service) BuildMachineRequest() (*MachineRequestResult, error) {
	if s == nil || s.cfg == nil {
		return nil, fmt.Errorf("License 配置为空")
	}
	vendorPubPath := strings.TrimSpace(s.cfg.LicenseVendorEncPub)
	if vendorPubPath == "" {
		return nil, fmt.Errorf("未配置厂商加密公钥")
	}
	vendorPub, err := os.ReadFile(vendorPubPath)
	if err != nil {
		return nil, fmt.Errorf("读取厂商加密公钥失败: %w", err)
	}
	id, err := s.ensureInstallIdentity()
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	nonce := randomHex(16)
	now := time.Now().UTC()
	payload := map[string]any{
		"schema":       "plats-request/v2",
		"machine_code": GetMachineCodeForVersion(id.FPVersion),
		"fp_version":   int64(id.FPVersion),
		"install_id":   id.InstallID,
		"install_pub":  string(id.PubPEM),
		"hostname":     host,
		"arch":         runtime.GOARCH,
		"platform":     runtime.GOOS + "/" + runtime.GOARCH,
		"components":   map[string]any{},
		"created_at":   now.Format(time.RFC3339),
		"nonce":        nonce,
	}
	cc := licensecodec.NewCoreCrypto(s.cfg.LicenseSignBin, filepath.Join(s.cfg.LicenseInstallDir, "install_priv.pem"), "", "")
	text, err := licensecodec.SealRequest(context.Background(), cc, payload,
		"install-"+id.Recipient, s.cfg.LicenseEncKid, vendorPub, id.PubPEM, nonce, now.Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	return &MachineRequestResult{
		Content: text, Filename: "license-request-" + id.Recipient + ".plrq",
		Format: "plrq1", MachineCode: GetMachineCodeForVersion(id.FPVersion),
		FPVersion: id.FPVersion, InstallID: id.InstallID,
		Recipient: id.Recipient, Hostname: host,
	}, nil
}

// ParseMachineRequest 解封 PLRQ1；非密封返回 nil,false。
func (s *Service) ParseMachineRequest(raw string) (map[string]any, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "PLRQ1.") && !strings.HasPrefix(trimmed, "PLRQ1-") {
		return nil, false, nil
	}
	privPath := strings.TrimSpace(s.cfg.LicenseVendorEncPriv)
	if privPath == "" {
		return nil, true, fmt.Errorf("未配置厂商加密私钥，无法解申请")
	}
	var vendorPub []byte
	if p := strings.TrimSpace(s.cfg.LicenseVendorEncPub); p != "" {
		vendorPub, _ = os.ReadFile(p)
	}
	cc := licensecodec.NewCoreCrypto(s.cfg.LicenseSignBin, "", "", privPath)
	payload, _, err := licensecodec.OpenRequest(context.Background(), cc, trimmed, vendorPub)
	return payload, true, err
}

// 密封授权绑定校验的哨兵错误：便于上层映射为 50006/50021，而不是笼统的 50026。
var (
	ErrInstallIDMismatch   = errors.New("安装标识不匹配")
	ErrMachineCodeMismatch = errors.New("机器码不匹配")
)

// OpenSealedLicense 解封 PLIC1 并校验安装/机器绑定。
func (s *Service) OpenSealedLicense(text string) (map[string]any, error) {
	id, err := s.ensureInstallIdentity()
	if err != nil {
		return nil, err
	}
	pubPath := strings.TrimSpace(s.cfg.LicensePublicKey)
	if pubPath == "" {
		return nil, fmt.Errorf("未配置 License 公钥")
	}
	cc := licensecodec.NewCoreCrypto(s.cfg.LicenseSignBin, "", pubPath,
		filepath.Join(s.cfg.LicenseInstallDir, "install_priv.pem"))
	payload, _, err := licensecodec.OpenLicense(context.Background(), cc, text, id.PubPEM)
	if err != nil {
		return nil, err
	}
	version, _ := asInt(payload["machine_fp_version"])
	if version <= 0 {
		version = 1
	}
	expectedInstallID, err := s.installIDFor(id.PubPEM, version)
	if err != nil {
		return nil, err
	}
	if v, _ := payload["install_id"].(string); v != "" && !strings.EqualFold(v, expectedInstallID) {
		return nil, ErrInstallIDMismatch
	}
	if v, _ := payload["machine_code"].(string); v != "" && v != GetMachineCodeForVersion(version) {
		return nil, ErrMachineCodeMismatch
	}
	return payload, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

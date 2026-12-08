package licensecodec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCoreCryptoIntegration 需要真实 license_core；通过环境变量启用：
//
//	LICENSE_CORE_BIN=/path/to/license_core
//	LICENSE_CORE_LIB=/path/to/tongsuo/libs  (可选，设置 LD_LIBRARY_PATH)
func TestCoreCryptoIntegration(t *testing.T) {
	bin := strings.TrimSpace(os.Getenv("LICENSE_CORE_BIN"))
	if bin == "" {
		t.Skip("LICENSE_CORE_BIN 未设置，跳过真实密码学集成测试")
	}
	dir := t.TempDir()
	priv := filepath.Join(dir, "priv.pem")
	pub := filepath.Join(dir, "pub.pem")
	cmd := exec.Command(bin, "keygen", "--out", priv, "--pub-out", pub)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("keygen: %v: %s", err, out)
	}
	pubPEM, err := os.ReadFile(pub)
	if err != nil {
		t.Fatal(err)
	}

	sealer := NewCoreCrypto(bin, priv, pub, "")
	opener := NewCoreCrypto(bin, "", pub, priv)
	ctx := context.Background()

	payload := map[string]any{
		"schema":     "plats-license/v3",
		"license_id": "0193",
		"expires_at": "2027-12-01T00:00:00Z",
		"modules":    []any{"ssl_proxy"},
	}
	text, err := SealLicense(ctx, sealer, payload,
		"lic-2026-01", "install-A1B2", pubPEM, "0193", "n1",
		"2026-12-01T00:00:00Z", "2027-12-01T00:00:00Z")
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	got, h, err := OpenLicense(ctx, opener, text, pubPEM)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got["license_id"] != "0193" || h.SignKid != "lic-2026-01" {
		t.Fatalf("unexpected: %#v %#v", got, h)
	}
}

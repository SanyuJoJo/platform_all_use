package license_server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"backend-go/pkg/licensecodec"
)

// TestSealedIssueIntegration 需要真实 license_core：
//
//	LICENSE_CORE_BIN=/path/to/license_core
func TestSealedIssueIntegration(t *testing.T) {
	bin := os.Getenv("LICENSE_CORE_BIN")
	if bin == "" {
		t.Skip("LICENSE_CORE_BIN 未设置")
	}
	dir := t.TempDir()
	signPriv := filepath.Join(dir, "sign_priv.pem")
	signPub := filepath.Join(dir, "sign_pub.pem")
	if out, err := exec.Command(bin, "keygen", "--out", signPriv, "--pub-out", signPub).CombinedOutput(); err != nil {
		t.Fatalf("vendor keygen: %v: %s", err, out)
	}
	installPriv := filepath.Join(dir, "install_priv.pem")
	installPubPath := filepath.Join(dir, "install_pub.pem")
	if out, err := exec.Command(bin, "keygen", "--out", installPriv, "--pub-out", installPubPath).CombinedOutput(); err != nil {
		t.Fatalf("install keygen: %v: %s", err, out)
	}
	installPub, err := os.ReadFile(installPubPath)
	if err != nil {
		t.Fatal(err)
	}

	svc := NewService(setupDB(t), &fakeSigner{})
	svc.EnableSealing(bin, signPriv, "lic-2026-01", "enc-2026-01")

	req := sampleIssueRequest()
	req.InstallPub = string(installPub)
	req.InstallID = "INS-TEST"
	res, err := svc.Issue(context.Background(), req, "tester")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if res.Format != "plic1" {
		t.Fatalf("format = %q, want plic1", res.Format)
	}
	if len(res.Content) < 6 || string(res.Content[:6]) != "PLIC1." {
		preview := string(res.Content)
		if len(preview) > 12 {
			preview = preview[:12]
		}
		t.Fatalf("not sealed: %q", preview)
	}

	cc := licensecodec.NewCoreCrypto(bin, "", signPub, installPriv)
	payload, header, err := licensecodec.OpenLicense(context.Background(), cc, string(res.Content), installPub)
	if err != nil {
		t.Fatalf("open sealed: %v", err)
	}
	if header.SignKid != "lic-2026-01" {
		t.Fatalf("kid = %q", header.SignKid)
	}
	if payload["install_id"] != "INS-TEST" {
		t.Fatalf("install_id = %v", payload["install_id"])
	}
	if v, _ := payload["license_key"].(string); v == "" {
		t.Fatal("license_key missing")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

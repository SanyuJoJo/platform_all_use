package license

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"backend-go/internal/config"
	"backend-go/pkg/licensecodec"
)

// TestSealedImportIntegration 需要真实 license_core：
//
//	LICENSE_CORE_BIN=/path/to/license_core
func TestSealedImportIntegration(t *testing.T) {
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
	pubPEM, err := os.ReadFile(signPub)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		LicenseSignBin:    bin,
		LicensePublicKey:  signPub,
		LicenseInstallDir: filepath.Join(dir, "install"),
		LicenseSignKid:    "lic-2026-01",
		LicenseEncKid:     "enc-2026-01",
	}
	db := setupTestDB(t)
	svc := NewService(db, cfg)

	id, err := svc.ensureInstallIdentity()
	if err != nil {
		t.Fatalf("install identity: %v", err)
	}

	now := time.Now().UTC()
	payload := map[string]any{
		"license_key":        "LIC-SEALED-001",
		"license_type":       "enterprise",
		"customer":           "ACME",
		"machine_code":       GetMachineCodeForVersion(id.FPVersion),
		"machine_fp_version": int64(id.FPVersion),
		"issued_at":          now.Format(time.RFC3339),
		"not_before":         now.Format(time.RFC3339),
		"expires_at":         now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
		"grace_days":         int64(7),
		"max_services":       int64(4),
		"service_quotas":     map[string]any{"ssl_proxy": int64(10)},
		"max_users":          int64(200),
		"authorized_modules": []any{"ssl_proxy", "tcps_proxy"},
		"features":           map[string]any{"audit_export": true},
		"issuer":             "plats-license-center",
		"license_id":         "0193-sealed",
		"nonce":              "n-sealed",
		"install_id":         id.InstallID,
	}
	sealer := licensecodec.NewCoreCrypto(bin, signPriv, signPub, "")
	text, err := licensecodec.SealLicense(context.Background(), sealer, payload,
		"lic-2026-01", "install-"+id.Recipient, id.PubPEM,
		"0193-sealed", "n-sealed", now.Format(time.RFC3339), now.Add(365*24*time.Hour).Format(time.RFC3339))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}

	lic, err := svc.ImportLicense([]byte(text), 0, "")
	if err != nil {
		t.Fatalf("import sealed: %v", err)
	}
	if lic.LicenseKey != "LIC-SEALED-001" || lic.FormatVersion != 3 {
		t.Fatalf("unexpected license: %+v", lic)
	}
	status, err := svc.GetLicenseStatus()
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !status.IsValid || status.State != string(StateActive) {
		t.Fatalf("sealed license should be active: %+v", status)
	}
	_ = pubPEM
}

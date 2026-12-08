package license_server

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"backend-go/pkg/licensecodec"
)

// TestGenerateCRLSignatureIntegration 需要真实 license_core。
func TestGenerateCRLSignatureIntegration(t *testing.T) {
	bin := os.Getenv("LICENSE_CORE_BIN")
	if bin == "" {
		t.Skip("LICENSE_CORE_BIN 未设置")
	}
	dir := t.TempDir()
	signPriv := filepath.Join(dir, "sign_priv.pem")
	signPub := filepath.Join(dir, "sign_pub.pem")
	if out, err := exec.Command(bin, "keygen", "--out", signPriv, "--pub-out", signPub).CombinedOutput(); err != nil {
		t.Fatalf("keygen: %v: %s", err, out)
	}
	svc := NewService(setupDB(t), &fakeSigner{})
	svc.EnableSealing(bin, signPriv, "lic-2026-01", "enc-2026-01")
	ctx := context.Background()

	res, err := svc.Issue(ctx, sampleIssueRequest(), "tester")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Revoke(ctx, res.LicenseKey, "test", "tester"); err != nil {
		t.Fatal(err)
	}
	crl, err := svc.GenerateCRL(ctx, "tester")
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := crlCanonical(&crl.Document)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(crl.Signature)
	if err != nil {
		t.Fatal(err)
	}
	data := append([]byte(crlDomain), canonical...)
	cc := licensecodec.NewCoreCrypto(bin, "", signPub, "")
	ok, err := cc.Verify(ctx, "", data, sig)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !ok {
		t.Fatal("CRL signature should verify")
	}
}

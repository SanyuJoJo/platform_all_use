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

func TestIssueTimeToken(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	ctx := context.Background()
	res, err := svc.Issue(ctx, sampleIssueRequest(), "tester")
	if err != nil {
		t.Fatal(err)
	}
	token, err := svc.IssueTimeToken(ctx, TimeTokenRequest{
		LicenseKey:  res.LicenseKey,
		MachineCode: "MACHINE-A",
		InstallID:   "INS-T",
		Nonce:       "nonce-1",
	})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	if token.Document.Schema != "plats-time-token/v1" ||
		token.Document.LicenseKey != res.LicenseKey ||
		token.Document.Nonce != "nonce-1" {
		t.Fatalf("unexpected token: %+v", token.Document)
	}
	if !token.Document.ExpiresAt.After(token.Document.IssuedAt) {
		t.Fatal("expiry must be after issued_at")
	}
	if token.Signature == "" {
		t.Fatal("signature empty")
	}
}

func TestTimeTokenSignatureIntegration(t *testing.T) {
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
	token, err := svc.IssueTimeToken(ctx, TimeTokenRequest{
		LicenseKey: res.LicenseKey, MachineCode: "MACHINE-A",
		InstallID: "INS-T", Nonce: "nonce-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := canonicalTimeTokenDoc(&token.Document)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(token.Signature)
	if err != nil {
		t.Fatal(err)
	}
	data := append([]byte(timeTokenDomain), canonical...)
	cc := licensecodec.NewCoreCrypto(bin, "", signPub, "")
	ok, err := cc.Verify(ctx, "", data, sig)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !ok {
		t.Fatal("time token signature should verify")
	}
}

package license_server

import (
	"context"
	"testing"
)

func TestGenerateCRL(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	ctx := context.Background()

	res, err := svc.Issue(ctx, sampleIssueRequest(), "tester")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Revoke(ctx, res.LicenseKey, "test", "tester"); err != nil {
		t.Fatal(err)
	}

	crl1, err := svc.GenerateCRL(ctx, "tester")
	if err != nil {
		t.Fatalf("generate crl: %v", err)
	}
	if crl1.Document.Version != 1 {
		t.Fatalf("version = %d, want 1", crl1.Document.Version)
	}
	if len(crl1.Document.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(crl1.Document.Entries))
	}
	if crl1.Document.Entries[0].LicenseKey != res.LicenseKey {
		t.Fatalf("license key mismatch")
	}
	if crl1.Signature == "" {
		t.Fatal("signature empty")
	}

	cur, err := svc.CurrentCRL()
	if err != nil {
		t.Fatal(err)
	}
	if cur.Document.Version != crl1.Document.Version {
		t.Fatalf("current version = %d, want %d", cur.Document.Version, crl1.Document.Version)
	}

	crl2, err := svc.GenerateCRL(ctx, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if crl2.Document.Version != 2 {
		t.Fatalf("version = %d, want 2", crl2.Document.Version)
	}
}

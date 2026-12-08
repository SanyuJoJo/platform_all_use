package license_server

import (
	"context"
	"testing"
	"time"
)

func TestRenewIncrementsSequence(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	ctx := context.Background()
	res, err := svc.Issue(ctx, sampleIssueRequest(), "tester")
	if err != nil {
		t.Fatal(err)
	}
	if res.Record.Sequence != 1 {
		t.Fatalf("issue sequence = %d, want 1", res.Record.Sequence)
	}
	renewed, err := svc.Renew(ctx, res.LicenseKey, time.Now().UTC().Add(400*24*time.Hour), nil, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Record.Sequence != 2 {
		t.Fatalf("renew sequence = %d, want 2", renewed.Record.Sequence)
	}
	rebound, err := svc.Rebind(ctx, res.LicenseKey, "MACHINE-B", "tester", "", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if rebound.Record.Sequence != 3 {
		t.Fatalf("rebind sequence = %d, want 3", rebound.Record.Sequence)
	}
}

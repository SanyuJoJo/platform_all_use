package license

import (
	"testing"
	"time"

	"backend-go/internal/models"
)

func TestRejectSequenceDowngrade(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(db, nil)
	now := time.Now().UTC()
	base := map[string]interface{}{
		"license_key":  "LIC-SEQ",
		"license_type": "enterprise",
		"license_id":   "LID-SEQ",
		"issued_at":    now.Format(time.RFC3339),
		"expires_at":   now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
	}
	mk := func(seq int) *verifiedLicense {
		p := map[string]interface{}{}
		for k, v := range base {
			p[k] = v
		}
		p["sequence"] = float64(seq)
		return &verifiedLicense{
			Payload: p, PayloadJSON: []byte(`{}`), RawDocument: []byte("seq"),
			Format: 2, Sequence: int64(seq), LicenseID: "LID-SEQ",
		}
	}
	if _, err := svc.persistLicense(mk(2), 0, ""); err != nil {
		t.Fatalf("first import: %v", err)
	}
	var st models.LicenseState
	if err := db.First(&st, 1).Error; err != nil {
		t.Fatalf("sequence state not saved: %v", err)
	}
	if _, err := svc.persistLicense(mk(1), 0, ""); err == nil {
		t.Fatal("lower sequence should be rejected")
	}
	// 删除历史行后，序号状态仍应拒绝降级。
	if err := db.Where("1 = 1").Delete(&models.License{}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.persistLicense(mk(1), 0, ""); err == nil {
		t.Fatal("lower sequence after deleting license row should be rejected")
	}
}

package license

import (
	"errors"
	"testing"
	"time"

	"backend-go/internal/exception"
	"backend-go/internal/models"
)

// TestClockRollbackDoesNotReviveExpired 过期后回拨时间不能复活授权。
func TestClockRollbackDoesNotReviveExpired(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expires := t0.Add(30 * 24 * time.Hour)

	// 授权已在 2026-01-31 过期；水位记到 2026-06-01。
	fake := NewFakeClock(t0.Add(150 * 24 * time.Hour))
	fake.SetWatermark(t0.Add(150 * 24 * time.Hour))
	// 攻击者把系统时间回拨到 2026-01-10（授权有效期内）。
	fake.SetWall(t0.Add(9 * 24 * time.Hour))

	db := setupTestDB(t)
	svc := NewService(db, nil)
	svc.SetClock(fake)

	lic := models.License{
		LicenseKey:  "LIC-ROLLBACK",
		LicenseType: "enterprise",
		IssuedAt:    t0,
		ExpiresAt:   expires,
		IsActive:    1,
	}
	if err := db.Create(&lic).Error; err != nil {
		t.Fatalf("create license: %v", err)
	}

	status, err := svc.GetLicenseStatus()
	if err != nil {
		t.Fatalf("GetLicenseStatus: %v", err)
	}
	if status.State != string(StateExpired) {
		t.Fatalf("回拨后状态应为 expired，实际 %s", status.State)
	}
	if status.IsValid {
		t.Fatal("回拨后授权不应有效")
	}
	if status.ClockAnomaly != AnomalyRollback {
		t.Fatalf("应检测到 rollback，实际 %q", status.ClockAnomaly)
	}
}

// TestCheckUserQuotaRespectsGrace 宽限期内用户配额检查应放行。
func TestCheckUserQuotaRespectsGrace(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	fake := NewFakeClock(now)

	db := setupTestDB(t)
	svc := NewService(db, nil)
	svc.SetClock(fake)

	lic := models.License{
		LicenseKey:  "LIC-GRACE",
		LicenseType: "standard",
		IssuedAt:    now.Add(-30 * 24 * time.Hour),
		ExpiresAt:   now.Add(-24 * time.Hour),
		GraceDays:   7,
		IsActive:    1,
	}
	if err := db.Create(&lic).Error; err != nil {
		t.Fatalf("create license: %v", err)
	}
	if err := svc.CheckUserQuota(); err != nil {
		t.Fatalf("宽限期内应允许，实际 %v", err)
	}
	if err := svc.CheckServiceQuota(QuotaServiceSSLProxy, 0); err == nil {
		t.Fatal("服务未授权仍应拒绝")
	}
}

// TestCheckModulePending 未生效时模块校验返回 50011。
func TestCheckModulePending(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	fake := NewFakeClock(now)

	db := setupTestDB(t)
	svc := NewService(db, nil)
	svc.SetClock(fake)

	future := now.Add(48 * time.Hour)
	lic := models.License{
		LicenseKey:        "LIC-PENDING",
		LicenseType:       "standard",
		IssuedAt:          now,
		NotBefore:         &future,
		ExpiresAt:         now.Add(30 * 24 * time.Hour),
		IsActive:          1,
		AuthorizedModules: models.StringArray{"ssl_proxy"},
	}
	if err := db.Create(&lic).Error; err != nil {
		t.Fatalf("create license: %v", err)
	}
	err := svc.CheckModuleAuthorized("ssl_proxy")
	if err == nil {
		t.Fatal("未生效应拒绝")
	}
	var pe *exception.PlatformError
	if !errors.As(err, &pe) || pe.Code != exception.CodeLicenseNotStarted {
		t.Fatalf("期望 50011，实际 %v", err)
	}
}

func TestClockMissingWatermarkUsesLicenseFloor(t *testing.T) {
	floor := time.Now().UTC().Add(2 * time.Hour)
	c := NewSystemClock(NewMultiClockStore(), DefaultClockTolerances())
	c.SetFloorProvider(func() time.Time { return floor })
	r := c.Now()
	if r.Now.Before(floor.Add(-time.Minute)) {
		t.Fatalf("effective time %s should be >= floor %s", r.Now, floor)
	}
}

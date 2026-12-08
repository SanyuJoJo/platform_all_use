package license

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/exception"
	"backend-go/internal/models"
)

func setupGuardDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "g.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if sqlDB, e := db.DB(); e == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(&models.License{}, &models.LicenseClockState{}, &models.LicenseQuotaUsage{}, &models.LicenseState{}, &models.User{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// activate 写入一条 active License。
func activate(t *testing.T, db *gorm.DB, mutate func(*models.License)) {
	t.Helper()
	now := time.Now().UTC()
	lic := models.License{
		LicenseKey:  "LIC-TEST",
		LicenseType: "standard",
		IssuedAt:    now.Add(-24 * time.Hour),
		ExpiresAt:   now.Add(30 * 24 * time.Hour),
		IsActive:    1,
		ServiceQuotas: models.IntMap{
			"ssl_proxy":  2,
			"tcps_proxy": 0,
		},
		MaxUsers: guardIntPtr(5),
	}
	if mutate != nil {
		mutate(&lic)
	}
	if err := db.Create(&lic).Error; err != nil {
		t.Fatalf("create license: %v", err)
	}
}

func guardIntPtr(v int) *int { return &v }

func codeOf(err error) int {
	var pe *exception.PlatformError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return 0
}

// TestCheckServiceQuota_Success 配额内允许。
func TestCheckServiceQuota_Success(t *testing.T) {
	db := setupGuardDB(t)
	activate(t, db, nil)
	svc := NewService(db, nil)

	if err := svc.CheckServiceQuota(QuotaServiceSSLProxy, 1); err != nil {
		t.Fatalf("1/2 应允许，实际 %v", err)
	}
}

// TestCheckServiceQuota_Exceeded 达到上限拒绝，并带 50012。
func TestCheckServiceQuota_Exceeded(t *testing.T) {
	db := setupGuardDB(t)
	activate(t, db, nil)
	svc := NewService(db, nil)

	err := svc.CheckServiceQuota(QuotaServiceSSLProxy, 2)
	if err == nil {
		t.Fatal("2/2 应拒绝")
	}
	if got := codeOf(err); got != exception.CodeLicenseServiceQuota {
		t.Errorf("code = %d, want %d", got, exception.CodeLicenseServiceQuota)
	}
}

// TestCheckServiceQuota_NotAuthorized 服务不在配额表中 → 50013。
func TestCheckServiceQuota_NotAuthorized(t *testing.T) {
	db := setupGuardDB(t)
	activate(t, db, nil)
	svc := NewService(db, nil)

	err := svc.CheckServiceQuota("live", 0)
	if got := codeOf(err); got != exception.CodeLicenseServiceNotAuth {
		t.Errorf("code = %d, want %d", got, exception.CodeLicenseServiceNotAuth)
	}
}

// TestCheckServiceQuota_Disabled 配额为 0 → 视为已禁用（50012）。
func TestCheckServiceQuota_Disabled(t *testing.T) {
	db := setupGuardDB(t)
	activate(t, db, nil)
	svc := NewService(db, nil)

	err := svc.CheckServiceQuota(QuotaServiceTCPSProxy, 0)
	if got := codeOf(err); got != exception.CodeLicenseServiceQuota {
		t.Errorf("code = %d, want %d", got, exception.CodeLicenseServiceQuota)
	}
}

// TestCheckServiceQuota_NoLicense 未导入 License → 50009，由 Guard 策略决定是否放行。
func TestCheckServiceQuota_NoLicense(t *testing.T) {
	db := setupGuardDB(t)
	svc := NewService(db, nil)

	err := svc.CheckServiceQuota(QuotaServiceSSLProxy, 0)
	if got := codeOf(err); got != exception.CodeLicenseNotFound {
		t.Errorf("code = %d, want %d", got, exception.CodeLicenseNotFound)
	}
}

// TestGuardPolicy_AllowWhenMissing 显式放行策略下未导入 License 放行，其余错误仍阻断。
func TestGuardPolicy_AllowWhenMissing(t *testing.T) {
	db := setupGuardDB(t)
	svc := NewService(db, nil)
	g := NewGuard(svc, GuardOptions{AllowWhenMissing: true})

	// 未导入 → 放行
	if err := g.CheckServiceQuota(QuotaServiceSSLProxy, 0); err != nil {
		t.Errorf("显式放行策略下未导入 License 应放行，实际 %v", err)
	}

	// 已导入但超配额 → 必须阻断
	activate(t, db, nil)
	if err := g.CheckServiceQuota(QuotaServiceSSLProxy, 2); err == nil {
		t.Error("超配额必须阻断，不能被 AllowWhenMissing 放行")
	}
}

// TestGuardPolicy_DefaultStrict 默认策略下未导入 License 必须阻断（fail-closed）。
func TestGuardPolicy_DefaultStrict(t *testing.T) {
	db := setupGuardDB(t)
	svc := NewService(db, nil)
	g := NewGuard(svc, DefaultGuardOptions())

	if err := g.CheckServiceQuota(QuotaServiceSSLProxy, 0); err == nil {
		t.Error("默认策略下未导入 License 应阻断")
	}
}

// TestGuardPolicy_Strict 严格策略下未导入 License 也阻断。
func TestGuardPolicy_Strict(t *testing.T) {
	db := setupGuardDB(t)
	svc := NewService(db, nil)
	g := NewGuard(svc, GuardOptions{AllowWhenMissing: false})

	if err := g.CheckServiceQuota(QuotaServiceSSLProxy, 0); err == nil {
		t.Error("严格策略下未导入 License 应阻断")
	}
}

// TestCheckServiceQuota_Expired 过期超宽限期拒绝。
func TestCheckServiceQuota_Expired(t *testing.T) {
	db := setupGuardDB(t)
	activate(t, db, func(l *models.License) {
		l.ExpiresAt = time.Now().UTC().Add(-48 * time.Hour)
		l.GraceDays = 0
	})
	svc := NewService(db, nil)

	err := svc.CheckServiceQuota(QuotaServiceSSLProxy, 0)
	if got := codeOf(err); got != exception.CodeLicenseExpired {
		t.Errorf("code = %d, want %d", got, exception.CodeLicenseExpired)
	}
}

// TestCheckServiceQuota_InGrace 宽限期内仍可用。
func TestCheckServiceQuota_InGrace(t *testing.T) {
	db := setupGuardDB(t)
	activate(t, db, func(l *models.License) {
		l.ExpiresAt = time.Now().UTC().Add(-24 * time.Hour)
		l.GraceDays = 7
	})
	svc := NewService(db, nil)

	if err := svc.CheckServiceQuota(QuotaServiceSSLProxy, 0); err != nil {
		t.Errorf("宽限期内应允许，实际 %v", err)
	}
}

// TestCheckServiceQuota_NotStarted 未到生效时间拒绝。
func TestCheckServiceQuota_NotStarted(t *testing.T) {
	db := setupGuardDB(t)
	future := time.Now().UTC().Add(48 * time.Hour)
	activate(t, db, func(l *models.License) {
		l.NotBefore = &future
	})
	svc := NewService(db, nil)

	err := svc.CheckServiceQuota(QuotaServiceSSLProxy, 0)
	if got := codeOf(err); got != exception.CodeLicenseNotStarted {
		t.Errorf("code = %d, want %d", got, exception.CodeLicenseNotStarted)
	}
}

// TestCheckFeature 功能开关：未声明默认关闭，显式 true 放行。
func TestCheckFeature(t *testing.T) {
	db := setupGuardDB(t)
	activate(t, db, func(l *models.License) {
		l.Features = models.BoolMap{"audit_export": true, "backup": false}
	})
	svc := NewService(db, nil)

	if err := svc.CheckFeature("audit_export"); err != nil {
		t.Errorf("audit_export 应放行: %v", err)
	}
	if got := codeOf(svc.CheckFeature("backup")); got != exception.CodeLicenseFeatureNotAuth {
		t.Errorf("backup code = %d, want %d", got, exception.CodeLicenseFeatureNotAuth)
	}
	if got := codeOf(svc.CheckFeature("unknown")); got != exception.CodeLicenseFeatureNotAuth {
		t.Errorf("unknown code = %d, want %d", got, exception.CodeLicenseFeatureNotAuth)
	}
}

// TestCheckLimit 未配置/0 不限制，超限拒绝。
func TestCheckLimit(t *testing.T) {
	db := setupGuardDB(t)
	activate(t, db, func(l *models.License) {
		l.Limits = models.IntMap{"max_nodes": 2, "unlimited": 0}
	})
	svc := NewService(db, nil)

	if err := svc.CheckLimit("max_nodes", 1); err != nil {
		t.Errorf("1/2 应放行: %v", err)
	}
	if got := codeOf(svc.CheckLimit("max_nodes", 2)); got != exception.CodeLicenseServiceQuota {
		t.Errorf("2/2 code = %d, want %d", got, exception.CodeLicenseServiceQuota)
	}
	if err := svc.CheckLimit("unlimited", 100); err != nil {
		t.Errorf("0 表示不限制: %v", err)
	}
	if err := svc.CheckLimit("not_configured", 1000); err != nil {
		t.Errorf("未配置表示不限制: %v", err)
	}
}

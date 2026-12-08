package license

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/models"
)

func setupQuotaDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)",
		t.TempDir()+"/quota.db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	if sqlDB != nil {
		sqlDB.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(&models.License{}, &models.LicenseQuotaUsage{}, &models.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestQuotaConcurrentReserve(t *testing.T) {
	db := setupQuotaDB(t)
	now := time.Now().UTC()
	max := 10
	lic := models.License{
		LicenseKey:  "LIC-QUOTA",
		LicenseType: "enterprise",
		IssuedAt:    now,
		ExpiresAt:   now.Add(24 * time.Hour),
		MaxUsers:    &max,
		IsActive:    1,
	}
	if err := db.Create(&lic).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewService(db, nil)
	if err := svc.SyncQuotaUsage(&lic); err != nil {
		t.Fatal(err)
	}

	var success int64
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := db.Transaction(func(tx *gorm.DB) error {
				if err := ReserveQuota(tx, QuotaDimensionUsers, now); err != nil {
					return err
				}
				return tx.Create(&models.User{
					Username: fmt.Sprintf("u%d", i),
					Nickname: fmt.Sprintf("u%d", i),
					Status:   1,
				}).Error
			})
			if err == nil {
				atomic.AddInt64(&success, 1)
			}
		}(i)
	}
	wg.Wait()

	if success != 10 {
		t.Fatalf("success = %d, want 10", success)
	}
	var count int64
	if err := db.Model(&models.User{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 10 {
		t.Fatalf("users = %d, want 10", count)
	}
	var usage models.LicenseQuotaUsage
	if err := db.Where("dimension = ?", QuotaDimensionUsers).First(&usage).Error; err != nil {
		t.Fatal(err)
	}
	if usage.Used != 10 || usage.Limit != 10 {
		t.Fatalf("usage = %+v", usage)
	}
}

func TestQuotaRelease(t *testing.T) {
	db := setupQuotaDB(t)
	now := time.Now().UTC()
	if err := db.Create(&models.LicenseQuotaUsage{
		Dimension: QuotaDimensionUsers, Used: 1, Limit: 1, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := ReleaseQuota(db, QuotaDimensionUsers, now); err != nil {
		t.Fatal(err)
	}
	var u models.LicenseQuotaUsage
	if err := db.First(&u, "dimension = ?", QuotaDimensionUsers).Error; err != nil {
		t.Fatal(err)
	}
	if u.Used != 0 {
		t.Fatalf("used = %d, want 0", u.Used)
	}
}

package loghub

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/models"
)

func setupLogDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "loghub.db")
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open db failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(&models.SystemLog{}); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	return db
}

func TestWriterPersistsWarnAndErrorOnly(t *testing.T) {
	db := setupLogDB(t)
	w := New(db, Options{
		BufferSize:    16,
		BatchSize:     2,
		FlushInterval: 10 * time.Millisecond,
		KeepDays:      30,
	})

	w.WriteLine([]byte(`{"level":"info","module":"auth","message":"ignore"}`))
	w.WriteLine([]byte(`{"level":"warn","module":"ssl_proxy","message":"warn-msg","request_id":"rid-1","user_id":7,"method":"GET","path":"/api/v1/ssl-proxies","client_ip":"10.0.0.1","status":403,"error":"forbidden","extra":"v"}`))
	w.WriteLine([]byte(`{"level":"error","module":"media","message":"err-msg"}`))
	w.Wait()

	var rows []models.SystemLog
	if err := db.Order("id").Find(&rows).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}

	warn := rows[0]
	if warn.Level != "warn" || warn.Module != "ssl_proxy" || warn.Message != "warn-msg" {
		t.Errorf("unexpected warn row: %+v", warn)
	}
	if warn.RequestID != "rid-1" || warn.UserID == nil || *warn.UserID != 7 {
		t.Errorf("request/user not persisted: %+v", warn)
	}
	if warn.Method != "GET" || warn.Path != "/api/v1/ssl-proxies" || warn.Status != 403 {
		t.Errorf("request fields not persisted: %+v", warn)
	}
	if warn.Error != "forbidden" {
		t.Errorf("error = %q", warn.Error)
	}
	if warn.Detail != `{"extra":"v"}` {
		t.Errorf("detail = %q", warn.Detail)
	}

	written, dropped := w.Stats()
	if written != 2 || dropped != 0 {
		t.Errorf("stats written=%d dropped=%d", written, dropped)
	}
}

func TestWriterCleanup(t *testing.T) {
	db := setupLogDB(t)
	old := models.SystemLog{
		Level:     "error",
		Message:   "old",
		CreatedAt: time.Now().AddDate(0, 0, -40),
	}
	recent := models.SystemLog{Level: "error", Message: "recent"}
	if err := db.Create(&old).Error; err != nil {
		t.Fatalf("insert old failed: %v", err)
	}
	if err := db.Create(&recent).Error; err != nil {
		t.Fatalf("insert recent failed: %v", err)
	}

	w := New(db, Options{KeepDays: 30, FlushInterval: time.Hour, CleanupInterval: time.Hour})
	w.cleanup()
	w.Wait()

	var count int64
	if err := db.Model(&models.SystemLog{}).Where("message = ?", "old").Count(&count).Error; err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if count != 0 {
		t.Errorf("old row not cleaned, count=%d", count)
	}
	if err := db.Model(&models.SystemLog{}).Where("message = ?", "recent").Count(&count).Error; err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if count != 1 {
		t.Errorf("recent row removed, count=%d", count)
	}
}

func TestWriterCloseIsIdempotent(t *testing.T) {
	db := setupLogDB(t)
	w := New(db, Options{})
	w.Close()
	w.Close()
}

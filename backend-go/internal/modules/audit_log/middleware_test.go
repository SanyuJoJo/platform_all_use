package audit_log

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/config"
	"backend-go/internal/models"
)

// newAuditTestSvc 构造使用临时 SQLite 的审计服务。
func newAuditTestSvc(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	dsn := "file::memory:?cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open db failed: %v", err)
	}
	if err := db.AutoMigrate(&models.AuditLogOperation{}); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return NewService(db, &config.Config{SecretKey: "test-secret"}), db
}

func TestSnapshotRequestBodyKeepsRiskyFieldsOnly(t *testing.T) {
	body := `{"name":"proxy-1","status":1,"password":"p@ss","upstreams":["a"],"noise":{"deep":true}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ssl-proxies", strings.NewReader(body))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req

	got := snapshotRequestBody(c)
	if got == "" {
		t.Fatal("snapshot is empty")
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(got), &payload); err != nil {
		t.Fatalf("snapshot not json: %v (%s)", err, got)
	}

	if _, ok := payload["status"]; !ok {
		t.Errorf("status missing: %s", got)
	}
	if _, ok := payload["upstreams"]; !ok {
		t.Errorf("upstreams missing: %s", got)
	}
	if payload["password"] != redactValue {
		t.Errorf("password not redacted: %v", payload["password"])
	}
	if _, ok := payload["noise"]; ok {
		t.Errorf("noise should be dropped: %s", got)
	}
	if _, ok := payload["name"]; ok {
		t.Errorf("name is not a risky field: %s", got)
	}

	buf := make([]byte, len(body))
	if _, err := c.Request.Body.Read(buf); err != nil && err.Error() != "EOF" {
		t.Fatalf("body not restored: %v", err)
	}
	if string(buf) != body {
		t.Errorf("body = %q, want %q", string(buf), body)
	}
}

func TestSnapshotRequestBodyHandlesGarbage(t *testing.T) {
	for _, body := range []string{"not-json", "", `{"safe":"value"}`, `[1,2,3]`} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/x", strings.NewReader(body))
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = req
		if got := snapshotRequestBody(c); got != "" {
			t.Errorf("body %q => %q, want empty", body, got)
		}
	}
}

func TestAfterSnapshotUsesHandlerDeclaration(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())

	if got := afterSnapshot(c); got != "" {
		t.Fatalf("without snapshot got %q", got)
	}

	SnapshotResponse(c, map[string]any{
		"status":      1,
		"private_key": "-----BEGIN-----",
		"name":        "ignored",
	})
	SnapshotResponse(c, map[string]any{"enabled": true})

	got := afterSnapshot(c)
	var payload map[string]any
	if err := json.Unmarshal([]byte(got), &payload); err != nil {
		t.Fatalf("after snapshot not json: %v (%s)", err, got)
	}
	if payload["private_key"] != redactValue {
		t.Errorf("private_key = %v, want redacted", payload["private_key"])
	}
	if _, ok := payload["enabled"]; !ok {
		t.Errorf("second SnapshotResponse not merged: %s", got)
	}
	if _, ok := payload["name"]; ok {
		t.Errorf("non-risky field leaked: %s", got)
	}
}

func TestMiddlewareFiltersReadRequests(t *testing.T) {
	svc, db := newAuditTestSvc(t)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AuditLogMiddleware(svc))
	ok := func(c *gin.Context) { c.String(http.StatusOK, "ok") }
	router.GET("/api/v1/media/list", ok)
	router.GET("/api/v1/csrs/1/key", ok)
	router.GET("/api/v1/ssl-proxies", ok)

	for _, path := range []string{"/api/v1/media/list", "/api/v1/csrs/1/key", "/api/v1/ssl-proxies"} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	svc.Wait()

	var rows []models.AuditLogOperation
	if err := db.Order("id").Find(&rows).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (only sensitive read)", len(rows))
	}
	name := "<nil>"
	if rows[0].ResourceName != nil {
		name = *rows[0].ResourceName
	}
	if rows[0].Action != "view" || name != "csrs" {
		t.Errorf("unexpected row: action=%q module=%q name=%q", rows[0].Action, rows[0].ModuleID, name)
	}
}

func TestMiddlewareRecordsResultAndDuration(t *testing.T) {
	svc, db := newAuditTestSvc(t)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AuditLogMiddleware(svc))
	router.POST("/api/v1/ssl-proxies", func(c *gin.Context) {
		c.Header("X-Error-Code", "20051")
		c.String(http.StatusForbidden, "denied")
	})

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/ssl-proxies", nil))

	svc.Wait()

	var rows []models.AuditLogOperation
	if err := db.Order("id").Find(&rows).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	r := rows[0]
	if r.Status != "fail" {
		t.Errorf("status = %q", r.Status)
	}
	if r.Result == nil || *r.Result != "403 Forbidden" {
		t.Errorf("result = %v", r.Result)
	}
	if r.DurationMS == nil {
		t.Errorf("duration_ms missing")
	}
	if r.ErrorCode == nil || *r.ErrorCode != 20051 {
		t.Errorf("error_code = %v", r.ErrorCode)
	}
	if r.Before != nil || r.After != nil {
		t.Errorf("failed request should not keep before/after")
	}
}

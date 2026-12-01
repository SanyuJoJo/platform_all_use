package auth

import (
	"testing"

	"backend-go/internal/models"
)

// TestAuthEventSinkMapsLoginEvents 校验登录/登出/改密事件写入审计表的词表。
func TestAuthEventSinkMapsLoginEvents(t *testing.T) {
	var got []models.AuditLogOperation
	SetAuthEventSink(func(e *models.AuditLogOperation) { got = append(got, *e) })
	t.Cleanup(func() { SetAuthEventSink(nil) })

	uid := uint(7)
	code := 10001

	LogAuthEvent("login", &uid, "admin", "success", nil, "10.0.0.1", "UA", "")
	LogAuthEvent("login", nil, "admin", "fail", &code, "10.0.0.2", "UA", "用户名或密码错误")
	LogAuthEvent("logout", &uid, "admin", "success", nil, "10.0.0.1", "UA", "")
	LogAuthEvent("change_password", &uid, "admin", "success", nil, "10.0.0.1", "UA", "")
	// 未知事件不入库，避免把任意字符串塞进审计表。
	LogAuthEvent("unknown_event", &uid, "admin", "success", nil, "10.0.0.9", "UA", "")

	if len(got) != 4 {
		t.Fatalf("rows = %d, want 4", len(got))
	}

	want := []struct {
		action   string
		resource string
		status   string
	}{
		{"login", "login", "success"},
		{"login", "login", "fail"},
		{"logout", "logout", "success"},
		{"update", "password", "success"},
	}
	for i, w := range want {
		r := got[i]
		if r.ModuleID != "auth" || r.Action != w.action || r.Status != w.status {
			t.Errorf("row %d = %+v, want action=%s status=%s", i, r, w.action, w.status)
		}
		if r.Resource == nil || *r.Resource != w.resource {
			t.Errorf("row %d resource = %v, want %s", i, r.Resource, w.resource)
		}
	}

	// 失败事件必须保留错误码，便于风控排查。
	if got[1].ErrorCode == nil || *got[1].ErrorCode != 10001 {
		t.Errorf("fail error_code = %v", got[1].ErrorCode)
	}
	if got[1].UserID != nil {
		t.Errorf("failed login should not bind user_id")
	}
}

// TestAuthEventSinkIgnoresEmptyUsername 防御空用户名脏数据。
func TestAuthEventSinkIgnoresEmptyUsername(t *testing.T) {
	var got []models.AuditLogOperation
	SetAuthEventSink(func(e *models.AuditLogOperation) { got = append(got, *e) })
	t.Cleanup(func() { SetAuthEventSink(nil) })

	LogAuthEvent("login", nil, "", "fail", nil, "ip", "UA", "")
	if len(got) != 0 {
		t.Errorf("rows = %d, want 0", len(got))
	}
}

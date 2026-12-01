package middleware

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/models"
	"backend-go/internal/rbac"
	"backend-go/internal/security"
)

const testSecret = "test-secret-key-for-authz-matrix"

// authzFixture 鉴权矩阵测试的最小数据模型：
//
//	目录(M) demo  ── 页面(C) demo:item:view ── 按钮(F) demo:item:create
//
// 四类主体覆盖关键分支：超管 / 页面+按钮 / 仅页面 / 无任何授权。
type authzFixture struct {
	db     *gorm.DB
	admin  uint
	normal uint
	entry  uint
	nobody uint
}

const (
	readPerm  = "demo:item:view"
	writePerm = "demo:item:create"
)

func newAuthzFixture(t *testing.T) *authzFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dsn := filepath.Join(t.TempDir(), "authz.db") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open db failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(
		&models.User{}, &models.Role{}, &models.Menu{},
		&models.AuthRoleMenu{}, &models.UserRole{},
	); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}

	f := &authzFixture{db: db}

	dir := models.Menu{MenuName: "演示", Name: "Demo", MenuType: "M", Path: "/demo", Status: 0}
	if err := db.Create(&dir).Error; err != nil {
		t.Fatalf("create dir: %v", err)
	}
	page := models.Menu{
		MenuName: "列表", Name: "DemoList", MenuType: "C",
		Path: "/list", Perms: readPerm, ParentID: dir.ID, Status: 0,
	}
	if err := db.Create(&page).Error; err != nil {
		t.Fatalf("create page: %v", err)
	}
	btn := models.Menu{
		MenuName: "新增", Name: "DemoCreate", MenuType: "F",
		Perms: writePerm, ParentID: page.ID, Status: 0,
	}
	if err := db.Create(&btn).Error; err != nil {
		t.Fatalf("create btn: %v", err)
	}

	hash, err := security.HashPassword("123456")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	mkUser := func(name string, super bool) uint {
		u := models.User{
			Username: name, PasswordHash: hash, Nickname: name,
			Status: 1, IsSuperAdmin: super,
		}
		if err := db.Create(&u).Error; err != nil {
			t.Fatalf("create user %s: %v", name, err)
		}
		return u.ID
	}
	f.admin = mkUser("admin", true)
	f.normal = mkUser("normal", false)
	f.entry = mkUser("entry", false)
	f.nobody = mkUser("nobody", false)

	bindMenus := func(userID uint, code string, menus []uint) {
		role := models.Role{Name: code, Code: code}
		if err := db.Create(&role).Error; err != nil {
			t.Fatalf("create role %s: %v", code, err)
		}
		if err := db.Create(&models.UserRole{UserID: userID, RoleID: role.ID}).Error; err != nil {
			t.Fatalf("bind user role: %v", err)
		}
		for _, mid := range menus {
			if err := db.Create(&models.AuthRoleMenu{RoleID: role.ID, MenuID: mid}).Error; err != nil {
				t.Fatalf("bind role menu: %v", err)
			}
		}
	}

	bindMenus(f.normal, "btn_owner", []uint{dir.ID, page.ID, btn.ID})
	bindMenus(f.entry, "page_only", []uint{page.ID})
	bindMenus(f.nobody, "empty", []uint{})

	return f
}

// tokenFor 为用户签发合法的 access token。
func (f *authzFixture) tokenFor(t *testing.T, userID uint) string {
	t.Helper()
	claims := security.JWTClaims{
		Type:        "access",
		Username:    "u" + strconv.FormatUint(uint64(userID), 10),
		Roles:       []string{},
		Permissions: []string{},
	}
	token, err := security.GenerateToken(
		testSecret,
		strconv.FormatUint(uint64(userID), 10),
		claims,
		time.Now().Add(time.Hour),
	)
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	return token
}

// newAuthzRouter 组装真实中间件链：AuthMiddleware + RequirePermission。
func newAuthzRouter(f *authzFixture) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(AuthMiddleware(f.db, testSecret))

	ok := func(c *gin.Context) { c.Status(http.StatusOK) }
	g.GET("/demo/items", RequirePermission(readPerm), ok)
	g.POST("/demo/items", RequirePermission(writePerm), ok)
	g.GET("/me", func(c *gin.Context) { c.String(http.StatusOK, "me") })
	return r
}

func serveAs(t *testing.T, r *gin.Engine, token, method, path string) int {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

// TestPermissionMatrix 四类主体 × 关键路由的完整矩阵。
func TestPermissionMatrix(t *testing.T) {
	f := newAuthzFixture(t)
	r := newAuthzRouter(f)

	subjects := map[string]string{
		"super-admin": f.tokenFor(t, f.admin),
		"page+button": f.tokenFor(t, f.normal),
		"page-only":   f.tokenFor(t, f.entry),
		"no-grant":    f.tokenFor(t, f.nobody),
	}

	matrix := []struct {
		method, path string
		wantOK       map[string]bool
	}{
		{"GET", "/api/v1/demo/items", map[string]bool{
			"super-admin": true, "page+button": true, "page-only": true, "no-grant": false,
		}},
		{"POST", "/api/v1/demo/items", map[string]bool{
			"super-admin": true, "page+button": true, "page-only": false, "no-grant": false,
		}},
		// 登录即可访问：任何已认证用户 200。
		{"GET", "/api/v1/me", map[string]bool{
			"super-admin": true, "page+button": true, "page-only": true, "no-grant": true,
		}},
	}

	for _, tc := range matrix {
		for name, token := range subjects {
			want := http.StatusForbidden
			if tc.wantOK[name] {
				want = http.StatusOK
			}
			if got := serveAs(t, r, token, tc.method, tc.path); got != want {
				t.Errorf("%s %s as %s: got %d, want %d", tc.method, tc.path, name, got, want)
			}
		}
		if got := serveAs(t, r, "", tc.method, tc.path); got != http.StatusUnauthorized {
			t.Errorf("%s %s anonymous: got %d, want 401", tc.method, tc.path, got)
		}
	}
}

// TestSuperAdminIsExplicitFlag 撤销 is_super_admin 后，admin 用户名必须失效。
func TestSuperAdminIsExplicitFlag(t *testing.T) {
	f := newAuthzFixture(t)
	r := newAuthzRouter(f)
	token := f.tokenFor(t, f.admin)

	if got := serveAs(t, r, token, http.MethodPost, "/api/v1/demo/items"); got != http.StatusOK {
		t.Fatalf("super admin should pass, got %d", got)
	}
	if err := rbac.SetAdminUser(f.db, f.admin, false); err != nil {
		t.Fatalf("revoke super admin: %v", err)
	}
	if got := serveAs(t, r, token, http.MethodPost, "/api/v1/demo/items"); got != http.StatusForbidden {
		t.Errorf("after revoke: got %d, want 403 (username must not bypass)", got)
	}
	if got := serveAs(t, r, token, http.MethodGet, "/api/v1/me"); got != http.StatusOK {
		t.Errorf("after revoke, authenticated endpoint: got %d, want 200", got)
	}
}

// TestPermissionFollowsMenuChanges 授权变更下一次请求即生效，无需重新登录。
func TestPermissionFollowsMenuChanges(t *testing.T) {
	f := newAuthzFixture(t)
	r := newAuthzRouter(f)
	token := f.tokenFor(t, f.entry)

	if got := serveAs(t, r, token, http.MethodPost, "/api/v1/demo/items"); got != http.StatusForbidden {
		t.Fatalf("before grant: got %d, want 403", got)
	}

	var btn models.Menu
	if err := f.db.Where("perms = ?", writePerm).First(&btn).Error; err != nil {
		t.Fatalf("load btn menu: %v", err)
	}
	var role models.Role
	if err := f.db.Where("code = ?", "page_only").First(&role).Error; err != nil {
		t.Fatalf("load role: %v", err)
	}
	if err := f.db.Create(&models.AuthRoleMenu{RoleID: role.ID, MenuID: btn.ID}).Error; err != nil {
		t.Fatalf("grant button: %v", err)
	}

	if got := serveAs(t, r, token, http.MethodPost, "/api/v1/demo/items"); got != http.StatusOK {
		t.Errorf("after grant: got %d, want 200 (no re-login required)", got)
	}
}

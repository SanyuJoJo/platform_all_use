package auth

import (
	"testing"

	"backend-go/internal/models"
)

// TestGetRoleDetailReportsAffectedUsers 校验角色详情能回传影响面，
// 且与 DeleteRole 的拦截口径同源（否则前端提示"没人用"、后端却拒绝删除）。
func TestGetRoleDetailReportsAffectedUsers(t *testing.T) {
	svc, db := setupTestService(t)

	role := models.Role{Name: "受影响角色", Code: "affected_role"}
	if err := db.Create(&role).Error; err != nil {
		t.Fatalf("create role: %v", err)
	}

	// 初始：无用户
	detail, err := svc.GetRoleDetail(role.ID)
	if err != nil {
		t.Fatalf("GetRoleDetail: %v", err)
	}
	if detail.UserCount != 0 {
		t.Fatalf("userCount = %d, want 0", detail.UserCount)
	}
	if len(detail.Usernames) != 0 {
		t.Fatalf("usernames = %v, want empty", detail.Usernames)
	}

	// 绑定两个用户
	users := make([]models.User, 0, 2)
	for _, name := range []string{"carol", "bob"} {
		u := models.User{Username: name, PasswordHash: "x", Nickname: name, Status: 1}
		if err := db.Create(&u).Error; err != nil {
			t.Fatalf("create user %s: %v", name, err)
		}
		users = append(users, u)
		if err := db.Create(&models.UserRole{UserID: u.ID, RoleID: role.ID}).Error; err != nil {
			t.Fatalf("bind user role: %v", err)
		}
	}

	detail, err = svc.GetRoleDetail(role.ID)
	if err != nil {
		t.Fatalf("GetRoleDetail: %v", err)
	}
	if detail.UserCount != 2 {
		t.Fatalf("userCount = %d, want 2", detail.UserCount)
	}

	// 用户名按稳定顺序返回，便于前端提示与测试断言。
	want := []string{"bob", "carol"}
	if len(detail.Usernames) != len(want) {
		t.Fatalf("usernames = %v, want %v", detail.Usernames, want)
	}
	for i := range want {
		if detail.Usernames[i] != want[i] {
			t.Fatalf("usernames = %v, want %v", detail.Usernames, want)
		}
	}

	// 口径一致性：详情报告 userCount>0 时，删除必须被拒绝。
	if err := svc.DeleteRole(role.ID); err == nil {
		t.Fatal("DeleteRole should be rejected while role has users, " +
			"otherwise userCount is misleading")
	}
}

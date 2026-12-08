package license_server

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	lic "backend-go/internal/modules/license"
)

// fakeSigner 生成固定长度的"签名"，用于验证存根与文档装配逻辑。
//
// 它不产生真签名，因此本文件不测试"验签通过"，
// 真实验签由 E2E 脚本用 license_core 覆盖。
type fakeSigner struct {
	calls int
}

func (f *fakeSigner) Sign(_ context.Context, canonical []byte) ([]byte, error) {
	f.calls++
	// 返回 64 字节可预测内容，长度足够模拟 SM2 DER 量级
	out := make([]byte, 64)
	for i := range out {
		out[i] = canonical[i%len(canonical)]
	}
	return out, nil
}

func setupDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "ls.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if sqlDB, e := db.DB(); e == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := EnsureTables(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func sampleIssueRequest() IssueRequest {
	return IssueRequest{
		Customer:      "ACME",
		LicenseType:   "standard",
		MachineCode:   "MACHINE-A",
		ExpiresAt:     time.Now().UTC().Add(365 * 24 * time.Hour),
		GraceDays:     7,
		MaxServices:   2,
		ServiceQuotas: map[string]int{"ssl_proxy": 5},
		MaxUsers:      50,
		Modules:       []string{"ssl_proxy"},
		Issuer:        "license-server",
	}
}

// TestIssueProducesCanonicalPayload 文档内 payload 必须是 canonical 形式。
//
// 这是签发端最重要的不变量：产品侧两种验签路径（重算 canonical vs
// 验原始字节）只有在此前提下才会得出一致结果。
//
// 新格式是单行 License：v2|<canonical>|<sigHex>。
func TestIssueProducesCanonicalPayload(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})

	res, err := svc.Issue(context.Background(), sampleIssueRequest(), "tester")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	payload, canonical, sigHex, err := lic.ParseSingleLineLicense(string(res.Content))
	if err != nil {
		t.Fatalf("单行 License 解析失败: %v", err)
	}
	if _, err := hex.DecodeString(sigHex); err != nil {
		t.Errorf("signature 不是 hex: %v", err)
	}

	recomputed, err := payload.CanonicalString()
	if err != nil {
		t.Fatalf("canonical: %v", err)
	}
	if recomputed != canonical {
		t.Fatalf("canonical 重算不一致\n got=%s\nwant=%s", canonical, recomputed)
	}
}

// TestIssuePersistsAndReturnsActivation 存根落库、激活码只存摘要。
func TestIssuePersistsAndReturnsActivation(t *testing.T) {
	db := setupDB(t)
	svc := NewService(db, &fakeSigner{})

	res, err := svc.Issue(context.Background(), sampleIssueRequest(), "tester")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if res.ActivationCode == "" {
		t.Fatal("应返回激活码")
	}

	rec, err := svc.Get(res.LicenseKey)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if rec.Customer != "ACME" || rec.MaxUsers != 50 {
		t.Errorf("存根内容不符: %+v", rec)
	}
	if rec.ServiceQuotas["ssl_proxy"] != 5 {
		t.Errorf("service_quotas 未落库: %v", rec.ServiceQuotas)
	}
	// 明文激活码不得入库
	if rec.ActivationCodeHash == "" {
		t.Error("激活码摘要为空")
	}
	if rec.ActivationCodeHash == res.ActivationCode {
		t.Error("激活码被明文存储")
	}
}

// TestIssueRejectsBadInput 输入校验。
func TestIssueRejectsBadInput(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})

	cases := []struct {
		name   string
		mutate func(*IssueRequest)
	}{
		{"类型不支持", func(r *IssueRequest) { r.LicenseType = "platinum" }},
		{"到期早于生效", func(r *IssueRequest) {
			past := time.Now().UTC().Add(-time.Hour)
			r.ExpiresAt = past
		}},
		{"宽限期超范围", func(r *IssueRequest) { r.GraceDays = 400 }},
		{"负配额", func(r *IssueRequest) { r.ServiceQuotas = map[string]int{"ssl_proxy": -1} }},
		{"种类上限不足", func(r *IssueRequest) {
			r.MaxServices = 1
			r.ServiceQuotas = map[string]int{"a": 1, "b": 1}
		}},
	}
	for _, c := range cases {
		req := sampleIssueRequest()
		c.mutate(&req)
		if _, err := svc.Issue(context.Background(), req, "t"); err == nil {
			t.Errorf("%s: 应拒绝，却通过", c.name)
		}
	}
}

// TestRenewExtendsExpiry 续期更新到期时间并重新签名。
func TestRenewExtendsExpiry(t *testing.T) {
	db := setupDB(t)
	fs := &fakeSigner{}
	svc := NewService(db, fs)

	res, err := svc.Issue(context.Background(), sampleIssueRequest(), "t")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	before := fs.calls

	newExpiry := time.Now().UTC().Add(730 * 24 * time.Hour)
	renewed, err := svc.Renew(context.Background(), res.LicenseKey, newExpiry, nil, "t")
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if fs.calls != before+1 {
		t.Errorf("续期应重新签名一次，实际 %d", fs.calls-before)
	}
	if !renewed.Record.ExpiresAt.Equal(newExpiry.Truncate(time.Second)) &&
		!renewed.Record.ExpiresAt.Equal(newExpiry) {
		t.Errorf("到期时间未更新: %v", renewed.Record.ExpiresAt)
	}
	if string(renewed.Content) == string(res.Content) {
		t.Error("续期后文件内容应变化")
	}
}

// TestRevokeBlocksFurtherSigning 吊销后不能再续期/换绑。
func TestRevokeBlocksFurtherSigning(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	res, _ := svc.Issue(context.Background(), sampleIssueRequest(), "t")

	if err := svc.Revoke(context.Background(), res.LicenseKey, "测试吊销", "t"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := svc.Revoke(context.Background(), res.LicenseKey, "again", "t"); err == nil {
		t.Error("重复吊销应报错")
	}
	if _, err := svc.Renew(context.Background(), res.LicenseKey,
		time.Now().UTC().Add(400*24*time.Hour), nil, "t"); err == nil {
		t.Error("吊销后不应允许续期")
	}
	if _, err := svc.Rebind(context.Background(), res.LicenseKey, "OTHER", "t", "", "", 0); err == nil {
		t.Error("吊销后不应允许换绑")
	}
	// 激活也必须拒绝
	if _, err := svc.Activate(context.Background(), res.ActivationCode, "MACHINE-A"); err == nil {
		t.Error("吊销后不应允许激活")
	}
}

// TestRebindChangesMachineCode 换绑更新机器码。
func TestRebindChangesMachineCode(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	res, _ := svc.Issue(context.Background(), sampleIssueRequest(), "t")

	out, err := svc.Rebind(context.Background(), res.LicenseKey, "MACHINE-B", "t", "", "", 0)
	if err != nil {
		t.Fatalf("rebind: %v", err)
	}
	if out.Record.MachineCode != "MACHINE-B" {
		t.Errorf("machine_code = %q", out.Record.MachineCode)
	}
}

// TestDeleteRemovesRecord 删除彻底移除记录，后续查不到、不能再操作。
func TestDeleteRemovesRecord(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	res, _ := svc.Issue(context.Background(), sampleIssueRequest(), "t")

	if err := svc.Delete(context.Background(), res.LicenseKey, "t"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.Get(res.LicenseKey); err == nil {
		t.Error("删除后应查不到记录")
	}
	if _, err := svc.Renew(context.Background(), res.LicenseKey,
		time.Now().UTC().Add(30*24*time.Hour), nil, "t"); err == nil {
		t.Error("删除后不应允许续期")
	}
	// 列表应不含被删记录
	list, total, err := svc.List(1, 20, "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 0 || len(list) != 0 {
		t.Errorf("删除后列表应空，total=%d len=%d", total, len(list))
	}
}

// TestDeleteMissing 删除不存在的记录应报错。
func TestDeleteMissing(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	if err := svc.Delete(context.Background(), "NO-SUCH-KEY", "t"); err == nil {
		t.Error("删除不存在的记录应报错")
	}
}

// TestSetQuotasValidates 调配额校验与生效。
func TestSetQuotasValidates(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	res, _ := svc.Issue(context.Background(), sampleIssueRequest(), "t")

	// 负数拒绝
	neg := map[string]int{"ssl_proxy": -1}
	if _, err := svc.SetQuotas(context.Background(), res.LicenseKey, neg, nil, nil, "t"); err == nil {
		t.Error("负配额应拒绝")
	}

	// 正常调整
	maxSvc := 3
	out, err := svc.SetQuotas(context.Background(), res.LicenseKey,
		map[string]int{"ssl_proxy": 10, "tcps_proxy": 3}, &maxSvc, nil, "t")
	if err != nil {
		t.Fatalf("set quotas: %v", err)
	}
	if out.Record.ServiceQuotas["ssl_proxy"] != 10 {
		t.Errorf("配额未更新: %v", out.Record.ServiceQuotas)
	}

	// 种类上限少于配额服务数应拒绝
	one := 1
	if _, err := svc.SetQuotas(context.Background(), res.LicenseKey, nil, &one, nil, "t"); err == nil {
		t.Error("种类上限不足应拒绝")
	}
}

// TestActivateByCode 激活码换取文件；机器码不匹配拒绝。
func TestActivateByCode(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	res, _ := svc.Issue(context.Background(), sampleIssueRequest(), "t")

	got, err := svc.Activate(context.Background(), res.ActivationCode, "MACHINE-A")
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	if got.LicenseKey != res.LicenseKey {
		t.Errorf("license_key = %q", got.LicenseKey)
	}

	if _, err := svc.Activate(context.Background(), res.ActivationCode, "MACHINE-X"); err == nil {
		t.Error("机器码不匹配应拒绝")
	}
	if _, err := svc.Activate(context.Background(), "BOGUS", "MACHINE-A"); err == nil {
		t.Error("无效激活码应拒绝")
	}
}

// TestListAndAudit 列表与审计落库。
func TestListAndAudit(t *testing.T) {
	db := setupDB(t)
	svc := NewService(db, &fakeSigner{})

	for i := 0; i < 3; i++ {
		req := sampleIssueRequest()
		req.Customer = "C" + string(rune('A'+i))
		if _, err := svc.Issue(context.Background(), req, "t"); err != nil {
			t.Fatalf("issue %d: %v", i, err)
		}
	}

	list, total, err := svc.List(1, 10, "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 3 || len(list) != 3 {
		t.Errorf("total=%d len=%d, want 3", total, len(list))
	}

	var audits int64
	db.Model(&AuditEvent{}).Count(&audits)
	if audits < 3 {
		t.Errorf("审计事件 = %d, want >=3", audits)
	}
}

// TestIssueRejectsTermOver3Years 单份离线授权不得超过 3 年。
func TestIssueRejectsTermOver3Years(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	req := sampleIssueRequest()
	req.ExpiresAt = time.Now().UTC().AddDate(3, 0, 1)
	if _, err := svc.Issue(context.Background(), req, "t"); err == nil ||
		!strings.Contains(err.Error(), "不能超过 3 年") {
		t.Fatalf("expected term limit error, got %v", err)
	}
}

// TestRenewRejectsTermOver3Years 续期后仍不得超过 3 年。
func TestRenewRejectsTermOver3Years(t *testing.T) {
	svc := NewService(setupDB(t), &fakeSigner{})
	req := sampleIssueRequest()
	res, err := svc.Issue(context.Background(), req, "t")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	_, err = svc.Renew(context.Background(), res.LicenseKey,
		time.Now().UTC().AddDate(4, 0, 0), nil, "t")
	if err == nil || !strings.Contains(err.Error(), "不能超过 3 年") {
		t.Fatalf("expected renew term limit error, got %v", err)
	}
}

package licenseclient

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeVerifier 测试替身：签名字节等于 "good" 即通过。
type fakeVerifier struct {
	calls int
}

func (f *fakeVerifier) Verify(_ context.Context, _, sig []byte) (bool, error) {
	f.calls++
	return string(sig) == "good", nil
}

func basePayload() *Payload {
	return &Payload{
		LicenseKey:    "LIC-T-1",
		LicenseType:   "standard",
		Customer:      "ACME",
		IssuedAt:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotBefore:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		ExpiresAt:     time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		GraceDays:     7,
		MaxServices:   2,
		ServiceQuotas: ServiceQuotas{"ssl_proxy": 5},
		MaxUsers:      10,
		Issuer:        "test",
	}
}

// writeLicense 按生产格式写一份 License 文件。
func writeLicense(t *testing.T, p *Payload, sig []byte) string {
	t.Helper()
	payloadJSON, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]interface{}{
		"format_version": 2,
		"payload":        json.RawMessage(payloadJSON),
		"signature":      hex.EncodeToString(sig),
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "t.lic")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// newTestClient 构造客户端，时间固定在 p.IssuedAt 之后 1 天。
func newTestClient(t *testing.T, p *Payload, sig []byte) (*Client, *fakeVerifier) {
	t.Helper()
	fv := &fakeVerifier{}
	c := NewWithVerifier(Options{
		LicenseFile:        writeLicense(t, p, sig),
		PublicKey:          "unused",
		CoreBin:            "unused",
		CurrentMachineCode: "MACHINE-A",
		Now: func() time.Time {
			return p.IssuedAt.Add(24 * time.Hour)
		},
	}, fv)
	return c, fv
}

// TestStatusValid 正常 License：Valid 且有明确 State。
func TestStatusValid(t *testing.T) {
	c, fv := newTestClient(t, basePayload(), []byte("good"))

	st := c.Status(context.Background())
	if !st.Valid {
		t.Fatalf("应有效，实际 state=%s reason=%s", st.State, st.Reason)
	}
	if st.State != StateActive {
		t.Errorf("state = %s, want %s", st.State, StateActive)
	}
	if st.Reason != "" {
		t.Errorf("有效时 reason 应为空，实际 %q", st.Reason)
	}
	if st.LicenseKey != "LIC-T-1" {
		t.Errorf("license_key = %q", st.LicenseKey)
	}
	if fv.calls != 1 {
		t.Errorf("验签应调用 1 次，实际 %d", fv.calls)
	}

	// 再次调用应复用缓存
	_ = c.Status(context.Background())
	if fv.calls != 1 {
		t.Errorf("应缓存验签结果，累计调用 %d 次", fv.calls)
	}
}

// TestStatusSignatureFailedFailsSoft 验签失败：
// Status 仍返回快照（不 panic / 不返回 nil），用 Reason 表达原因。
func TestStatusSignatureFailedFailsSoft(t *testing.T) {
	c, _ := newTestClient(t, basePayload(), []byte("bad"))

	st := c.Status(context.Background())
	if st == nil {
		t.Fatal("Status 不应返回 nil")
	}
	if st.Valid {
		t.Error("签名错误时 Valid 应为 false")
	}
	if st.Reason != string(CodeSignatureFailed) {
		t.Errorf("reason = %q, want %q", st.Reason, CodeSignatureFailed)
	}
	// 关键：不得把底层 detail（可能含机器码指纹）带进响应体
	if st.LicenseKey != "" {
		t.Errorf("失败状态不应回显 license_key，实际 %q", st.LicenseKey)
	}
}

// TestPayloadRejectsBadSignature Payload 是严格接口，验签失败必须报错。
func TestPayloadRejectsBadSignature(t *testing.T) {
	c, _ := newTestClient(t, basePayload(), []byte("bad"))

	_, err := c.Payload(context.Background())
	if err == nil {
		t.Fatal("错误签名应被拒绝")
	}
	if !errors.Is(err, ErrSignature) {
		t.Errorf("应为 ErrSignature，实际 %v", err)
	}
}

// TestStatusMachineMismatch 机器码不匹配：拒绝且给出稳定枚举。
func TestStatusMachineMismatch(t *testing.T) {
	p := basePayload()
	p.MachineCode = "MACHINE-B"
	c, _ := newTestClient(t, p, []byte("good"))

	st := c.Status(context.Background())
	if st.Valid {
		t.Error("机器码不匹配时 Valid 应为 false")
	}
	if st.Reason != string(CodeMachineMismatch) {
		t.Errorf("reason = %q, want %q", st.Reason, CodeMachineMismatch)
	}

	// Payload 严格接口也要拒绝
	if _, err := c.Payload(context.Background()); !errors.Is(err, ErrMachine) {
		t.Errorf("Payload 应返回 ErrMachine，实际 %v", err)
	}
}

// TestFailClosedPolicy FailClosed 策略下，加载失败直接不可用。
func TestFailClosedPolicy(t *testing.T) {
	p := basePayload()
	fv := &fakeVerifier{}
	c := NewWithVerifier(Options{
		LicenseFile: filepath.Join(t.TempDir(), "missing.lic"),
		FailPolicy:  FailClosed,
		Now:         func() time.Time { return p.IssuedAt },
	}, fv)

	st := c.Status(context.Background())
	if st.Valid {
		t.Error("FailClosed 下文件缺失应不可用")
	}
	if st.Reason != string(CodeLicenseMissing) {
		t.Errorf("reason = %q, want %q", st.Reason, CodeLicenseMissing)
	}
}

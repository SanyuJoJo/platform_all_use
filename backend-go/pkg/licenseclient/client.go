package licenseclient

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// SignatureVerifier 签名验证抽象。
//
// 生产实现是 CoreVerifier（调用铜锁 license_core）；
// 测试可注入内存实现，避免每个用例都起子进程。
type SignatureVerifier interface {
	Verify(ctx context.Context, data, signature []byte) (bool, error)
}

// FailPolicy License 不可用时业务的行为。
//
// FailSoft  ：加载失败时保留上一份有效授权（默认）。
// FailClosed：任何一次加载失败都视为不可用。
type FailPolicy string

const (
	FailSoft   FailPolicy = "fail_soft"
	FailClosed FailPolicy = "fail_closed"
)

// DefaultFailPolicy 默认选择 FailClosed。
//
// 商业授权默认失败关闭：删除/损坏 License 不能继续以"上一次有效"运行。
// 需要保留旧授权的场景可显式设为 FailSoft。
const DefaultFailPolicy = FailClosed

// Options 客户端装配参数。
type Options struct {
	LicenseFile        string
	CoreBin            string
	PublicKey          string
	CurrentMachineCode string
	UserID             string
	Now                func() time.Time
	FailPolicy         FailPolicy
}

// Client License 客户端，并发安全。
type Client struct {
	opts     Options
	verifier SignatureVerifier

	mu      sync.RWMutex
	payload *Payload
	loaded  bool
	lastErr error
	loadSeq uint64
}

// New 创建客户端，构造时不读文件。
func New(opts Options) *Client {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.FailPolicy == "" {
		opts.FailPolicy = DefaultFailPolicy
	}
	return &Client{opts: opts}
}

// NewWithVerifier 注入自定义验签器（测试用）。
func NewWithVerifier(opts Options, v SignatureVerifier) *Client {
	c := New(opts)
	c.verifier = v
	return c
}

func (c *Client) verifierOrBuild() SignatureVerifier {
	if c.verifier != nil {
		return c.verifier
	}
	return NewCoreVerifier(c.opts.CoreBin, c.opts.PublicKey)
}

func (c *Client) now() time.Time {
	return c.opts.Now()
}

// Reload 重新读取并验签 License 文件。
//
// 失败时保留已加载的 payload：一次读盘失败不该让运行中的系统立刻停摆。
// 失败原因写入 lastErr，仅供本地日志与状态枚举使用，不随响应体外泄。
func (c *Client) Reload(ctx context.Context) error {
	err := c.reload(ctx)
	c.mu.Lock()
	if err != nil && c.opts.FailPolicy == FailClosed {
		c.payload = nil
		c.loaded = false
	}
	c.lastErr = err
	c.mu.Unlock()
	return err
}

func (c *Client) reload(ctx context.Context) error {
	if strings.TrimSpace(c.opts.LicenseFile) == "" {
		return newErr(CodeLicenseMissing, "未配置 License 文件路径")
	}

	raw, err := os.ReadFile(c.opts.LicenseFile)
	if err != nil {
		return &Error{
			Code:    CodeLicenseMissing,
			Message: "读取 License 文件失败",
			Detail:  err.Error(),
		}
	}

	doc, err := ParseDocument(raw)
	if err != nil {
		return err
	}

	sig, err := HexToBytes(doc.SignatureHex)
	if err != nil {
		return err
	}

	ok, err := c.verifierOrBuild().Verify(ctx, doc.PayloadBytes, sig)
	if err != nil {
		return err
	}
	if !ok {
		return newErr(CodeSignatureFailed, "License 签名验证失败")
	}

	if err := doc.Payload.Validate(); err != nil {
		return err
	}

	if c.opts.CurrentMachineCode != "" &&
		!MachineCodeMatches(doc.Payload.MachineCode, c.opts.CurrentMachineCode) {
		return &Error{
			Code: CodeMachineMismatch,
			Message: fmt.Sprintf(
				"License 与本机不匹配（License=%s 本机=%s）",
				Fingerprint(doc.Payload.MachineCode),
				Fingerprint(c.opts.CurrentMachineCode),
			),
		}
	}

	c.mu.Lock()
	c.payload = doc.Payload
	c.loaded = true
	c.loadSeq++
	c.mu.Unlock()
	return nil

}

// current 返回已加载且已验证的 payload。
func (c *Client) current(ctx context.Context) (*Payload, error) {
	c.mu.RLock()
	p, loaded, lastErr := c.payload, c.loaded, c.lastErr
	c.mu.RUnlock()

	if loaded && p != nil {
		return p, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	if err := c.Reload(ctx); err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.payload, nil
}

// Payload 返回授权内容副本。
func (c *Client) Payload(ctx context.Context) (*Payload, error) {
	p, err := c.current(ctx)
	if err != nil {
		return nil, err
	}
	cp := *p
	return &cp, nil
}

// Status 授权状态快照，适合直接给 /license/status 接口使用。
//
// 刻意不含任何底层 detail 文本：机器码指纹、core 的 stderr 都属于
// 设备标识或内部实现，不应出现在可直接展示的响应体里。
type Status struct {
	Valid         bool      `json:"valid"`
	State         string    `json:"state"`
	LicenseKey    string    `json:"license_key"`
	LicenseType   string    `json:"license_type"`
	Customer      string    `json:"customer"`
	ExpiresAt     time.Time `json:"expires_at"`
	DaysRemaining int       `json:"days_remaining"`
	// Reason 稳定的枚举值，如 missing / invalid / signature_failed /
	// machine_mismatch / expired / not_started / core_unavailable。
	// 前端据此决定展示什么，而不是解析自由文本。
	Reason string `json:"reason,omitempty"`
}

// Status 计算当前状态。始终返回快照，不返回 error：
// /license/status 必须永远有结构可渲染，失败原因用 Reason 表达。
func (c *Client) Status(ctx context.Context) *Status {
	now := c.now()

	p, err := c.current(ctx)
	if err != nil {
		return &Status{
			Valid:  false,
			State:  StateExpired,
			Reason: errorCodeOf(err),
		}
	}

	state := p.State(now)
	return &Status{
		Valid:         state == StateActive || state == StateExpiringSoon || state == StateGrace,
		State:         state,
		LicenseKey:    p.LicenseKey,
		LicenseType:   p.LicenseType,
		Customer:      p.Customer,
		ExpiresAt:     p.ExpiresAt,
		DaysRemaining: p.DaysRemaining(now),
	}
}

// errorCodeOf 从 error 取稳定错误码。
func errorCodeOf(err error) string {
	if e, ok := err.(*Error); ok {
		return string(e.Code)
	}
	return string(CodeInternal)
}

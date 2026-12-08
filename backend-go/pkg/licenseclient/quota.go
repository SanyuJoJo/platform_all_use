package licenseclient

import (
	"context"
	"fmt"
)

// CheckServiceQuota 校验某类服务能否再创建一个实例。
//
// service 为 License 服务配额表中的键（如 ssl_proxy、tcps_proxy）；
// current 为当前已创建的实例数。
//
// 区分三种情况，因为运维要做的动作完全不同：
//   - 服务不在配额表中：从未授权，需要购买；
//   - 配额为 0：已显式禁用，需要联系售前开通；
//   - 已达上限：需要扩容。
func (c *Client) CheckServiceQuota(ctx context.Context, service string, current int) error {
	p, err := c.current(ctx)
	if err != nil {
		return err
	}

	now := c.opts.Now()
	switch p.State(now) {
	case StatePending:
		return newErr(CodeLicenseNotStarted, "License 尚未生效")
	case StateActive, StateExpiringSoon, StateGrace:
		// 可用，继续校验配额
	default:
		return newErr(CodeLicenseExpired, "License 已过期")
	}

	quota, authorized := p.QuotaOf(service)
	if !authorized {
		return &Error{
			Code:    CodeServiceNotAuthorized,
			Message: fmt.Sprintf("服务未授权：%s", service),
			Current: current,
		}
	}
	if quota <= 0 {
		return &Error{
			Code:    CodeServiceQuotaExceeded,
			Message: fmt.Sprintf("服务 %s 已禁用（配额为 0）", service),
			Current: current,
			Limit:   0,
		}
	}
	if current >= quota {
		return &Error{
			Code:    CodeServiceQuotaExceeded,
			Message: fmt.Sprintf("服务 %s 实例数已达上限：%d/%d", service, current, quota),
			Current: current,
			Limit:   quota,
		}
	}
	return nil
}

// CheckUserQuota 校验是否还能再创建一个用户。
//
// MaxUsers 为 0 表示不限。
func (c *Client) CheckUserQuota(ctx context.Context, current int) error {
	p, err := c.current(ctx)
	if err != nil {
		return err
	}

	now := c.opts.Now()
	switch p.State(now) {
	case StatePending:
		return newErr(CodeLicenseNotStarted, "License 尚未生效")
	case StateActive, StateExpiringSoon, StateGrace:
	default:
		return newErr(CodeLicenseExpired, "License 已过期")
	}

	if p.MaxUsers == 0 {
		return nil
	}
	if current >= p.MaxUsers {
		return &Error{
			Code:    CodeUserQuotaExceeded,
			Message: fmt.Sprintf("用户数已达上限：%d/%d", current, p.MaxUsers),
			Current: current,
			Limit:   p.MaxUsers,
		}
	}
	return nil
}

// CheckModule 校验某业务模块是否已授权；核心模块始终放行。
func (c *Client) CheckModule(ctx context.Context, moduleID string) error {
	if IsCoreModule(moduleID) {
		return nil
	}

	p, err := c.current(ctx)
	if err != nil {
		return err
	}

	now := c.opts.Now()
	switch p.State(now) {
	case StatePending:
		return newErr(CodeLicenseNotStarted, "License 尚未生效")
	case StateActive, StateExpiringSoon, StateGrace:
		// 可用
	default:
		return newErr(CodeLicenseExpired, "License 已过期")
	}
	if !p.HasModule(moduleID) {
		return newErr(CodeModuleNotAuthorized, fmt.Sprintf("模块未授权：%s", moduleID))
	}
	return nil
}

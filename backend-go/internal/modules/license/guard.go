package license

import (
	"errors"
	"fmt"

	"gorm.io/gorm"

	"backend-go/internal/exception"
	"backend-go/internal/models"
)

// 服务标识常量：与 License 配额表（service_quotas）的键保持一致。
const (
	QuotaServiceSSLProxy  = "ssl_proxy"
	QuotaServiceTCPSProxy = "tcps_proxy"
	QuotaServiceLive      = "live"
	QuotaServiceMedia     = "media"
)

// CheckServiceQuota 校验某类服务能否再创建一个实例。
//
// service 为上面 QuotaService* 之一；current 为当前该服务已存在的实例数。
//
// 语义（与 pkg/licenseclient 保持一致，便于两侧行为一致）：
//   - 服务不在配额表中 → 从未授权，需购买（50013）；
//   - 配额为 0          → 已显式禁用，需开通（50012）；
//   - current >= quota  → 已达上限，需扩容（50012）。
func (s *Service) CheckServiceQuota(service string, current int) error {
	licenseObj, err := s.loadActiveLicense()
	if err != nil {
		return exception.New(exception.CodeInternalError, "查询 License 失败", 500, nil)
	}
	if licenseObj == nil {
		return exception.New(exception.CodeLicenseNotFound, "License不存在", 404, nil)
	}

	if err := s.checkLicenseUsable(licenseObj); err != nil {
		return err
	}

	quota, authorized := licenseObj.ServiceQuota(service)
	if !authorized {
		return exception.New(
			exception.CodeLicenseServiceNotAuth,
			fmt.Sprintf("服务未授权：%s", service),
			403, nil,
		)
	}
	if quota <= 0 {
		return exception.New(
			exception.CodeLicenseServiceQuota,
			fmt.Sprintf("服务 %s 已禁用（配额为 0）", service),
			400, nil,
		)
	}
	if current >= quota {
		return exception.New(
			exception.CodeLicenseServiceQuota,
			fmt.Sprintf("服务 %s 实例数已达上限：%d/%d", service, current, quota),
			400, nil,
		)
	}
	return nil
}

// checkLicenseUsable 校验 License 处于可用期（生效、未过期、机器匹配）。
//
// 宽限期内视为可用：与 v2 payload 的 GraceDays 语义一致，
// 客户来不及续费时业务不应立刻中断。
func (s *Service) checkLicenseUsable(licenseObj *models.License) error {
	now := utcNowNaive()

	if notBefore := licenseObj.EffectiveNotBefore(); !notBefore.IsZero() && now.Before(notBefore) {
		return exception.New(
			exception.CodeLicenseNotStarted,
			fmt.Sprintf("License 尚未生效（生效时间 %s）", notBefore.UTC().Format("2006-01-02")),
			400, nil,
		)
	}
	if now.After(licenseObj.GraceEnd()) {
		return exception.New(exception.CodeLicenseExpired, "License 已过期", 400, nil)
	}
	if licenseObj.MachineCode != nil && *licenseObj.MachineCode != "" &&
		*licenseObj.MachineCode != GetMachineCode() {
		return exception.New(exception.CodeLicenseMachineMismatch, "机器码不匹配", 400, nil)
	}
	return nil
}

// CountInstances 统计某表的行数，作为"当前已用实例数"。
//
// 由调用方传入表名而不是让 license 包反向依赖各业务包，
// 避免 license → ssl_proxy → license 的循环依赖。
func CountInstances(db *gorm.DB, table string) (int, error) {
	var n int64
	if err := db.Table(table).Count(&n).Error; err != nil {
		return 0, err
	}
	return int(n), nil
}

// GuardOptions 强制点策略。
type GuardOptions struct {
	// AllowWhenMissing 未导入 License 时是否放行（默认 true）。
	//
	// 升级到本版本时，存量环境通常尚未导入 License。
	// 若默认阻断，"升级"就等于"停服"，而"未导入"并不等于"未付费"。
	// 需要严格管控的环境显式设为 false。
	AllowWhenMissing bool
}

// DefaultGuardOptions 默认策略：未导入 License 时放行。
func DefaultGuardOptions() GuardOptions {
	return GuardOptions{AllowWhenMissing: true}
}

// ShouldBlock 判断给定 License 校验错误是否应阻断当前操作。
//
// 只有"License 不存在"且策略允许放行时才跳过；
// 过期、机器码不匹配、超配额、服务未授权一律阻断——
// 这些是真实的授权边界，跳过就等于 License 形同虚设。
func (o GuardOptions) ShouldBlock(err error) bool {
	if err == nil {
		return false
	}
	var pe *exception.PlatformError
	if errors.As(err, &pe) && pe.Code == exception.CodeLicenseNotFound {
		return !o.AllowWhenMissing
	}
	return true
}

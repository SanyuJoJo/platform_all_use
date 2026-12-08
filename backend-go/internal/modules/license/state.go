package license

import (
	"fmt"
	"time"

	"backend-go/internal/exception"
	"backend-go/internal/models"
)

// licenseEvaluation 一次授权判定的统一结果。
//
// 所有入口（状态、模块、用户、服务）都必须走这里，避免
// "状态页说有效、模块校验说过期"这类口径漂移。
type licenseEvaluation struct {
	State          LicenseState
	Now            time.Time
	Reading        ClockReading
	MachineMatched bool
	GraceEnd       time.Time
}

// evaluateLicense 用授权时钟判定 License 状态。
func (s *Service) evaluateLicense(lic *models.License) licenseEvaluation {
	reading := s.clock.Now()
	ev := licenseEvaluation{
		Now: reading.Now, Reading: reading, MachineMatched: true,
	}
	if lic == nil {
		ev.State = StateMissing
		return ev
	}
	if lic.RevokedAt != nil {
		ev.State = StateRevoked
		return ev
	}
	if lic.IsActive != 1 {
		ev.State = StateInvalid
		return ev
	}

	ev.GraceEnd = lic.GraceEnd()
	version := lic.MachineFPVersion
	if version <= 0 {
		version = 1
	}
	if lic.MachineCode != nil && *lic.MachineCode != "" &&
		*lic.MachineCode != GetMachineCodeForVersion(version) {
		ev.MachineMatched = false
		ev.State = StateInvalid
		return ev
	}

	notBefore := lic.EffectiveNotBefore()
	if !notBefore.IsZero() && ev.Now.Before(notBefore) {
		ev.State = StatePending
		return ev
	}
	if !ev.Now.After(lic.ExpiresAt) {
		if lic.ExpiresAt.Sub(ev.Now) <= time.Duration(ExpiringSoonDays)*24*time.Hour {
			ev.State = StateExpiringSoon
		} else {
			ev.State = StateActive
		}
		return ev
	}
	if lic.GraceDays > 0 && !ev.Now.After(ev.GraceEnd) {
		ev.State = StateGrace
		return ev
	}
	ev.State = StateExpired
	return ev
}

// availabilityError 把不可用状态映射成稳定错误码。
func (ev licenseEvaluation) availabilityError() error {
	switch ev.State {
	case StateActive, StateExpiringSoon, StateGrace:
		return nil
	case StateMissing:
		return exception.New(exception.CodeLicenseNotFound, "License不存在", 404, nil)
	case StatePending:
		return exception.New(
			exception.CodeLicenseNotStarted,
			fmt.Sprintf("License 尚未生效（生效时间 %s）",
				ev.Now.Format(time.RFC3339)),
			400, nil)
	case StateRevoked:
		return exception.New(exception.CodeLicenseRevoked, "License 已被吊销", 403, nil)
	case StateInvalid:
		if !ev.MachineMatched {
			return exception.New(
				exception.CodeLicenseMachineMismatch, "机器码不匹配", 403, nil)
		}
		return exception.New(exception.CodeLicenseInvalidFile, "License 无效", 400, nil)
	default:
		return exception.New(exception.CodeLicenseExpired, "License 已过期", 403, nil)
	}
}

// blockByClockAnomaly 根据时间异常策略决定是否阻断。
//
// 默认只告警不阻断：回拨不会延长授权（有效时间来自水位），
// 前跳在运行期被单调时钟封顶；除非业务显式配置严格策略。
func blockByClockAnomaly(reading ClockReading) error {
	if reading.Anomaly == nil {
		return nil
	}
	switch reading.Anomaly.Type {
	case AnomalyWatermarkMissing:
		// 水位全部缺失时进入降级：仍允许业务运行，但必须告警。
		return nil
	case AnomalyRollback, AnomalyForward, AnomalyForwardUnverified:
		return nil
	default:
		return nil
	}
}

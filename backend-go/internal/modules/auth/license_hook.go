package auth

// LicenseQuotaChecker 用户数配额校验。
//
// 用接口而不是直接 import license 包：license 依赖 auth（写审计事件），
// 直接反向依赖会形成循环。由 main 注入 license 包提供的实现。
type LicenseQuotaChecker interface {
	CheckUserQuota() error
}

var licenseQuotaChecker LicenseQuotaChecker

// SetLicenseQuotaChecker 注入用户配额校验器。
//
// 传 nil 表示不做校验（测试或未接入 License 的场景）。
func SetLicenseQuotaChecker(c LicenseQuotaChecker) {
	licenseQuotaChecker = c
}

// checkUserQuota 在创建用户前调用；未注入时直接放行。
func checkUserQuota() error {
	if licenseQuotaChecker == nil {
		return nil
	}
	return licenseQuotaChecker.CheckUserQuota()
}

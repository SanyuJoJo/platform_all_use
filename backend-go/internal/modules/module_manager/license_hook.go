package module_manager

// LicenseModuleChecker 模块授权校验。
//
// 用接口注入而不是直接 import license：避免模块管理与 License 相互依赖。
type LicenseModuleChecker interface {
	CheckModuleAuthorized(moduleID string) error
}

var licenseModuleChecker LicenseModuleChecker

// SetLicenseModuleChecker 注入模块授权校验器；nil 表示不校验。
func SetLicenseModuleChecker(c LicenseModuleChecker) {
	licenseModuleChecker = c
}

// checkModuleAuthorized 校验模块是否已授权；未注入时放行。
func checkModuleAuthorized(moduleID string) error {
	if licenseModuleChecker == nil {
		return nil
	}
	return licenseModuleChecker.CheckModuleAuthorized(moduleID)
}

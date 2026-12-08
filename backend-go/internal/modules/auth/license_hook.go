package auth

import "gorm.io/gorm"

// LicenseQuotaChecker 用户数配额校验。
//
// 该接口定义在此，避免直接 import license 造成 license ↔ auth 循环依赖；
// main 注入 license 提供的实现。
type LicenseQuotaChecker interface {
	CheckUserQuota() error
}

// LicenseQuotaReserver 可选：在用户创建事务内原子占位。
//
// 旧实现没有该方法时退化为"创建前检查"。
type LicenseQuotaReserver interface {
	ReserveUserQuota(tx *gorm.DB) error
	ReleaseUserQuota(tx *gorm.DB) error
}

var licenseQuotaChecker LicenseQuotaChecker

// SetLicenseQuotaChecker 注入用户配额校验器。
//
// 传 nil 表示不校验（测试或未接入 License 的场景）。
func SetLicenseQuotaChecker(c LicenseQuotaChecker) {
	licenseQuotaChecker = c
}

// checkUserQuota 在创建用户前调用；未注册时直接放行。
func checkUserQuota() error {
	if licenseQuotaChecker == nil {
		return nil
	}
	return licenseQuotaChecker.CheckUserQuota()
}

// reserveUserQuota 在用户创建事务内占位；未注册 reserver 时退化为 nil。
func reserveUserQuota(tx *gorm.DB) error {
	if r, ok := licenseQuotaChecker.(LicenseQuotaReserver); ok {
		return r.ReserveUserQuota(tx)
	}
	return nil
}

// releaseUserQuota 在用户删除事务内释放。
func releaseUserQuota(tx *gorm.DB) error {
	if r, ok := licenseQuotaChecker.(LicenseQuotaReserver); ok {
		return r.ReleaseUserQuota(tx)
	}
	return nil
}

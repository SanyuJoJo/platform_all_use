package ssl_proxy

// LicenseServiceChecker 服务数量配额校验。
//
// 用接口注入避免 ssl_proxy 与 license 相互依赖。
type LicenseServiceChecker interface {
	CheckServiceQuota(service string, current int) error
}

var licenseServiceChecker LicenseServiceChecker

// SetLicenseServiceChecker 注入服务配额校验器；nil 表示不校验。
func SetLicenseServiceChecker(c LicenseServiceChecker) {
	licenseServiceChecker = c
}

// checkServiceQuota 校验该类服务的实例数上限；未注入时放行。
func checkServiceQuota(service string, current int) error {
	if licenseServiceChecker == nil {
		return nil
	}
	return licenseServiceChecker.CheckServiceQuota(service, current)
}

// checkCreateQuota 统计已配置的代理数并校验配额。
//
// 按"已配置数量"计而不是"运行中数量"：
// 否则停掉一个就能再建一个，配额应用于客户已经拥有的服务规模。
func (s *Service) checkCreateQuota() error {
	if s == nil || s.db == nil {
		return nil
	}
	var n int64
	if err := s.db.Model(&PlatformSSLProxy{}).Count(&n).Error; err != nil {
		return err
	}
	return checkServiceQuota("ssl_proxy", int(n))
}

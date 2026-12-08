package license

import "gorm.io/gorm"

// Guard 把 Service 的校验方法包一层失败策略。
//
// 各业务包只需依赖一个极小的接口（如 CheckUserQuota() error），
// 由 main 注入本类型实例；这样：
//   - 业务包不必 import license，避免 auth ↔ license 循环依赖；
//   - "未导入 License 是否放行"的策略集中在一处，不散落在各业务点。
type Guard struct {
	svc  *Service
	opts GuardOptions
}

// NewGuard 构造带策略的校验入口。
func NewGuard(svc *Service, opts GuardOptions) *Guard {
	return &Guard{svc: svc, opts: opts}
}

// CheckUserQuota 满足 auth 包的 LicenseQuotaChecker 接口。
func (g *Guard) CheckUserQuota() error {
	if g == nil || g.svc == nil {
		return nil
	}
	return g.apply(g.svc.CheckUserQuota())
}

// CheckModuleAuthorized 满足 module_manager 包的 LicenseModuleChecker 接口。
func (g *Guard) CheckModuleAuthorized(moduleID string) error {
	if g == nil || g.svc == nil {
		return nil
	}
	return g.apply(g.svc.CheckModuleAuthorized(moduleID))
}

// CheckServiceQuota 满足代理与直播包的 LicenseServiceChecker 接口。
func (g *Guard) CheckServiceQuota(service string, current int) error {
	if g == nil || g.svc == nil {
		return nil
	}
	return g.apply(g.svc.CheckServiceQuota(service, current))
}

// CheckFeature 功能开关强制点（供业务包通过小接口调用）。
func (g *Guard) CheckFeature(feature string) error {
	if g == nil || g.svc == nil {
		return nil
	}
	return g.apply(g.svc.CheckFeature(feature))
}

// CheckLimit 扩展限制强制点（节点/并发等）。
func (g *Guard) CheckLimit(name string, current int) error {
	if g == nil || g.svc == nil {
		return nil
	}
	return g.apply(g.svc.CheckLimit(name, current))
}

// apply 按策略决定是否把校验错误透传给调用方。
func (g *Guard) apply(err error) error {
	if g.opts.ShouldBlock(err) {
		return err
	}
	return nil
}

// ReserveUserQuota 在业务事务内原子占位（用户创建）。
func (g *Guard) ReserveUserQuota(tx *gorm.DB) error {
	if g == nil || g.svc == nil {
		return nil
	}
	return g.apply(g.svc.ReserveUserQuota(tx))
}

// ReleaseUserQuota 在业务事务内释放（用户删除）。
func (g *Guard) ReleaseUserQuota(tx *gorm.DB) error {
	if g == nil || g.svc == nil {
		return nil
	}
	return g.apply(g.svc.ReleaseUserQuota(tx))
}

// ReserveServiceQuota 在业务事务内原子占位（服务实例创建）。
func (g *Guard) ReserveServiceQuota(tx *gorm.DB, service string) error {
	if g == nil || g.svc == nil {
		return nil
	}
	return g.apply(g.svc.ReserveServiceQuota(tx, service))
}

// ReleaseServiceQuota 在业务事务内释放（服务实例删除）。
func (g *Guard) ReleaseServiceQuota(tx *gorm.DB, service string) error {
	if g == nil || g.svc == nil {
		return nil
	}
	return g.apply(g.svc.ReleaseServiceQuota(tx, service))
}

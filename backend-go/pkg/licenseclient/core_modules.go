package licenseclient

// coreModules 平台基础设施模块：不随 License 开关而失效。
//
// 与平台侧 license.CoreModulesBypass 保持同一份清单。
// 这里刻意复制而不是 import：本包是给外部程序用的公共库，
// 不应依赖平台内部模块；两份清单是否漂移由 CI 的一致性检查兜住。
var coreModules = map[string]struct{}{
	"auth":           {},
	"platform":       {},
	"module_manager": {},
	"audit_log":      {},
	"license":        {},
	"media":          {},
}

// IsCoreModule 判断是否为平台核心模块。
func IsCoreModule(moduleID string) bool {
	_, ok := coreModules[moduleID]
	return ok
}

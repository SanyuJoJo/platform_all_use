package exception

// 统一错误码常量。
//
// P5 阶段（License 管理）补充 50001~50010。
// v1.4 阶段（动态路由/菜单）补充 60001~60102。
const (
	// ---- 通用成功 ----
	CodeSuccess = 0
	// ---- 通用错误 ----
	CodeParamInvalid   = 90001 // 请求参数错误
	CodeNotFound       = 90002 // 资源不存在
	CodeDataConflict   = 90003 // 数据冲突
	CodeValidationFail = 90004 // 请求体验证失败
	CodeInternalError  = 99999 // 服务器内部错误
	// ---- 认证相关 ----
	CodeAuthUnauthorized   = 10001
	CodeAuthForbidden      = 10002
	CodeAuthOldPasswordErr = 10003
	CodeAuthPasswordDiff   = 10004
	CodeAuthUserNotFound   = 10005
	CodeAuthPasswordFormat = 10007
	// ---- 用户管理相关 ----
	CodeAuthUsernameExists    = 10000
	CodeAuthUsernameFormat    = 10006
	CodeAuthEmailExists       = 10009
	CodeAuthCannotDeleteSelf  = 10010
	CodeAuthCannotDisableSelf = 10011
	// ---- 角色管理相关 ----
	CodeAuthRoleCodeExists      = 20001
	CodeAuthRoleNotFound        = 20002
	CodeAuthSystemRoleProtected = 20003
	CodeAuthRoleNameExists      = 20004
	CodeAuthRoleInUse           = 20005
	// ---- 权限管理相关 ----
	CodeAuthPermissionNotFound       = 20052
	CodeAuthPermissionModuleConflict = 20053
	CodeAuthPermissionCodeFormat     = 20054
	// ---- 权限相关 ----
	CodePermissionDenied = 20051
	// ---- 模块管理相关 ----
	CodeModuleDependencyMissing  = 30001
	CodeModuleExists             = 30002
	CodeModuleNotFound           = 30003
	CodeModuleManifestInvalid    = 30004
	CodeModuleDependencyConflict = 30006
	CodeModuleConfigInvalid      = 30007
	CodeModuleEntryNotFound      = 30008
	CodeModuleLoadFailed         = 30009
	CodeModuleIDInvalid          = 30010
	CodeModuleInUse              = 30011
	CodeModuleZipInvalid         = 30012
	CodeModuleCoreProtected      = 30013
	CodeModuleVersionInvalid     = 30015
	// ---- 日志审计相关 ----
	CodeAuditLogInvalidTimeRange = 40001
	CodeAuditLogNotFound         = 40002
	CodeAuditLogExportFormat     = 40004
	CodeAuditLogExportFailed     = 40005
	// ---- License 管理相关（v1.0 新增）----
	CodeLicenseInvalidFile     = 50001 // License 文件无效
	CodeLicenseExpired         = 50002 // License 已过期
	CodeLicenseSignatureFailed = 50003 // License 签名验证失败
	CodeLicenseAlreadyActive   = 50004 // License 已激活
	CodeLicenseActivationCode  = 50005 // 激活码无效
	CodeLicenseMachineMismatch = 50006 // 机器码不匹配
	CodeLicenseModuleNotAuth   = 50007 // 模块未授权
	CodeLicenseUserQuotaExceed = 50008 // 用户数超限
	CodeLicenseNotFound        = 50009 // License 不存在
	CodeLicenseTypeUnsupported = 50010 // License 类型不支持
	// ---- License v2（服务数量 / 生效时间）----
	CodeLicenseNotStarted     = 50011 // License 尚未生效（早于 not_before）
	CodeLicenseServiceQuota   = 50012 // 服务实例数超限
	CodeLicenseServiceNotAuth = 50013 // 服务未授权
	// ---- License v3（时钟 / 吊销 / 密封）----
	CodeLicenseClockRollback      = 50014 // 检测到系统时间回拨
	CodeLicenseClockForward       = 50015 // 检测到系统时间前跳
	CodeLicenseTrustedTimeUnavail = 50016 // 可信时间不可用
	CodeLicenseRevoked            = 50017 // 授权已吊销
	CodeLicenseVersionUnsupported = 50018 // 文件版本不支持
	CodeLicenseKeyIDUnknown       = 50019 // 签名/加密密钥 ID 未知
	CodeLicenseOfflineTooLong     = 50020 // 离线超过最大天数
	CodeLicenseInstallMismatch    = 50021 // 安装标识不匹配
	CodeLicenseActivationUsed     = 50022 // 激活码已使用
	CodeLicenseClockStateMissing  = 50023 // 水位全部缺失
	CodeLicenseProductMismatch    = 50024 // 产品标识不匹配
	CodeLicenseSealedFormat       = 50025 // 密封格式/长度/magic 非法
	CodeLicenseDecryptFailed      = 50026 // 解封失败（密钥不符/损坏）
	CodeLicenseRecipientMismatch  = 50027 // 接收方指纹不匹配
	CodeLicenseCodecFailed        = 50028 // 压缩/填充/CBOR 失败
	CodeLicenseRequestSigInvalid  = 50029 // 申请签名无效
	CodeLicenseFeatureNotAuth     = 50030 // 功能开关未授权
	// ---- 菜单管理相关（v1.4 新增，动态路由）----
	CodeMenuNotFound      = 60001 // 菜单不存在
	CodeMenuHasChildren   = 60002 // 存在子菜单，无法删除
	CodeMenuNameExists    = 60003 // 同级菜单名已存在
	CodeMenuPathExists    = 60004 // 路由地址已存在
	CodeMenuTypeInvalid   = 60005 // 菜单类型无效（M/C/F）
	CodeMenuParentInvalid = 60006 // 父菜单无效（不存在/环/自身）
	// ---- 路由权限管理相关（v1.4 新增）----
	CodeRoutePermNotFound = 60101 // 路由权限不存在
	CodeRoutePermConflict = 60102 // 路由权限映射已存在
)

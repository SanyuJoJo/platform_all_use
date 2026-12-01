package licenseclient

import (
	"fmt"
)

// ErrorCode 客户端错误码。
//
// 与 internal/exception 中的平台错误码刻意分开：
// 本包是给外部业务程序用的公共库，不应反向依赖平台内部包。
type ErrorCode string

const (
	// CodeLicenseMissing License 文件不存在或未加载。
	CodeLicenseMissing ErrorCode = "license_missing"
	// CodeLicenseInvalid License 文件格式无效。
	CodeLicenseInvalid ErrorCode = "license_invalid"
	// CodeSignatureFailed 签名验证失败。
	CodeSignatureFailed ErrorCode = "signature_failed"
	// CodeMachineMismatch 机器码不匹配。
	CodeMachineMismatch ErrorCode = "machine_mismatch"
	// CodeLicenseExpired License 已过期且超出宽限期。
	CodeLicenseExpired ErrorCode = "license_expired"
	// CodeLicenseNotStarted License 尚未到生效时间。
	CodeLicenseNotStarted ErrorCode = "license_not_started"
	// CodeServiceNotAuthorized 该服务未授权。
	CodeServiceNotAuthorized ErrorCode = "service_not_authorized"
	// CodeServiceQuotaExceeded 该服务实例数已达上限。
	CodeServiceQuotaExceeded ErrorCode = "service_quota_exceeded"
	// CodeUserQuotaExceeded 用户数已达上限。
	CodeUserQuotaExceeded ErrorCode = "user_quota_exceeded"
	// CodeModuleNotAuthorized 该模块未授权。
	CodeModuleNotAuthorized ErrorCode = "module_not_authorized"
	// CodeCoreUnavailable license_core 不可用。
	CodeCoreUnavailable ErrorCode = "core_unavailable"
	// CodeInternal 内部错误。
	CodeInternal ErrorCode = "internal_error"
)

// Error 客户端错误。
//
// 实现 Is 以便业务侧用 errors.Is 做精确分支：
//
//	if errors.Is(err, licenseclient.ErrServiceQuota) { ... }
type Error struct {
	Code    ErrorCode
	Message string
	// Detail 底层原因（如 core 的 stderr），仅用于日志，不直接展示给用户。
	Detail string
	// Current 配额类错误附带：当前已用量。
	Current int
	// Limit 配额类错误附带：上限。
	Limit int
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Detail)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Is 实现 errors.Is 的码级匹配：错误码相同即命中。
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok || t == nil {
		return false
	}
	return e.Code == t.Code
}

// 预定义哨兵，配合 errors.Is 使用。
var (
	ErrMissing          = &Error{Code: CodeLicenseMissing}
	ErrInvalid          = &Error{Code: CodeLicenseInvalid}
	ErrSignature        = &Error{Code: CodeSignatureFailed}
	ErrMachine          = &Error{Code: CodeMachineMismatch}
	ErrExpired          = &Error{Code: CodeLicenseExpired}
	ErrNotStarted       = &Error{Code: CodeLicenseNotStarted}
	ErrServiceNotAuthed = &Error{Code: CodeServiceNotAuthorized}
	ErrServiceQuota     = &Error{Code: CodeServiceQuotaExceeded}
	ErrUserQuota        = &Error{Code: CodeUserQuotaExceeded}
	ErrModuleNotAuthed  = &Error{Code: CodeModuleNotAuthorized}
	ErrCore             = &Error{Code: CodeCoreUnavailable}
)

func newErr(code ErrorCode, message string) *Error {
	return &Error{Code: code, Message: message}
}

func newQuotaErr(code ErrorCode, current, limit int, message string) *Error {
	return &Error{
		Code:    code,
		Message: message,
		Current: current,
		Limit:   limit,
	}
}

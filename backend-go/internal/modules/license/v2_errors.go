package license

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"backend-go/internal/exception"
)

// sha256Hex 小写 hex 的 SHA-256 摘要。
func sha256Hex(s string) string {
	digest := sha256.Sum256([]byte(strings.TrimSpace(s)))
	return hex.EncodeToString(digest[:])
}

// ---------------------------------------------------------------------------
// 错误构造（复用 exception 包，保证响应码与既有约定一致）
// ---------------------------------------------------------------------------

func newInvalidFileError(msg string) error {
	return exception.New(exception.CodeLicenseInvalidFile, msg, 400, nil)
}

func newSignatureError(msg string) error {
	return exception.New(exception.CodeLicenseSignatureFailed, msg, 400, nil)
}

func newModuleNotAuthError(msg string) error {
	return exception.New(exception.CodeLicenseModuleNotAuth, msg, 403, nil)
}

func newLicenseRequiredError(msg string) error {
	return exception.New(exception.CodeLicenseNotFound, msg, 404, nil)
}

func newServiceQuotaError(msg string) error {
	return exception.New(exception.CodeLicenseServiceQuota, msg, 400, nil)
}

func newServiceNotAuthError(msg string) error {
	return exception.New(exception.CodeLicenseServiceNotAuth, msg, 403, nil)
}

func newMachineMismatchError(msg string) error {
	return exception.New(exception.CodeLicenseMachineMismatch, msg, 400, nil)
}

func newExpiredError(msg string) error {
	return exception.New(exception.CodeLicenseExpired, msg, 400, nil)
}

func newNotStartedError(msg string) error {
	return exception.New(exception.CodeLicenseNotStarted, msg, 400, nil)
}

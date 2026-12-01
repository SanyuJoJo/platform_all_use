package licenseclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// license_core 的退出码约定，与 C 侧保持一致。
const (
	coreOK          = 0
	coreBadArgs     = 1
	coreKeyError    = 2
	coreSigFormat   = 3
	coreIOError     = 4
	coreVerifyFail  = 5
	coreCryptoError = 9
)

// CoreVerifier 通过外部 license_core 二进制做 SM2-SM3 验签。
//
// 为什么不自己实现 SM2：
//   - 项目所有国密运算统一走铜锁，多一套实现就多一个需要审计的密码库；
//   - 本包作为公共 SDK 被业务程序引用，不应把密码库的编译负担带给业务。
//
// 调用约束（均与安全相关）：
//   - 只走 argv，绝不拼 shell 字符串；canonical 字节从 stdin 灌入，
//     不落中间文件、不进命令行（避免 ps 与 /proc 泄漏票据内容）；
//   - 每次调用都有超时，避免子进程挂死把调用方拖住；
//   - 退出码即语义，stderr 只作排障附注，不参与判定。
type CoreVerifier struct {
	// Bin license_core 可执行文件路径。
	Bin string
	// PubKey SM2 公钥（PEM）路径。
	PubKey string
	// UserID 可选：SM2 用户 ID 的 hex 表示，空表示沿用默认。
	UserID string
	// Timeout 单次调用超时，零值按 5s。
	Timeout time.Duration
}

// NewCoreVerifier 构造基于外部二进制的验签器。
func NewCoreVerifier(binPath, pubKeyPath string) *CoreVerifier {
	return &CoreVerifier{
		Bin:     binPath,
		PubKey:  pubKeyPath,
		Timeout: 5 * time.Second,
	}
}

// Verify 实现 SignatureVerifier。
//
// data 与 signature 均为二进制。license_core 的 --in - 从 stdin 读 data，
// 但签名参数只支持路径，故签名落到临时目录（0600、用后即删）。
func (v *CoreVerifier) Verify(ctx context.Context, data, signature []byte) (bool, error) {
	if v == nil || strings.TrimSpace(v.Bin) == "" {
		return false, newErr(CodeCoreUnavailable, "未配置 license_core 路径")
	}
	if _, err := os.Stat(v.Bin); err != nil {
		return false, &Error{
			Code:    CodeCoreUnavailable,
			Message: "license_core 不可用",
			Detail:  err.Error(),
		}
	}
	if strings.TrimSpace(v.PubKey) == "" {
		return false, newErr(CodeCoreUnavailable, "未配置 License 公钥")
	}

	dir, err := os.MkdirTemp("", "licverify")
	if err != nil {
		return false, &Error{
			Code:    CodeInternal,
			Message: "创建临时目录失败",
			Detail:  err.Error(),
		}
	}
	defer os.RemoveAll(dir)

	sigPath := filepath.Join(dir, "sig.bin")
	if err := os.WriteFile(sigPath, signature, 0o600); err != nil {
		return false, &Error{
			Code:    CodeInternal,
			Message: "写入签名临时文件失败",
			Detail:  err.Error(),
		}
	}

	timeout := v.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{"verify", "--pub", v.PubKey, "--in", "-", "--sig", sigPath}
	if strings.TrimSpace(v.UserID) != "" {
		args = append(args, "--id", strings.TrimSpace(v.UserID))
	}

	cmd := exec.CommandContext(callCtx, v.Bin, args...)
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	err = cmd.Run()
	if err == nil {
		return true, nil
	}

	if callCtx.Err() == context.DeadlineExceeded {
		return false, newErr(CodeCoreUnavailable, "license_core 验签超时")
	}

	detail := strings.TrimSpace(stderr.String())

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		switch exitErr.ExitCode() {
		case coreVerifyFail:
			return false, nil
		case coreKeyError:
			return false, &Error{
				Code:    CodeCoreUnavailable,
				Message: "License 公钥加载失败",
				Detail:  detail,
			}
		case coreSigFormat:
			return false, &Error{
				Code:    CodeSignatureFailed,
				Message: "签名格式无效",
				Detail:  detail,
			}
		case coreIOError:
			return false, &Error{
				Code:    CodeInternal,
				Message: "license_core 文件 IO 失败",
				Detail:  detail,
			}
		}
		return false, &Error{
			Code:    CodeCoreUnavailable,
			Message: fmt.Sprintf("license_core 调用失败（exit=%d）", exitErr.ExitCode()),
			Detail:  detail,
		}
	}

	return false, &Error{
		Code:    CodeCoreUnavailable,
		Message: "无法执行 license_core",
		Detail:  err.Error(),
	}
}

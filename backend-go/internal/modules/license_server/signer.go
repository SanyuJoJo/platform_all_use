package license_server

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

// CoreSigner 通过外部 license_core 二进制做 SM2-SM3 签名。
//
// 私钥只存在于签发服务端；产品机只内嵌公钥。
// 本类型不做任何密码运算，只负责把 canonical 字节喂给 license_core，
// 与产品侧 CoreVerifier 共用同一个二进制，避免"签发用 A、验签用 B"。
type CoreSigner struct {
	// Bin license_core 可执行文件路径。
	Bin string
	// PrivateKey SM2 私钥（PEM）路径。
	PrivateKey string
	// UserID 可选 SM2 用户 ID（hex）。
	UserID string
	// Timeout 单次签名超时，零值按 10s。
	Timeout time.Duration
}

// license_core 的退出码约定。
const (
	coreSignOK        = 0
	coreSignBadArgs   = 1
	coreSignKeyError  = 2
	coreSignBadSig    = 3
	coreSignIOError   = 4
	coreSignCryptoErr = 9
)

// NewCoreSigner 构造签名器。
func NewCoreSigner(bin, privateKey string) *CoreSigner {
	return &CoreSigner{Bin: bin, PrivateKey: privateKey, Timeout: 10 * time.Second}
}

// Sign 对 canonical 字节签名，返回 DER 签名。
//
// canonical 从 stdin 灌入，不落中间文件、不进命令行参数，
// 避免 ps 与 /proc/<pid>/cmdline 泄漏授权内容。
func (s *CoreSigner) Sign(ctx context.Context, canonical []byte) ([]byte, error) {
	if s == nil || strings.TrimSpace(s.Bin) == "" {
		return nil, fmt.Errorf("未配置 license_core 路径")
	}
	if _, err := os.Stat(s.Bin); err != nil {
		return nil, fmt.Errorf("license_core 不可用: %w", err)
	}
	if strings.TrimSpace(s.PrivateKey) == "" {
		return nil, fmt.Errorf("未配置 SM2 私钥路径")
	}
	if _, err := os.Stat(s.PrivateKey); err != nil {
		return nil, fmt.Errorf("SM2 私钥不可读: %w", err)
	}

	dir, err := os.MkdirTemp("", "licsign")
	if err != nil {
		return nil, fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(dir)

	sigPath := filepath.Join(dir, "sig.der")

	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{"sign", "--key", s.PrivateKey, "--in", "-", "--out", sigPath}
	if strings.TrimSpace(s.UserID) != "" {
		args = append(args, "--id", strings.TrimSpace(s.UserID))
	}

	cmd := exec.CommandContext(callCtx, s.Bin, args...)
	cmd.Stdin = bytes.NewReader(canonical)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if callCtx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("license_core 签名超时")
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			detail := strings.TrimSpace(stderr.String())
			switch exitErr.ExitCode() {
			case coreSignKeyError:
				return nil, fmt.Errorf("SM2 私钥加载失败: %s", detail)
			case coreSignBadArgs:
				return nil, fmt.Errorf("license_core 参数错误: %s", detail)
			case coreSignIOError:
				return nil, fmt.Errorf("license_core 文件 IO 失败: %s", detail)
			case coreSignBadSig, coreSignCryptoErr:
				return nil, fmt.Errorf("license_core 签名失败: %s", detail)
			}
			return nil, fmt.Errorf("license_core 退出码 %d: %s", exitErr.ExitCode(), detail)
		}
		return nil, fmt.Errorf("无法执行 license_core: %w", err)
	}

	sig, err := os.ReadFile(sigPath)
	if err != nil {
		return nil, fmt.Errorf("读取签名结果失败: %w", err)
	}
	if len(sig) == 0 {
		return nil, fmt.Errorf("license_core 返回空签名")
	}
	return sig, nil
}

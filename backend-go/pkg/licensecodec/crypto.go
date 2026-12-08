package licensecodec

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Crypto 密码原语抽象。
type Crypto interface {
	Sign(ctx context.Context, kid string, data []byte) ([]byte, error)
	Verify(ctx context.Context, kid string, data, sig []byte) (bool, error)
	Encrypt(ctx context.Context, recipientPub []byte, plain []byte) ([]byte, error)
	Decrypt(ctx context.Context, installKeyID string, wrapped []byte) ([]byte, error)
	SealAEAD(key, nonce, plain, aad []byte) ([]byte, error)
	OpenAEAD(key, nonce, ct, aad []byte) ([]byte, error)
	SM3(data []byte) []byte
}

// CoreCrypto 通过外部 license_core 执行国密运算。
//
// 私钥路径只在厂商侧有效；产品侧只配置 VerifyPub。
type CoreCrypto struct {
	Bin        string
	SignKey    string // 厂商签发私钥；产品侧为空
	VerifyPub  string // 厂商签发公钥
	DecryptKey string // 本机安装私钥；厂商侧可为空
	Timeout    time.Duration
}

// NewCoreCrypto 构造。
func NewCoreCrypto(bin, signKey, verifyPub, decryptKey string) *CoreCrypto {
	return &CoreCrypto{
		Bin: bin, SignKey: signKey, VerifyPub: verifyPub,
		DecryptKey: decryptKey, Timeout: 10 * time.Second,
	}
}

func (c *CoreCrypto) timeout() time.Duration {
	if c == nil || c.Timeout <= 0 {
		return 10 * time.Second
	}
	return c.Timeout
}

func (c *CoreCrypto) run(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	if c == nil || strings.TrimSpace(c.Bin) == "" {
		return nil, errors.New("license_core 未配置")
	}
	if _, err := os.Stat(c.Bin); err != nil {
		return nil, fmt.Errorf("license_core 不可用: %w", err)
	}
	callCtx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()

	cmd := exec.CommandContext(callCtx, c.Bin, args...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	if callCtx.Err() == context.DeadlineExceeded {
		return nil, errors.New("license_core 超时")
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		detail := strings.TrimSpace(stderr.String())
		switch code {
		case 5:
			return nil, ErrSignature
		case 6, 8:
			return nil, ErrDecrypt
		case 2, 9:
			return nil, fmt.Errorf("license_core 密码库错误(%d): %s", code, detail)
		case 3:
			return nil, ErrFormat
		default:
			return nil, fmt.Errorf("license_core 失败(%d): %s", code, detail)
		}
	}
	return nil, fmt.Errorf("无法执行 license_core: %w", err)
}

// Sign 对 data 做 SM2-SM3 签名，返回 raw64。
func (c *CoreCrypto) Sign(ctx context.Context, _ string, data []byte) ([]byte, error) {
	if strings.TrimSpace(c.SignKey) == "" {
		return nil, errors.New("未配置签发私钥")
	}
	out, err := c.run(ctx, data, "sign", "--key", c.SignKey, "--in", "-", "--out", "-", "--sig-format", "raw64")
	if err != nil {
		return nil, err
	}
	if len(out) != SignatureLen {
		return nil, ErrFormat
	}
	return out, nil
}

// Verify 验签 raw64。
func (c *CoreCrypto) Verify(ctx context.Context, _ string, data, sig []byte) (bool, error) {
	if strings.TrimSpace(c.VerifyPub) == "" {
		return false, errors.New("未配置验签公钥")
	}
	return c.VerifyWithPub(ctx, nil, data, sig)
}

// VerifyWithPub 用指定 PEM 公钥验签；pub 为空时用 VerifyPub。
func (c *CoreCrypto) VerifyWithPub(ctx context.Context, pub []byte, data, sig []byte) (bool, error) {
	if len(sig) != SignatureLen {
		return false, ErrFormat
	}
	pubPath := strings.TrimSpace(c.VerifyPub)
	dir := ""
	if len(pub) > 0 {
		var err error
		dir, err = os.MkdirTemp("", "licverifypub")
		if err != nil {
			return false, err
		}
		defer os.RemoveAll(dir)
		pubPath = filepath.Join(dir, "pub.pem")
		if err := os.WriteFile(pubPath, pub, 0o600); err != nil {
			return false, err
		}
	}
	if pubPath == "" {
		return false, errors.New("未配置验签公钥")
	}

	dir2, err := os.MkdirTemp("", "licverify")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir2)
	sigPath := filepath.Join(dir2, "sig.raw")
	if err := os.WriteFile(sigPath, sig, 0o600); err != nil {
		return false, err
	}
	_, err = c.run(ctx, data, "verify", "--pub", pubPath, "--in", "-", "--sig", sigPath, "--sig-format", "raw64")
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrSignature) {
		return false, nil
	}
	return false, err
}

// Encrypt 用接收方公钥（PEM）封装内容密钥。
func (c *CoreCrypto) Encrypt(ctx context.Context, recipientPub []byte, plain []byte) ([]byte, error) {
	dir, err := os.MkdirTemp("", "licenc")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	pubPath := filepath.Join(dir, "pub.pem")
	if err := os.WriteFile(pubPath, recipientPub, 0o600); err != nil {
		return nil, err
	}
	return c.run(ctx, plain, "sm2-encrypt", "--pub", pubPath, "--in", "-", "--out", "-")
}

// Decrypt 用安装私钥解出内容密钥。
func (c *CoreCrypto) Decrypt(ctx context.Context, _ string, wrapped []byte) ([]byte, error) {
	if strings.TrimSpace(c.DecryptKey) == "" {
		return nil, errors.New("未配置安装私钥")
	}
	out, err := c.run(ctx, wrapped, "sm2-decrypt", "--key", c.DecryptKey, "--in", "-", "--out", "-")
	if err != nil {
		return nil, err
	}
	if len(out) != 16 {
		return nil, ErrDecrypt
	}
	return out, nil
}

// SealAEAD SM4-GCM 加密，输出 ct||tag。
func (c *CoreCrypto) SealAEAD(key, nonce, plain, aad []byte) ([]byte, error) {
	return c.aead(true, key, nonce, plain, aad)
}

// OpenAEAD SM4-GCM 解密。
func (c *CoreCrypto) OpenAEAD(key, nonce, ct, aad []byte) ([]byte, error) {
	return c.aead(false, key, nonce, ct, aad)
}

func (c *CoreCrypto) aead(encrypt bool, key, nonce, data, aad []byte) ([]byte, error) {
	if len(key) != 16 || len(nonce) != 12 {
		return nil, ErrFormat
	}
	dir, err := os.MkdirTemp("", "licaead")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	keyPath := filepath.Join(dir, "ck.bin")
	aadPath := filepath.Join(dir, "aad.bin")
	if err := os.WriteFile(keyPath, key, 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(aadPath, aad, 0o600); err != nil {
		return nil, err
	}
	cmd := "aead-open"
	if encrypt {
		cmd = "aead-seal"
	}
	return c.run(context.Background(), data, cmd,
		"--key-file", keyPath,
		"--nonce", hex.EncodeToString(nonce),
		"--aad-file", aadPath,
		"--in", "-", "--out", "-")
}

// SM3 返回 32 字节摘要；失败返回 nil。
func (c *CoreCrypto) SM3(data []byte) []byte {
	out, err := c.run(context.Background(), data, "sm3", "--in", "-", "--out", "-")
	if err != nil || len(out) != 32 {
		return nil
	}
	return out
}

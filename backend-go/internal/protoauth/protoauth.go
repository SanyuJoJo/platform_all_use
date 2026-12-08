// Package protoauth 提供协议级登录探测的共享实现。
//
// 仅用于已授权范围内的弱口令验证；所有函数只完成一次登录尝试，
// 不读取业务数据、不写入目标系统。调用方负责范围校验、速率限制和
// 凭据脱敏。连接必须由调用方注入（直连 / 代理 / Relay），本包不自行
// 建立出站连接。
package protoauth

import (
	"context"
	"net"
	"strings"
	"time"
)

// DialFunc 与 net.Dialer.DialContext 兼容，便于复用 Transport / Relay。
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// AuthResult 一次协议级登录尝试的结果。
type AuthResult struct {
	OK   bool
	Lock bool
}

// DialWithTimeout 建立连接并设置统一读写超时。
func DialWithTimeout(ctx context.Context, dial DialFunc, addr string, connectTimeout, ioTimeout time.Duration) (net.Conn, error) {
	if connectTimeout <= 0 {
		connectTimeout = 8 * time.Second
	}
	if ioTimeout <= 0 {
		ioTimeout = 10 * time.Second
	}
	dctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	conn, err := dial(dctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(ioTimeout))
	return conn, nil
}

// SplitDomainUser 支持 DOMAIN\user、user@domain 和 user 三种写法。
// 返回用户名、域；未显式指定域时返回空串。
func SplitDomainUser(raw string) (user, domain string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if idx := strings.Index(raw, `\`); idx >= 0 {
		return raw[idx+1:], raw[:idx]
	}
	if idx := strings.LastIndex(raw, "@"); idx > 0 && idx < len(raw)-1 {
		return raw[:idx], raw[idx+1:]
	}
	return raw, ""
}

// IsLockSignal 判断错误文本是否代表账号锁定/封禁，需要立即中止后续尝试。
func IsLockSignal(msg string) bool {
	s := strings.ToLower(msg)
	for _, k := range []string{
		"too many", "locked", "lockout", "blocked", "disabled",
		"account is locked", "账号已锁定", "帐户已锁定", "尝试次数过多",
	} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

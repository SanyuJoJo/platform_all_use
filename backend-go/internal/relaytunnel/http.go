package relaytunnel

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TunnelPath 隧道升级端点路径。
const TunnelPath = "/api/v1/pentest/relay/agent/tunnel"

// ClientConnect 由 Agent 发起 HTTP Upgrade，建立到平台的隧道长连接。
func ClientConnect(ctx context.Context, baseURL, token, agentID string, insecure bool) (net.Conn, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("平台地址非法")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("不支持的平台协议 %q", u.Scheme)
	}
	host := u.Host
	if u.Port() == "" {
		if scheme == "https" {
			host = net.JoinHostPort(u.Hostname(), "443")
		} else {
			host = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if scheme == "https" {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: u.Hostname(), InsecureSkipVerify: insecure})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("隧道 TLS 握手失败: %w", err)
		}
		conn = tlsConn
	}
	path := strings.TrimRight(u.Path, "/") + TunnelPath
	req := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nX-Relay-Agent-Id: %s\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n",
		path, u.Host, token, agentID, UpgradeProtocol,
	)
	if _, err := io.WriteString(conn, req); err != nil {
		_ = conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("隧道升级失败: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		preview, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		_ = resp.Body.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("隧道升级被拒绝: %s %s", resp.Status, strings.TrimSpace(string(preview)))
	}
	_ = conn.SetDeadline(time.Time{})
	return NewBufferedConn(conn, br), nil
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// NewBufferedConn 保留 HTTP 升级后缓冲区中的残留字节。
func NewBufferedConn(conn net.Conn, r *bufio.Reader) net.Conn {
	if r != nil && r.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: r}
	}
	return conn
}

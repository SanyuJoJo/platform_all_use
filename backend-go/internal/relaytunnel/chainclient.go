package relaytunnel

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxChainHops = 16

// DialViaChain 通过代理链建立到目标的 TCP 连接。
// 支持 HTTP CONNECT（Basic 认证）与 SOCKS5（可选用户名密码）。
func DialViaChain(ctx context.Context, dial DialFunc, hops []ProxyHop, target string) (net.Conn, error) {
	if len(hops) == 0 {
		return dial(ctx, "tcp", target)
	}
	if len(hops) > maxChainHops {
		return nil, fmt.Errorf("代理链最多 %d 跳", maxChainHops)
	}
	for _, hop := range hops {
		if hop.Host == "" || hop.Port <= 0 || hop.Port > 65535 {
			return nil, fmt.Errorf("代理跳地址非法")
		}
		switch normalizeHopType(hop.Type) {
		case "http", "socks5":
		default:
			return nil, fmt.Errorf("不支持的代理类型 %s", hop.Type)
		}
	}
	first := hops[0]
	conn, err := dial(ctx, "tcp", net.JoinHostPort(first.Host, strconv.Itoa(first.Port)))
	if err != nil {
		return nil, fmt.Errorf("连接第 1 跳失败: %w", err)
	}
	for i, hop := range hops {
		if hop.TLS {
			tlsConn := tls.Client(conn, &tls.Config{
				ServerName:         hopTLSServerName(hop),
				InsecureSkipVerify: !hop.TLSVerify,
			})
			hctx := ctx
			var cancel context.CancelFunc
			if _, ok := ctx.Deadline(); !ok {
				hctx, cancel = context.WithTimeout(ctx, 10*time.Second)
			}
			hsErr := tlsConn.HandshakeContext(hctx)
			if cancel != nil {
				cancel()
			}
			if hsErr != nil {
				_ = conn.Close()
				return nil, fmt.Errorf("第 %d 跳 TLS 失败: %w", i+1, hsErr)
			}
			conn = tlsConn
		}
		next := target
		if i+1 < len(hops) {
			next = net.JoinHostPort(hops[i+1].Host, strconv.Itoa(hops[i+1].Port))
		}
		conn, err = connectThroughHop(ctx, hop, conn, next)
		if err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("第 %d 跳连接 %s 失败: %w", i+1, next, err)
		}
	}
	return conn, nil
}

func normalizeHopType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "http", "http_connect", "https", "https_connect":
		return "http"
	case "socks5", "socks":
		return "socks5"
	default:
		return strings.ToLower(strings.TrimSpace(t))
	}
}

func hopTLSServerName(hop ProxyHop) string {
	if strings.TrimSpace(hop.TLSServerName) != "" {
		return hop.TLSServerName
	}
	return hop.Host
}

func connectThroughHop(ctx context.Context, hop ProxyHop, conn net.Conn, target string) (net.Conn, error) {
	timeout := 10 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
		if timeout <= 0 {
			return conn, context.DeadlineExceeded
		}
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	defer func() { _ = conn.SetDeadline(time.Time{}) }()
	switch normalizeHopType(hop.Type) {
	case "http":
		return httpConnectTunnel(conn, target, hop)
	case "socks5":
		return socks5Tunnel(conn, target, hop)
	default:
		return conn, fmt.Errorf("不支持的代理类型 %s", hop.Type)
	}
}

func httpConnectTunnel(conn net.Conn, target string, hop ProxyHop) (net.Conn, error) {
	auth := ""
	if hop.Username != "" {
		token := base64.StdEncoding.EncodeToString([]byte(hop.Username + ":" + hop.Password))
		auth = "Proxy-Authorization: Basic " + token + "\r\n"
	}
	req := "CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n" + auth + "Proxy-Connection: keep-alive\r\n\r\n"
	if _, err := io.WriteString(conn, req); err != nil {
		return conn, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return conn, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return conn, fmt.Errorf("代理返回 %d", resp.StatusCode)
	}
	if br.Buffered() > 0 {
		return &chainBufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

func socks5Tunnel(conn net.Conn, target string, hop ProxyHop) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		return conn, fmt.Errorf("目标地址非法: %w", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return conn, fmt.Errorf("目标端口非法")
	}
	useAuth := hop.Username != ""
	methods := []byte{0x00}
	if useAuth {
		methods = append(methods, 0x02)
	}
	if _, err := conn.Write([]byte{0x05, byte(len(methods))}); err != nil {
		return conn, err
	}
	if _, err := conn.Write(methods); err != nil {
		return conn, err
	}
	methodResp := make([]byte, 2)
	if _, err := io.ReadFull(conn, methodResp); err != nil {
		return conn, err
	}
	if methodResp[0] != 0x05 {
		return conn, fmt.Errorf("SOCKS5 版本错误")
	}
	switch methodResp[1] {
	case 0x00:
	case 0x02:
		if !useAuth {
			return conn, fmt.Errorf("SOCKS5 要求认证但未提供凭据")
		}
		if err := socks5Auth(conn, hop.Username, hop.Password); err != nil {
			return conn, err
		}
	default:
		return conn, fmt.Errorf("SOCKS5 不支持认证方式 %d", methodResp[1])
	}
	req := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			req = append(req, 0x01)
			req = append(req, v4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return conn, fmt.Errorf("目标域名过长")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, []byte(host)...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := conn.Write(req); err != nil {
		return conn, err
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return conn, err
	}
	if head[0] != 0x05 || head[1] != 0x00 {
		return conn, fmt.Errorf("SOCKS5 CONNECT 失败，code=%d", head[1])
	}
	var skip int
	switch head[3] {
	case 0x01:
		skip = 4
	case 0x03:
		length := make([]byte, 1)
		if _, err := io.ReadFull(conn, length); err != nil {
			return conn, err
		}
		skip = int(length[0])
	case 0x04:
		skip = 16
	default:
		return conn, fmt.Errorf("SOCKS5 未知地址类型 %d", head[3])
	}
	skip += 2
	if skip > 0 {
		if _, err := io.ReadFull(conn, make([]byte, skip)); err != nil {
			return conn, err
		}
	}
	return conn, nil
}

func socks5Auth(conn net.Conn, user, pass string) error {
	if len(user) > 255 || len(pass) > 255 {
		return fmt.Errorf("SOCKS5 用户名或密码过长")
	}
	buf := []byte{0x01, byte(len(user))}
	buf = append(buf, []byte(user)...)
	buf = append(buf, byte(len(pass)))
	buf = append(buf, []byte(pass)...)
	if _, err := conn.Write(buf); err != nil {
		return err
	}
	resp := make([]byte, 2)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return err
	}
	if resp[1] != 0x00 {
		return fmt.Errorf("SOCKS5 认证失败")
	}
	return nil
}

type chainBufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *chainBufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

package relaytunnel

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func startEchoServer(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen echo: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()
	return ln
}

func startConnectProxy(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen proxy: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				up, err := net.Dial("tcp", req.Host)
				if err != nil {
					_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				defer up.Close()
				_, _ = io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(up, c); done <- struct{}{} }()
				go func() { _, _ = io.Copy(c, up); done <- struct{}{} }()
				<-done
			}(c)
		}
	}()
	return ln
}

func TestDialViaChainHTTPConnect(t *testing.T) {
	echo := startEchoServer(t)
	proxy := startConnectProxy(t)
	proxyHost, proxyPort, _ := net.SplitHostPort(proxy.Addr().String())
	port, err := strconv.Atoi(proxyPort)
	if err != nil {
		t.Fatalf("proxy port: %v", err)
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialViaChain(ctx, dialer.DialContext, []ProxyHop{{
		Type: "http", Host: proxyHost, Port: port,
	}}, echo.Addr().String())
	if err != nil {
		t.Fatalf("dial via chain: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte("chain-ok")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, len("chain-ok"))
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(buf) != "chain-ok" {
		t.Fatalf("unexpected echo: %q", buf)
	}
	if _, err := DialViaChain(ctx, dialer.DialContext, []ProxyHop{{Type: "unknown", Host: "127.0.0.1", Port: 1}}, "x:1"); err == nil {
		t.Fatal("unsupported hop type must fail")
	}
}

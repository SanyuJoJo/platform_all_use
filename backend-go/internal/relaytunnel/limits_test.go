package relaytunnel

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSessionStreamAndRateLimits(t *testing.T) {
	echo := startEchoServer(t)
	serverConn, clientConn := net.Pipe()
	server := NewServerSessionWithLimits(serverConn, Limits{MaxStreams: 1, OpensPerSecond: 2})
	client := NewClientSession(clientConn, func(ctx context.Context, network, addr string) (net.Conn, error) {
		return net.Dial("tcp", echo.Addr().String())
	})
	defer server.Close()
	defer client.Close()
	ctx := context.Background()

	first, err := server.Open(ctx, "10.0.0.1", 9000)
	if err != nil {
		t.Fatalf("open first: %v", err)
	}
	if _, err := server.Open(ctx, "10.0.0.1", 9000); err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatalf("expected stream limit error, got %v", err)
	}
	_ = first.Close()
	if _, err := server.Open(ctx, "10.0.0.1", 9000); err == nil || !strings.Contains(err.Error(), "速率超限") {
		t.Fatalf("expected rate limit error, got %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	second, err := server.Open(ctx, "10.0.0.1", 9000)
	if err != nil {
		t.Fatalf("open after window: %v", err)
	}
	_ = second.Close()
	stats := server.Stats()
	if stats.MaxStreams != 1 || stats.OpensPerSecond != 2 || stats.RateLimited == 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

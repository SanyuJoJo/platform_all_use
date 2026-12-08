package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	"backend-go/internal/relaytunnel"
)

// tunnelLoop 维护到平台的隧道长连接，断线后按指数退避重连。
func tunnelLoop(base, token, agentID string, insecure bool, maxStreams int) {
	backoff := 2 * time.Second
	for {
		conn, err := relaytunnel.ClientConnect(context.Background(), base, token, agentID, insecure)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tunnel: %v\n", err)
			time.Sleep(backoff)
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = 2 * time.Second
		fmt.Printf("tunnel connected: %s\n", base)
		sess := relaytunnel.NewClientSessionWithLimits(conn, func(ctx context.Context, network, addr string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
			return d.DialContext(ctx, network, addr)
		}, relaytunnel.Limits{MaxStreams: maxStreams})
		<-sess.Done()
		_ = sess.Close()
		fmt.Fprintln(os.Stderr, "tunnel disconnected, reconnecting...")
		time.Sleep(time.Second)
	}
}

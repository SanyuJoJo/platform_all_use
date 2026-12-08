// Package relaytunnel 实现平台与 Relay Agent 之间的多路复用 TCP 隧道协议。
//
// 设计要点：
//   - 基于一次 HTTP Upgrade 建立长连接，不依赖 WebSocket 库；
//   - 二进制帧：[type 1B][stream 4B BE][length 4B BE][payload]；
//   - 平台侧发起 OPEN，Agent 侧对目标建立 TCP 连接；
//   - 流级半关闭 / 重置 / 并发上限 / 空闲回收由本包负责；
//   - 不做任意转发：目标由平台先做范围校验，Agent 只接受平台下发的目标。
package relaytunnel

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
)

// 帧类型。
const (
	FrameOpen       byte = 1 // 平台 -> Agent：打开流，payload 为 OpenRequest JSON
	FrameOpenOK     byte = 2 // Agent -> 平台：流已建立
	FrameOpenErr    byte = 3 // Agent -> 平台：建立失败，payload 为错误文本
	FrameData       byte = 4 // 双向数据
	FrameCloseWrite byte = 5 // 半关闭写方向
	FrameReset      byte = 6 // 立即关闭整个流
	FramePing       byte = 7
	FramePong       byte = 8
	FrameResolve    byte = 9  // 平台 -> Agent：DNS 解析请求
	FrameResolveOK  byte = 10 // Agent -> 平台：DNS 解析结果
	FrameResolveErr byte = 11 // Agent -> 平台：DNS 解析失败
)

const (
	// HeaderSize 帧头长度。
	HeaderSize = 9
	// MaxPayload 单帧最大数据量。
	MaxPayload = 32 * 1024
	// MaxFramePayload 解析时允许的最大 payload（防止恶意长度）。
	MaxFramePayload = 4 * 1024 * 1024
	// MaxStreams 单隧道并发流上限。
	MaxStreams = 64
	// UpgradeProtocol HTTP Upgrade 协议名。
	UpgradeProtocol = "pentest-relay-tunnel"
)

// Frame 隧道帧。
type Frame struct {
	Type    byte
	Stream  uint32
	Payload []byte
}

// OpenRequest 打开一条到目标的 TCP 流。
type OpenRequest struct {
	Host  string     `json:"host"`
	Port  int        `json:"port"`
	Chain []ProxyHop `json:"chain,omitempty"`
}

// ProxyHop 隧道内目标连接需要经过的代理跳（凭据只在隧道内传输，不落库）。
type ProxyHop struct {
	Type          string `json:"type"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	TLS           bool   `json:"tls,omitempty"`
	TLSVerify     bool   `json:"tls_verify,omitempty"`
	TLSServerName string `json:"tls_server_name,omitempty"`
}

// Addr 返回 host:port。
func (r OpenRequest) Addr() string {
	return net.JoinHostPort(r.Host, strconv.Itoa(r.Port))
}

// ResolveRequest 隧道内 DNS 解析请求。
type ResolveRequest struct {
	Host  string `json:"host"`
	CNAME bool   `json:"cname,omitempty"`
}

// ResolveResponse 隧道内 DNS 解析结果。
type ResolveResponse struct {
	IPs   []string `json:"ips,omitempty"`
	CNAME string   `json:"cname,omitempty"`
}

// ReadFrame 读取一个完整帧。
func ReadFrame(r io.Reader) (Frame, error) {
	var head [HeaderSize]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return Frame{}, err
	}
	length := binary.BigEndian.Uint32(head[5:9])
	if length > MaxFramePayload {
		return Frame{}, fmt.Errorf("隧道帧过大: %d", length)
	}
	f := Frame{Type: head[0], Stream: binary.BigEndian.Uint32(head[1:5])}
	if length > 0 {
		f.Payload = make([]byte, length)
		if _, err := io.ReadFull(r, f.Payload); err != nil {
			return Frame{}, err
		}
	}
	return f, nil
}

// WriteFrame 写入一个完整帧。调用方需保证同一连接上的并发写被串行化。
func WriteFrame(w io.Writer, f Frame) error {
	if len(f.Payload) > MaxFramePayload {
		return fmt.Errorf("隧道帧过大: %d", len(f.Payload))
	}
	var head [HeaderSize]byte
	head[0] = f.Type
	binary.BigEndian.PutUint32(head[1:5], f.Stream)
	binary.BigEndian.PutUint32(head[5:9], uint32(len(f.Payload)))
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	if len(f.Payload) == 0 {
		return nil
	}
	_, err := w.Write(f.Payload)
	return err
}

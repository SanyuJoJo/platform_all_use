package protoauth

import (
	"context"
	"crypto/tls"
	"encoding/asn1"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const (
	rdpProtocolRDP      = 0x00000000
	rdpProtocolSSL      = 0x00000001
	rdpProtocolHYBRID   = 0x00000002
	rdpProtocolHYBRIDEX = 0x00000008
)

type rdpNegoToken struct {
	Data []byte `asn1:"explicit,tag:0"`
}

type rdpTSRequest struct {
	Version    int            `asn1:"explicit,tag:0"`
	NegoTokens []rdpNegoToken `asn1:"optional,explicit,tag:1"`
	AuthInfo   []byte         `asn1:"optional,explicit,tag:2"`
	PubKeyAuth []byte         `asn1:"optional,explicit,tag:3"`
	ErrorCode  int            `asn1:"optional,explicit,tag:4"`
}

// RDP 通过 CredSSP/NLA 完成一次登录尝试。
//
// 仅支持服务端选择 HYBRID（NLA）的场景；若服务端只提供标准 RDP/TLS
// 安全层，返回明确错误，由调用方记录 skipped，而不是误判为口令错误。
func RDP(ctx context.Context, dial DialFunc, addr, user, pass, domain string) (AuthResult, error) {
	conn, err := DialWithTimeout(ctx, dial, addr, 8*time.Second, 12*time.Second)
	if err != nil {
		return AuthResult{}, err
	}
	defer conn.Close()

	selected, err := rdpNegotiate(conn)
	if err != nil {
		return AuthResult{}, err
	}
	switch selected {
	case rdpProtocolHYBRID, rdpProtocolHYBRIDEX:
		// 继续 CredSSP。
	case rdpProtocolRDP, rdpProtocolSSL:
		return AuthResult{}, fmt.Errorf("rdp server does not offer NLA (selected=0x%x)", selected)
	default:
		return AuthResult{}, fmt.Errorf("rdp server selected unsupported protocol 0x%x", selected)
	}

	host, _, _ := net.SplitHostPort(addr)
	tlsConn := tls.Client(conn, &tls.Config{
		InsecureSkipVerify: true,
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		MaxVersion:         tls.VersionTLS12,
		// 部分 Windows RDP 只启用 RSA 密钥交换套件；Go 1.22 默认关闭，
		// 这里显式放回，避免被服务端以 access_denied 拒绝。
		CipherSuites: []uint16{
			tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_RSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_RSA_WITH_AES_256_CBC_SHA,
			tls.TLS_RSA_WITH_AES_128_CBC_SHA,
		},
	})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return AuthResult{}, fmt.Errorf("rdp tls handshake: %w", err)
	}
	defer tlsConn.Close()
	_ = tlsConn.SetDeadline(time.Now().Add(15 * time.Second))

	// 1. NTLM NEGOTIATE
	type1 := ntlmType1(domain, "PENTEST")
	if err := writeRDPTSRequest(tlsConn, rdpTSRequest{
		Version:    2,
		NegoTokens: []rdpNegoToken{{Data: type1}},
	}); err != nil {
		return AuthResult{}, err
	}
	challengeReq, err := readRDPTSRequest(tlsConn)
	if err != nil {
		return AuthResult{}, err
	}
	if challengeReq.ErrorCode != 0 {
		return AuthResult{OK: false, Lock: IsLockSignal(fmt.Sprintf("0x%x", challengeReq.ErrorCode))}, nil
	}
	if len(challengeReq.NegoTokens) == 0 {
		return AuthResult{}, fmt.Errorf("rdp credssp challenge missing")
	}
	challengeData := challengeReq.NegoTokens[0].Data
	if token := extractNTLMToken(challengeData); token != nil {
		challengeData = token
	}
	challenge, err := parseNTLMType2(challengeData)
	if err != nil {
		return AuthResult{}, err
	}

	// 2. NTLM AUTHENTICATE
	type3, _, err := ntlmType3(challenge, user, domain, pass, "PENTEST")
	if err != nil {
		return AuthResult{}, err
	}
	if err := writeRDPTSRequest(tlsConn, rdpTSRequest{
		Version:    2,
		NegoTokens: []rdpNegoToken{{Data: type3}},
	}); err != nil {
		return AuthResult{}, err
	}
	final, err := readRDPTSRequest(tlsConn)
	if err != nil {
		// 凭据错误时部分服务端直接断开 TLS 或返回 TLS alert；
		// 这属于认证失败而非网络/协议错误。
		if isRDPAuthRejection(err) {
			return AuthResult{OK: false}, nil
		}
		return AuthResult{}, err
	}
	if final.ErrorCode != 0 {
		return AuthResult{OK: false, Lock: final.ErrorCode == 0xc0000234}, nil
	}
	if len(final.PubKeyAuth) > 0 || len(final.NegoTokens) > 0 || final.Version > 0 {
		return AuthResult{OK: true}, nil
	}
	return AuthResult{OK: false}, nil
}

func rdpNegotiate(conn net.Conn) (uint32, error) {
	// X.224 Connection Request + RDP Negotiation Request (TLS | CredSSP).
	req := []byte{
		0x03, 0x00, 0x00, 0x13,
		0x0e, 0xe0, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x01, 0x00, 0x08, 0x00, 0x03, 0x00, 0x00, 0x00,
	}
	if _, err := conn.Write(req); err != nil {
		return 0, err
	}
	resp, err := readTPKTPacket(conn)
	if err != nil {
		return 0, err
	}
	if len(resp) >= 19 && resp[5] == 0xd0 && resp[11] == 0x02 {
		return binary.LittleEndian.Uint32(resp[15:19]), nil
	}
	if len(resp) >= 12 && resp[5] == 0xd0 && resp[11] == 0x03 {
		return 0, fmt.Errorf("rdp negotiation failure")
	}
	return 0, fmt.Errorf("invalid rdp negotiation response")
}

func readTPKTPacket(conn net.Conn) ([]byte, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return nil, err
	}
	if head[0] != 0x03 {
		return nil, fmt.Errorf("invalid tpkt header")
	}
	length := int(binary.BigEndian.Uint16(head[2:4]))
	if length < 4 || length > 1<<20 {
		return nil, fmt.Errorf("invalid tpkt length %d", length)
	}
	buf := make([]byte, length)
	copy(buf, head)
	if _, err := io.ReadFull(conn, buf[4:]); err != nil {
		return nil, err
	}
	return buf, nil
}

func writeRDPTSRequest(conn net.Conn, req rdpTSRequest) error {
	data, err := asn1.Marshal(req)
	if err != nil {
		return err
	}
	_, err = conn.Write(data)
	return err
}

func readRDPTSRequest(conn net.Conn) (*rdpTSRequest, error) {
	data, err := readDERMessage(conn)
	if err != nil {
		return nil, err
	}
	var req rdpTSRequest
	if _, err := asn1.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	return &req, nil
}

// readDERMessage 读取一个 DER SEQUENCE；兼容 TPKT 封装。
func readDERMessage(conn net.Conn) ([]byte, error) {
	first := make([]byte, 1)
	if _, err := io.ReadFull(conn, first); err != nil {
		return nil, err
	}
	if first[0] == 0x03 {
		// TPKT：0x03 0x00 len_hi len_lo
		rest := make([]byte, 3)
		if _, err := io.ReadFull(conn, rest); err != nil {
			return nil, err
		}
		length := int(binary.BigEndian.Uint16(rest[1:3]))
		if length < 4 || length > 1<<20 {
			return nil, fmt.Errorf("invalid tpkt length %d", length)
		}
		body := make([]byte, length-4)
		if _, err := io.ReadFull(conn, body); err != nil {
			return nil, err
		}
		return body, nil
	}
	if first[0] != 0x30 {
		return nil, fmt.Errorf("invalid der tag 0x%02x", first[0])
	}
	lenByte := make([]byte, 1)
	if _, err := io.ReadFull(conn, lenByte); err != nil {
		return nil, err
	}
	length := int(lenByte[0])
	if length&0x80 != 0 {
		n := length & 0x7f
		if n == 0 || n > 4 {
			return nil, fmt.Errorf("invalid der length")
		}
		lengthBytes := make([]byte, n)
		if _, err := io.ReadFull(conn, lengthBytes); err != nil {
			return nil, err
		}
		length = 0
		for _, b := range lengthBytes {
			length = length<<8 | int(b)
		}
	}
	if length < 0 || length > 1<<20 {
		return nil, fmt.Errorf("invalid der length %d", length)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(conn, body); err != nil {
		return nil, err
	}
	return append([]byte{0x30}, append(derLength(length), body...)...), nil
}

func isRDPAuthRejection(err error) bool {
	if err == nil {
		return false
	}
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, k := range []string{
		"access denied", "handshake failure", "bad certificate",
		"certificate unknown", "decrypt error", "connection reset",
		"forcibly closed", "use of closed network connection",
	} {
		if strings.Contains(msg, k) {
			return true
		}
	}
	return false
}

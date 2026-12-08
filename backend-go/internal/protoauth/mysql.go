package protoauth

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const (
	mysqlClientLongPassword     = 0x00000001
	mysqlClientLongFlag         = 0x00000004
	mysqlClientProtocol41       = 0x00000200
	mysqlClientTransactions     = 0x00002000
	mysqlClientSecureConnection = 0x00008000
	mysqlClientPluginAuth       = 0x00080000
	mysqlClientSSL              = 0x00000800
)

type mysqlHandshake struct {
	Version  string
	Plugin   string
	Scramble []byte
	Caps     uint32
}

// MySQL 完成一次协议级登录尝试。
//
// 支持：
//   - mysql_native_password
//   - caching_sha2_password（快速认证 + 无 TLS 时的 RSA 全量认证）
//   - sha256_password（RSA 全量认证）
//   - 服务端支持 SSL 时自动升级 TLS
func MySQL(ctx context.Context, dial DialFunc, addr, user, pass string) (AuthResult, error) {
	conn, err := DialWithTimeout(ctx, dial, addr, 8*time.Second, 10*time.Second)
	if err != nil {
		return AuthResult{}, err
	}
	defer conn.Close()

	reader := bufio.NewReader(conn)
	seq, payload, err := readMySQLPacket(reader)
	if err != nil {
		return AuthResult{}, err
	}
	if len(payload) == 0 {
		return AuthResult{}, fmt.Errorf("empty mysql handshake")
	}
	if payload[0] == 0xff {
		return AuthResult{}, fmt.Errorf("mysql error: %s", mysqlErrorMessage(payload))
	}
	hs, err := parseMySQLHandshake(payload)
	if err != nil {
		return AuthResult{}, err
	}
	plugin := hs.Plugin
	if plugin == "" {
		plugin = "mysql_native_password"
	}
	token, err := mysqlAuthToken(plugin, pass, hs.Scramble)
	if err != nil {
		return AuthResult{}, err
	}

	caps := uint32(mysqlClientLongPassword | mysqlClientLongFlag | mysqlClientProtocol41 |
		mysqlClientTransactions | mysqlClientSecureConnection | mysqlClientPluginAuth)
	var writer io.Writer = conn
	useTLS := hs.Caps&mysqlClientSSL != 0
	if useTLS {
		sslCaps := caps | mysqlClientSSL
		if err := writeMySQLPacket(conn, seq+1, makeMySQLSSLRequest(sslCaps)); err != nil {
			return AuthResult{}, err
		}
		host, _, _ := net.SplitHostPort(addr)
		tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true, ServerName: host, MinVersion: tls.VersionTLS10})
		hctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := tlsConn.HandshakeContext(hctx)
		cancel()
		if err != nil {
			return AuthResult{}, err
		}
		writer = tlsConn
		reader = bufio.NewReader(tlsConn)
		seq++
		caps |= mysqlClientSSL
	}

	if plugin == "sha256_password" && !useTLS {
		// 非 TLS 时需要先向服务端索取 RSA 公钥。
		token = []byte{0x01}
	}
	resp := makeMySQLHandshakeResponse(caps, user, token, plugin)
	if err := writeMySQLPacket(writer, seq+1, resp); err != nil {
		return AuthResult{}, err
	}

	for i := 0; i < 8; i++ {
		nextSeq, packet, err := readMySQLPacket(reader)
		if err != nil {
			return AuthResult{}, err
		}
		if len(packet) == 0 {
			return AuthResult{}, fmt.Errorf("empty mysql auth response")
		}
		switch packet[0] {
		case 0x00:
			return AuthResult{OK: true}, nil
		case 0xff:
			msg := mysqlErrorMessage(packet)
			lower := strings.ToLower(msg)
			// access denied 是普通失败；锁定/封禁才是中止信号。
			lock := IsLockSignal(lower) &&
				!strings.Contains(lower, "access denied") &&
				!strings.Contains(lower, "authentication")
			return AuthResult{OK: false, Lock: lock}, nil
		case 0xfe:
			// AuthSwitchRequest：服务端要求切换认证插件。
			if len(packet) < 2 {
				return AuthResult{}, nil
			}
			pos := 1
			newPlugin, pos, _ := readNullString(packet, pos)
			scramble := trimNulBytes(packet[pos:])
			token, err = mysqlAuthToken(newPlugin, pass, scramble)
			if err != nil {
				return AuthResult{}, err
			}
			plugin = newPlugin
			hs.Scramble = scramble
			if err := writeMySQLPacket(writer, nextSeq+1, token); err != nil {
				return AuthResult{}, err
			}
		case 0x01:
			// AuthMoreData
			if len(packet) < 2 {
				return AuthResult{}, nil
			}
			switch packet[1] {
			case 0x03:
				// caching_sha2 快速认证成功，继续等待 OK。
				continue
			case 0x04:
				// 需要全量认证：TLS 内直接发明文口令；否则用服务端 RSA 公钥加密。
				if ok, err := mysqlFullAuth(writer, reader, pass, hs.Scramble, useTLS, nextSeq); err != nil {
					return AuthResult{}, err
				} else if ok {
					return AuthResult{OK: true}, nil
				}
				return AuthResult{}, nil
			default:
				// sha256_password 的公钥响应。
				if pub, ok := parseMySQLPublicKey(packet[1:]); ok {
					if err := sendMySQLRSAEncrypted(writer, nextSeq+1, pub, pass, hs.Scramble); err != nil {
						return AuthResult{}, err
					}
					continue
				}
				return AuthResult{}, nil
			}
		default:
			return AuthResult{}, nil
		}
	}
	return AuthResult{}, nil
}

// mysqlFullAuth 处理 caching_sha2/sha256_password 的全量认证。
func mysqlFullAuth(writer io.Writer, reader *bufio.Reader, pass string, scramble []byte, useTLS bool, seq byte) (bool, error) {
	if useTLS {
		// TLS 内允许发送明文口令完成全量认证。
		if err := writeMySQLPacket(writer, seq+1, append([]byte(pass), 0)); err != nil {
			return false, err
		}
		_, packet, err := readMySQLPacket(reader)
		if err != nil {
			return false, err
		}
		if len(packet) > 0 && packet[0] == 0x00 {
			return true, nil
		}
		return false, nil
	}

	// 请求服务端公钥：payload = 0x02。
	if err := writeMySQLPacket(writer, seq+1, []byte{0x02}); err != nil {
		return false, err
	}
	nextSeq, packet, err := readMySQLPacket(reader)
	if err != nil {
		return false, err
	}
	if len(packet) == 0 || packet[0] == 0xff {
		return false, nil
	}
	pubData := packet
	if packet[0] == 0x01 {
		pubData = packet[1:]
	}
	pub, ok := parseMySQLPublicKey(pubData)
	if !ok {
		return false, nil
	}
	if err := sendMySQLRSAEncrypted(writer, nextSeq+1, pub, pass, scramble); err != nil {
		return false, err
	}
	_, final, err := readMySQLPacket(reader)
	if err != nil {
		return false, err
	}
	if len(final) > 0 && final[0] == 0x00 {
		return true, nil
	}
	return false, nil
}

func sendMySQLRSAEncrypted(w io.Writer, seq byte, pub *rsa.PublicKey, password string, scramble []byte) error {
	plain := append([]byte(password), 0)
	if len(scramble) > 0 {
		for i := range plain[:len(password)] {
			plain[i] ^= scramble[i%len(scramble)]
		}
	}
	enc, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, pub, plain, nil)
	if err != nil {
		return err
	}
	return writeMySQLPacket(w, seq, enc)
}

func parseMySQLPublicKey(data []byte) (*rsa.PublicKey, bool) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, false
	}
	if key, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		if rsaKey, ok := key.(*rsa.PublicKey); ok {
			return rsaKey, true
		}
	}
	if rsaKey, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return rsaKey, true
	}
	return nil, false
}

func readMySQLPacket(reader *bufio.Reader) (byte, []byte, error) {
	header := make([]byte, 4)
	if _, err := io.ReadFull(reader, header); err != nil {
		return 0, nil, err
	}
	length := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
	seq := header[3]
	if length < 0 || length > 1<<24 {
		return 0, nil, fmt.Errorf("invalid mysql packet length %d", length)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return 0, nil, err
	}
	return seq, payload, nil
}

func writeMySQLPacket(w io.Writer, seq byte, payload []byte) error {
	header := []byte{byte(len(payload)), byte(len(payload) >> 8), byte(len(payload) >> 16), seq}
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func parseMySQLHandshake(p []byte) (*mysqlHandshake, error) {
	pos := 0
	if len(p) < 1 || p[0] == 0xff {
		return nil, fmt.Errorf("invalid mysql handshake")
	}
	pos++ // protocol version
	version, pos, err := readNullString(p, pos)
	if err != nil {
		return nil, err
	}
	if pos+4 > len(p) {
		return nil, fmt.Errorf("truncated mysql handshake")
	}
	pos += 4 // connection id
	if pos+8 > len(p) {
		return nil, fmt.Errorf("truncated mysql scramble")
	}
	scramble := append([]byte{}, p[pos:pos+8]...)
	pos += 8
	pos++ // filler
	if pos+2 > len(p) {
		return nil, fmt.Errorf("truncated mysql capabilities")
	}
	capsLower := binary.LittleEndian.Uint16(p[pos:])
	pos += 2
	caps := uint32(capsLower)
	var plugin string
	if pos < len(p) {
		pos++ // charset
		if pos+2 <= len(p) {
			pos += 2 // status
		}
		if pos+2 <= len(p) {
			caps |= uint32(binary.LittleEndian.Uint16(p[pos:])) << 16
			pos += 2
		}
		authLen := 0
		if pos < len(p) {
			authLen = int(p[pos])
			pos++
		}
		if pos+10 <= len(p) {
			pos += 10 // reserved
		}
		part2Len := 13
		if authLen-8 > part2Len {
			part2Len = authLen - 8
		}
		if pos+part2Len <= len(p) {
			scramble = append(scramble, p[pos:pos+part2Len]...)
			pos += part2Len
		} else if pos < len(p) {
			scramble = append(scramble, p[pos:]...)
			pos = len(p)
		}
		plugin, _, _ = readNullString(p, pos)
	}
	return &mysqlHandshake{Version: version, Plugin: plugin, Scramble: trimNulBytes(scramble), Caps: caps}, nil
}

func makeMySQLSSLRequest(caps uint32) []byte {
	out := make([]byte, 0, 32)
	tmp := make([]byte, 4)
	binary.LittleEndian.PutUint32(tmp, caps)
	out = append(out, tmp...)
	out = append(out, 0, 0, 0, 1) // max packet size 16MB
	out = append(out, 33)         // utf8_general_ci
	out = append(out, make([]byte, 23)...)
	return out
}

func makeMySQLHandshakeResponse(caps uint32, user string, token []byte, plugin string) []byte {
	out := make([]byte, 0, 64+len(user)+len(token)+len(plugin))
	tmp := make([]byte, 4)
	binary.LittleEndian.PutUint32(tmp, caps)
	out = append(out, tmp...)
	out = append(out, 0, 0, 0, 1) // max packet size 16MB
	out = append(out, 33)         // utf8_general_ci
	out = append(out, make([]byte, 23)...)
	out = append(out, []byte(user)...)
	out = append(out, 0)
	out = append(out, byte(len(token)))
	out = append(out, token...)
	out = append(out, []byte(plugin)...)
	out = append(out, 0)
	return out
}

func mysqlAuthToken(plugin, password string, scramble []byte) ([]byte, error) {
	if password == "" {
		return []byte{}, nil
	}
	switch plugin {
	case "mysql_native_password":
		stage1 := sha1.Sum([]byte(password))
		stage2 := sha1.Sum(stage1[:])
		stage3 := sha1.Sum(append(append([]byte{}, scramble...), stage2[:]...))
		out := make([]byte, len(stage1))
		for i := range out {
			out[i] = stage1[i] ^ stage3[i]
		}
		return out, nil
	case "caching_sha2_password":
		stage1 := sha256.Sum256([]byte(password))
		stage2 := sha256.Sum256(stage1[:])
		stage3 := sha256.Sum256(append(stage2[:], scramble...))
		out := make([]byte, len(stage1))
		for i := range out {
			out[i] = stage1[i] ^ stage3[i]
		}
		return out, nil
	case "sha256_password":
		// sha256_password 首包可为空，由服务端要求公钥全量认证。
		return []byte{}, nil
	default:
		return nil, fmt.Errorf("unsupported mysql auth plugin %s", plugin)
	}
}

func mysqlErrorMessage(packet []byte) string {
	if len(packet) < 3 {
		return ""
	}
	pos := 3
	if msg, _, err := readNullString(packet, pos); err == nil {
		return msg
	}
	return string(packet[3:])
}

func readNullString(p []byte, pos int) (string, int, error) {
	if pos < 0 || pos >= len(p) {
		return "", pos, io.EOF
	}
	idx := pos
	for idx < len(p) && p[idx] != 0 {
		idx++
	}
	return string(p[pos:idx]), idx + 1, nil
}

func trimNulBytes(b []byte) []byte {
	for len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	return b
}

package protoauth

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/md4"
)

// ---------------------------------------------------------------------------
// 基础算法
// ---------------------------------------------------------------------------

func TestNTOWFv2AndMD4(t *testing.T) {
	h := md4.New()
	h.Write(encodeUTF16("Password"))
	if got := fmt.Sprintf("%x", h.Sum(nil)); got != "a4f49c406510bdcab6824ee7c30fd852" {
		t.Fatalf("md4(password)=%s", got)
	}
	key := ntowfV2("Password", "User", "Domain")
	if len(key) != 16 {
		t.Fatalf("unexpected ntowf len %d", len(key))
	}
}

func TestSplitDomainUser(t *testing.T) {
	cases := map[string][2]string{
		`CORP\alice`:       {"alice", "CORP"},
		"alice@corp.local": {"alice", "corp.local"},
		"alice":            {"alice", ""},
	}
	for in, want := range cases {
		u, d := SplitDomainUser(in)
		if u != want[0] || d != want[1] {
			t.Fatalf("%q -> %q/%q", in, u, d)
		}
	}
}

// ---------------------------------------------------------------------------
// MySQL
// ---------------------------------------------------------------------------

func startTCPServer(t *testing.T, handler func(net.Conn)) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		handler(conn)
	}()
	return ln.Addr().String(), func() { _ = ln.Close(); <-done }
}

func directDial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := net.Dialer{}
	return d.DialContext(ctx, network, addr)
}

func writeMySQLTestPacket(w io.Writer, seq byte, payload []byte) error {
	return writeMySQLPacket(w, seq, payload)
}

func mysqlTestHandshake(plugin string, scramble []byte) []byte {
	caps := uint32(mysqlClientLongPassword | mysqlClientLongFlag | mysqlClientProtocol41 |
		mysqlClientTransactions | mysqlClientSecureConnection | mysqlClientPluginAuth)
	p := []byte{10}
	p = append(p, []byte("8.0.36-test\x00")...)
	p = append(p, 1, 2, 3, 4)
	p = append(p, scramble[:8]...)
	p = append(p, 0)
	p = append(p, byte(caps), byte(caps>>8))
	p = append(p, 33)
	p = append(p, 2, 0)
	p = append(p, byte(caps>>16), byte(caps>>24))
	p = append(p, byte(len(scramble)+1))
	p = append(p, make([]byte, 10)...)
	p = append(p, scramble[8:]...)
	p = append(p, 0)
	p = append(p, []byte(plugin)...)
	p = append(p, 0)
	return p
}

func readMySQLTestHandshakeResponse(r *bufio.Reader) (user string, token []byte, plugin string, err error) {
	_, p, err := readMySQLPacket(r)
	if err != nil {
		return "", nil, "", err
	}
	if len(p) < 32 {
		return "", nil, "", fmt.Errorf("short response")
	}
	pos := 32
	user, pos, err = readNullString(p, pos)
	if err != nil {
		return "", nil, "", err
	}
	if pos >= len(p) {
		return "", nil, "", fmt.Errorf("missing auth token")
	}
	n := int(p[pos])
	pos++
	token = append([]byte{}, p[pos:pos+n]...)
	pos += n
	plugin, _, _ = readNullString(p, pos)
	return user, token, plugin, nil
}

func TestMySQLNativePassword(t *testing.T) {
	scramble := []byte("12345678901234567890")
	addr, stop := startTCPServer(t, func(conn net.Conn) {
		w := bufio.NewWriter(conn)
		_ = writeMySQLTestPacket(w, 0, mysqlTestHandshake("mysql_native_password", scramble))
		_ = w.Flush()
		r := bufio.NewReader(conn)
		user, token, _, err := readMySQLTestHandshakeResponse(r)
		if err != nil {
			return
		}
		want, _ := mysqlAuthToken("mysql_native_password", "s3cret", scramble)
		if user != "alice" || !bytes.Equal(token, want) {
			_ = writeMySQLTestPacket(w, 2, append([]byte{0xff, 0x15, 0x04}, []byte("#28000Access denied")...))
			_ = w.Flush()
			return
		}
		_ = writeMySQLTestPacket(w, 2, []byte{0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00})
		_ = w.Flush()
	})
	defer stop()

	res, err := MySQL(context.Background(), directDial, addr, "alice", "s3cret")
	if err != nil || !res.OK {
		t.Fatalf("native auth failed: %+v %v", res, err)
	}
}

func TestMySQLCachingSHA2FastAuth(t *testing.T) {
	scramble := []byte("abcdefghijklmnopqrst")
	addr, stop := startTCPServer(t, func(conn net.Conn) {
		w := bufio.NewWriter(conn)
		_ = writeMySQLTestPacket(w, 0, mysqlTestHandshake("caching_sha2_password", scramble))
		_ = w.Flush()
		r := bufio.NewReader(conn)
		user, token, _, err := readMySQLTestHandshakeResponse(r)
		if err != nil {
			return
		}
		want, _ := mysqlAuthToken("caching_sha2_password", "s3cret", scramble)
		if user != "alice" || !bytes.Equal(token, want) {
			_ = writeMySQLTestPacket(w, 2, []byte{0xff, 0x15, 0x04, '#', '2', '8', '0', '0', '0', 'd', 'e', 'n', 'i', 'e', 'd'})
			_ = w.Flush()
			return
		}
		_ = writeMySQLTestPacket(w, 2, []byte{0x01, 0x03})
		_ = writeMySQLTestPacket(w, 3, []byte{0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00})
		_ = w.Flush()
	})
	defer stop()

	res, err := MySQL(context.Background(), directDial, addr, "alice", "s3cret")
	if err != nil || !res.OK {
		t.Fatalf("caching_sha2 fast auth failed: %+v %v", res, err)
	}
}

func TestMySQLCachingSHA2FullAuthRSA(t *testing.T) {
	scramble := []byte("abcdefghijklmnopqrst")
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pubDER, _ := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})

	addr, stop := startTCPServer(t, func(conn net.Conn) {
		w := bufio.NewWriter(conn)
		_ = writeMySQLTestPacket(w, 0, mysqlTestHandshake("caching_sha2_password", scramble))
		_ = w.Flush()
		r := bufio.NewReader(conn)
		_, _, _, err := readMySQLTestHandshakeResponse(r)
		if err != nil {
			return
		}
		_ = writeMySQLTestPacket(w, 2, []byte{0x01, 0x04})
		_ = w.Flush()
		_, req, err := readMySQLPacket(r)
		if err != nil || len(req) != 1 || req[0] != 0x02 {
			return
		}
		_ = writeMySQLTestPacket(w, 4, append([]byte{0x01}, pubPEM...))
		_ = w.Flush()
		_, enc, err := readMySQLPacket(r)
		if err != nil {
			return
		}
		plain, err := rsa.DecryptOAEP(sha1.New(), rand.Reader, priv, enc, nil)
		if err != nil {
			return
		}
		pass := plain[:len(plain)-1]
		for i := range pass {
			pass[i] ^= scramble[i%len(scramble)]
		}
		if string(pass) != "s3cret" {
			_ = writeMySQLTestPacket(w, 6, []byte{0xff, 0x15, 0x04, '#', '2', '8', '0', '0', '0', 'd', 'e', 'n', 'i', 'e', 'd'})
			_ = w.Flush()
			return
		}
		_ = writeMySQLTestPacket(w, 6, []byte{0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00})
		_ = w.Flush()
	})
	defer stop()

	res, err := MySQL(context.Background(), directDial, addr, "alice", "s3cret")
	if err != nil || !res.OK {
		t.Fatalf("caching_sha2 RSA full auth failed: %+v %v", res, err)
	}
}

// ---------------------------------------------------------------------------
// SMB
// ---------------------------------------------------------------------------

func buildNTLMType2(serverChallenge [8]byte) []byte {
	targetName := encodeUTF16("FILESRV")
	av := make([]byte, 0)
	// MsvAvNbComputerName
	name := encodeUTF16("FILESRV")
	av = appendAV(av, 1, name)
	// MsvAvFlags = 0x2 (MIC required)
	flags := make([]byte, 4)
	binary.LittleEndian.PutUint32(flags, 2)
	av = appendAV(av, msvAvFlags, flags)
	av = appendAV(av, msvAvEOL, nil)

	flagsVal := uint32(ntlmNegotiateUnicode | ntlmNegotiateNTLM | ntlmNegotiateAlwaysSign |
		ntlmNegotiateExtendedSessionSec | ntlmNegotiateTargetInfo | ntlmNegotiateVersion |
		ntlmNegotiate128 | ntlmNegotiate56)
	payloadOffset := 56
	payload := append(append([]byte{}, targetName...), av...)
	out := make([]byte, payloadOffset, payloadOffset+len(payload))
	copy(out[0:8], []byte("NTLMSSP\x00"))
	binary.LittleEndian.PutUint32(out[8:12], 2)
	binary.LittleEndian.PutUint16(out[12:14], uint16(len(targetName)))
	binary.LittleEndian.PutUint16(out[14:16], uint16(len(targetName)))
	binary.LittleEndian.PutUint32(out[16:20], uint32(payloadOffset))
	binary.LittleEndian.PutUint32(out[20:24], flagsVal)
	copy(out[24:32], serverChallenge[:])
	nameOff := payloadOffset
	infoOff := payloadOffset + len(targetName)
	binary.LittleEndian.PutUint16(out[40:42], uint16(len(av)))
	binary.LittleEndian.PutUint16(out[42:44], uint16(len(av)))
	binary.LittleEndian.PutUint32(out[44:48], uint32(infoOff))
	out[48] = 10
	out[49] = 0
	binary.LittleEndian.PutUint16(out[50:52], 19045)
	out[55] = 0x0f
	out = append(out, payload...)
	_ = nameOff
	return out
}

func appendAV(dst []byte, id uint16, value []byte) []byte {
	tmp := make([]byte, 4)
	binary.LittleEndian.PutUint16(tmp[0:2], id)
	binary.LittleEndian.PutUint16(tmp[2:4], uint16(len(value)))
	dst = append(dst, tmp...)
	return append(dst, value...)
}

func TestSMBNTLMv2Auth(t *testing.T) {
	serverChallenge := [8]byte{1, 2, 3, 4, 5, 6, 7, 8}
	type2 := buildNTLMType2(serverChallenge)
	addr, stop := startTCPServer(t, func(conn net.Conn) {
		// NEGOTIATE
		msg, err := readSMB2Message(conn)
		if err != nil || len(msg) < 64 {
			return
		}
		resp := smb2Message(0, 1, 0x1122334455667788, make([]byte, 4))
		binary.LittleEndian.PutUint32(resp[8:12], 0)
		_ = writeSMB2Message(conn, resp)

		// SESSION_SETUP Type1
		msg, err = readSMB2Message(conn)
		if err != nil {
			return
		}
		type1 := extractNTLMToken(msg[64:])
		resp = smb2Message(1, 2, 0x1122334455667788, nil)
		body := make([]byte, 8)
		binary.LittleEndian.PutUint16(body[0:2], 9)
		sec := append([]byte("NTLMSSP\x00"), type2[8:]...)
		binary.LittleEndian.PutUint16(body[4:6], 64+8)
		binary.LittleEndian.PutUint16(body[6:8], uint16(len(sec)))
		resp = append(resp, body...)
		resp = append(resp, sec...)
		binary.LittleEndian.PutUint32(resp[8:12], smb2StatusMoreProcessingRequired)
		_ = writeSMB2Message(conn, resp)

		// SESSION_SETUP Type3
		msg, err = readSMB2Message(conn)
		if err != nil {
			return
		}
		type3 := extractNTLMToken(msg[64:])
		ok := verifyType3(type3, type1, type2, serverChallenge, "alice", "FILESRV", "s3cret")
		resp = smb2Message(1, 3, 0x1122334455667788, make([]byte, 4))
		if ok {
			binary.LittleEndian.PutUint32(resp[8:12], smb2StatusSuccess)
		} else {
			binary.LittleEndian.PutUint32(resp[8:12], smb2StatusLogonFailure)
		}
		_ = writeSMB2Message(conn, resp)
	})
	defer stop()

	res, err := SMB(context.Background(), directDial, addr, "alice", "s3cret", "FILESRV")
	if err != nil || !res.OK {
		t.Fatalf("smb auth failed: %+v %v", res, err)
	}

	// 错误口令
	addr2, stop2 := startTCPServer(t, func(conn net.Conn) {
		msg, _ := readSMB2Message(conn)
		_ = msg
		resp := smb2Message(0, 1, 1, make([]byte, 4))
		_ = writeSMB2Message(conn, resp)
		_, _ = readSMB2Message(conn)
		resp = append(smb2Message(1, 2, 1, nil), make([]byte, 8)...)
		binary.LittleEndian.PutUint16(resp[64:66], 9)
		sec := type2
		binary.LittleEndian.PutUint16(resp[68:70], 72)
		binary.LittleEndian.PutUint16(resp[70:72], uint16(len(sec)))
		resp = append(resp, sec...)
		binary.LittleEndian.PutUint32(resp[8:12], smb2StatusMoreProcessingRequired)
		_ = writeSMB2Message(conn, resp)
		_, _ = readSMB2Message(conn)
		resp = smb2Message(1, 3, 1, make([]byte, 4))
		binary.LittleEndian.PutUint32(resp[8:12], smb2StatusLogonFailure)
		_ = writeSMB2Message(conn, resp)
	})
	defer stop2()
	res, err = SMB(context.Background(), directDial, addr2, "alice", "wrong", "FILESRV")
	if err != nil || res.OK {
		t.Fatalf("smb wrong password should fail: %+v %v", res, err)
	}
}

func verifyType3(type3, type1, type2 []byte, serverChallenge [8]byte, user, domain, pass string) bool {
	ch, err := parseNTLMType2(type2)
	if err != nil {
		return false
	}
	ntLen := int(binary.LittleEndian.Uint16(type3[20:22]))
	ntOff := int(binary.LittleEndian.Uint32(type3[24:28]))
	if ntLen == 0 || ntOff+ntLen > len(type3) {
		return false
	}
	ntResp := type3[ntOff : ntOff+ntLen]
	if len(ntResp) < 16 {
		return false
	}
	proof := ntResp[:16]
	blob := ntResp[16:]
	key := ntowfV2(pass, user, domain)
	want := hmacMD5(key, append(append([]byte{}, serverChallenge[:]...), blob...))
	if !hmac.Equal(proof, want) {
		return false
	}
	// MIC
	micOff := 64 + 8
	if !bytes.Equal(type3[micOff:micOff+16], make([]byte, 16)) {
		sessionKey := hmacMD5(key, proof)
		tmp := append([]byte{}, type3...)
		copy(tmp[micOff:micOff+16], make([]byte, 16))
		mac := hmac.New(md5.New, sessionKey)
		mac.Write(type1)
		mac.Write(type2)
		mac.Write(tmp)
		if !hmac.Equal(mac.Sum(nil), type3[micOff:micOff+16]) {
			return false
		}
	}
	_ = ch
	return true
}

// ---------------------------------------------------------------------------
// RDP
// ---------------------------------------------------------------------------

func selfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "rdp-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
}

func TestRDPNLA(t *testing.T) {
	cert := selfSignedCert(t)
	serverChallenge := [8]byte{9, 8, 7, 6, 5, 4, 3, 2}
	type2 := buildNTLMType2(serverChallenge)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// X.224 请求
		head := make([]byte, 4)
		if _, err := io.ReadFull(conn, head); err != nil {
			return
		}
		body := make([]byte, int(binary.BigEndian.Uint16(head[2:4]))-4)
		_, _ = io.ReadFull(conn, body)
		// X.224 确认，选择 HYBRID
		resp := []byte{0x03, 0x00, 0x00, 0x13, 0x0e, 0xd0, 0x00, 0x00, 0x12, 0x34, 0x00, 0x02, 0x00, 0x08, 0x00, 0x02, 0x00, 0x00, 0x00}
		_, _ = conn.Write(resp)
		tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}})
		if err := tlsConn.Handshake(); err != nil {
			return
		}
		req, err := readRDPTSRequest(tlsConn)
		if err != nil || len(req.NegoTokens) == 0 {
			return
		}
		type1 := req.NegoTokens[0].Data
		respReq := rdpTSRequest{Version: 2, NegoTokens: []rdpNegoToken{{Data: type2}}}
		_ = writeRDPTSRequest(tlsConn, respReq)
		req, err = readRDPTSRequest(tlsConn)
		if err != nil || len(req.NegoTokens) == 0 {
			return
		}
		ok := verifyType3(req.NegoTokens[0].Data, type1, type2, serverChallenge, "alice", "FILESRV", "s3cret")
		final := rdpTSRequest{Version: 2}
		if ok {
			final.PubKeyAuth = []byte("server-pubkey")
		} else {
			final.ErrorCode = 0xc000006d
		}
		_ = writeRDPTSRequest(tlsConn, final)
		time.Sleep(50 * time.Millisecond)
	}()
	res, err := RDP(context.Background(), directDial, ln.Addr().String(), "alice", "s3cret", "FILESRV")
	if err != nil || !res.OK {
		t.Fatalf("rdp nla auth failed: %+v %v", res, err)
	}
}

func TestRDPRequiresNLA(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		head := make([]byte, 4)
		if _, err := io.ReadFull(conn, head); err != nil {
			return
		}
		body := make([]byte, int(binary.BigEndian.Uint16(head[2:4]))-4)
		_, _ = io.ReadFull(conn, body)
		resp := []byte{0x03, 0x00, 0x00, 0x13, 0x0e, 0xd0, 0x00, 0x00, 0x12, 0x34, 0x00, 0x02, 0x00, 0x08, 0x00, 0x00, 0x00, 0x00, 0x00}
		_, _ = conn.Write(resp)
	}()
	_, err = RDP(context.Background(), directDial, ln.Addr().String(), "alice", "s3cret", "")
	if err == nil || !strings.Contains(err.Error(), "does not offer NLA") {
		t.Fatalf("expected NLA-required error, got %v", err)
	}
}

// TestLocalWindowsProtocols 只在显式开启时连接本机 Windows SMB/RDP 做一次
// 错误口令探测，用于验证真实协议实现。默认跳过，避免 CI/无靶场环境失败。
func TestLocalWindowsProtocols(t *testing.T) {
	if os.Getenv("PROTOAUTH_LOCAL") == "" {
		t.Skip("set PROTOAUTH_LOCAL=1 to test local 127.0.0.1:445/3389")
	}
	const user = "protoauth_no_such_user"
	const pass = "definitely-wrong-password"

	smbRes, err := SMB(context.Background(), directDial, "127.0.0.1:445", user, pass, "")
	if err != nil {
		t.Fatalf("smb protocol error: %v", err)
	}
	if smbRes.OK || smbRes.Lock {
		t.Fatalf("unexpected smb result: %+v", smbRes)
	}

	rdpRes, err := RDP(context.Background(), directDial, "127.0.0.1:3389", user, pass, "")
	if err != nil {
		t.Fatalf("rdp protocol error: %v", err)
	}
	if rdpRes.OK || rdpRes.Lock {
		t.Fatalf("unexpected rdp result: %+v", rdpRes)
	}
}

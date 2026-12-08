package protoauth

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"time"
)

const (
	smb2StatusSuccess                = 0x00000000
	smb2StatusMoreProcessingRequired = 0xc0000016
	smb2StatusLogonFailure           = 0xc000006d
	smb2StatusAccountRestriction     = 0xc000006e
	smb2StatusAccountDisabled        = 0xc0000072
	smb2StatusAccountLockedOut       = 0xc0000234
	smb2StatusPasswordExpired        = 0xc0000071
	smb2StatusAccountExpired         = 0xc0000193
	smb2StatusInvalidLogonHours      = 0xc000006f
	smb2StatusInvalidWorkstation     = 0xc0000070
)

// SMB 完成一次 SMB2 NTLMv2 登录尝试。
//
// 仅验证账号/口令是否有效，登录成功后立即断开，不读取共享目录。
func SMB(ctx context.Context, dial DialFunc, addr, user, pass, domain string) (AuthResult, error) {
	conn, err := DialWithTimeout(ctx, dial, addr, 8*time.Second, 10*time.Second)
	if err != nil {
		return AuthResult{}, err
	}
	defer conn.Close()

	// 1. NEGOTIATE
	if err := writeSMB2Message(conn, smb2NegotiatePacket(0)); err != nil {
		return AuthResult{}, err
	}
	negResp, err := readSMB2Message(conn)
	if err != nil {
		return AuthResult{}, err
	}
	if status := smb2Status(negResp); status != smb2StatusSuccess {
		return AuthResult{}, fmt.Errorf("smb negotiate status 0x%08x", status)
	}

	// 2. SESSION_SETUP (Type1)
	type1 := ntlmType1(domain, "PENTEST")
	setup1 := smb2SessionSetupPacket(1, 0, spnegoNegTokenInit(type1))
	if err := writeSMB2Message(conn, setup1); err != nil {
		return AuthResult{}, err
	}
	resp1, err := readSMB2Message(conn)
	if err != nil {
		return AuthResult{}, err
	}
	status1 := smb2Status(resp1)
	if status1 != smb2StatusMoreProcessingRequired {
		return smbAuthResultFromStatus(status1), nil
	}
	sessionID := smb2SessionID(resp1)
	challengeData, err := smb2SessionSetupSecurityBuffer(resp1)
	if err != nil {
		return AuthResult{}, err
	}
	token := extractNTLMToken(challengeData)
	if token == nil {
		return AuthResult{}, fmt.Errorf("smb session setup missing ntlm challenge")
	}
	challenge, err := parseNTLMType2(token)
	if err != nil {
		return AuthResult{}, err
	}

	// 3. SESSION_SETUP (Type3)
	type3, _, err := ntlmType3(challenge, user, domain, pass, "PENTEST")
	if err != nil {
		return AuthResult{}, err
	}
	setup2 := smb2SessionSetupPacket(2, sessionID, spnegoNegTokenResp(type3))
	if err := writeSMB2Message(conn, setup2); err != nil {
		return AuthResult{}, err
	}
	resp2, err := readSMB2Message(conn)
	if err != nil {
		return AuthResult{}, err
	}
	res := smbAuthResultFromStatus(smb2Status(resp2))
	// Samba/Windows 在账号口令错误时可能回退为 guest/null 会话；
	// 这类 SESSION_SETUP 返回 STATUS_SUCCESS，但不是凭据命中。
	if res.OK && smb2SessionFlags(resp2)&0x0003 != 0 {
		res.OK = false
	}
	return res, nil
}

func smbAuthResultFromStatus(status uint32) AuthResult {
	switch status {
	case smb2StatusSuccess:
		return AuthResult{OK: true}
	case smb2StatusAccountLockedOut:
		return AuthResult{OK: false, Lock: true}
	case smb2StatusAccountDisabled, smb2StatusAccountExpired, smb2StatusPasswordExpired,
		smb2StatusInvalidLogonHours:
		// 账号已禁用/过期不是口令错误，继续猜会造成无意义的风控与锁定风险。
		return AuthResult{OK: false, Lock: true}
	default:
		return AuthResult{OK: false}
	}
}

func smb2Status(msg []byte) uint32 {
	if len(msg) < 12 {
		return 0xffffffff
	}
	return binary.LittleEndian.Uint32(msg[8:12])
}

// smb2SessionFlags 读取 SESSION_SETUP 响应中的 SessionFlags。
// 0x0001=IS_GUEST，0x0002=IS_NULL；两者都不代表真实凭据有效。
func smb2SessionFlags(msg []byte) uint16 {
	if len(msg) < 64+4 {
		return 0
	}
	return binary.LittleEndian.Uint16(msg[64+2 : 64+4])
}

func smb2SessionID(msg []byte) uint64 {
	if len(msg) < 48 {
		return 0
	}
	return binary.LittleEndian.Uint64(msg[40:48])
}

func smb2NegotiatePacket(messageID uint64) []byte {
	// 不提供 3.1.1，避免 session setup 需要 preauth integrity hash。
	dialects := []uint16{0x0202, 0x0210, 0x0300, 0x0302}
	body := make([]byte, 36+len(dialects)*2)
	binary.LittleEndian.PutUint16(body[0:2], 36)
	binary.LittleEndian.PutUint16(body[2:4], uint16(len(dialects)))
	binary.LittleEndian.PutUint16(body[4:6], 1) // signing enabled
	binary.LittleEndian.PutUint32(body[8:12], 0)
	// client GUID: 随机化，避免被识别为固定扫描器。
	guid := make([]byte, 16)
	_, _ = rand.Read(guid)
	copy(body[12:28], guid)
	pos := 36
	for _, d := range dialects {
		binary.LittleEndian.PutUint16(body[pos:pos+2], d)
		pos += 2
	}
	return smb2Message(0, messageID, 0, body)
}

func smb2SessionSetupPacket(messageID, sessionID uint64, securityBlob []byte) []byte {
	body := make([]byte, 24+len(securityBlob))
	binary.LittleEndian.PutUint16(body[0:2], 25) // StructureSize
	body[2] = 0                                  // Flags
	body[3] = 1                                  // SecurityMode: signing enabled
	binary.LittleEndian.PutUint32(body[4:8], 0)  // Capabilities
	binary.LittleEndian.PutUint32(body[8:12], 0) // Channel
	binary.LittleEndian.PutUint16(body[12:14], 64+24)
	binary.LittleEndian.PutUint16(body[14:16], uint16(len(securityBlob)))
	binary.LittleEndian.PutUint64(body[16:24], 0) // PreviousSessionId
	copy(body[24:], securityBlob)
	return smb2Message(1, messageID, sessionID, body)
}

func smb2Message(command uint16, messageID, sessionID uint64, body []byte) []byte {
	header := make([]byte, 64)
	copy(header[0:4], []byte{0xFE, 'S', 'M', 'B'})
	binary.LittleEndian.PutUint16(header[4:6], 64)
	binary.LittleEndian.PutUint16(header[6:8], 1) // CreditCharge
	binary.LittleEndian.PutUint16(header[12:14], command)
	binary.LittleEndian.PutUint16(header[14:16], 1) // CreditRequest
	binary.LittleEndian.PutUint64(header[24:32], messageID)
	binary.LittleEndian.PutUint64(header[40:48], sessionID)
	return append(header, body...)
}

func smb2SessionSetupSecurityBuffer(msg []byte) ([]byte, error) {
	if len(msg) < 64+8 {
		return nil, fmt.Errorf("truncated smb session setup response")
	}
	body := msg[64:]
	if binary.LittleEndian.Uint16(body[0:2]) != 9 {
		return nil, fmt.Errorf("invalid smb session setup response structure")
	}
	off := int(binary.LittleEndian.Uint16(body[4:6]))
	length := int(binary.LittleEndian.Uint16(body[6:8]))
	if off < 64 || length <= 0 || off+length > len(msg) {
		return nil, fmt.Errorf("invalid smb security buffer")
	}
	return msg[off : off+length], nil
}

func writeSMB2Message(conn net.Conn, payload []byte) error {
	head := []byte{0, byte(len(payload) >> 16), byte(len(payload) >> 8), byte(len(payload))}
	if _, err := conn.Write(head); err != nil {
		return err
	}
	_, err := conn.Write(payload)
	return err
}

func readSMB2Message(conn net.Conn) ([]byte, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return nil, err
	}
	if head[0] != 0 {
		return nil, fmt.Errorf("invalid netbios header")
	}
	length := int(head[1])<<16 | int(head[2])<<8 | int(head[3])
	if length <= 0 || length > 1<<20 {
		return nil, fmt.Errorf("invalid netbios length %d", length)
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(conn, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

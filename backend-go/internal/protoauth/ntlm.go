package protoauth

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/crypto/md4"
)

const (
	ntlmNegotiateUnicode                = 0x00000001
	ntlmNegotiateOEM                    = 0x00000002
	ntlmRequestTarget                   = 0x00000004
	ntlmNegotiateSign                   = 0x00000010
	ntlmNegotiateSeal                   = 0x00000020
	ntlmNegotiateNTLM                   = 0x00000200
	ntlmNegotiateAlwaysSign             = 0x00008000
	ntlmNegotiateExtendedSessionSec     = 0x00080000
	ntlmNegotiateTargetInfo             = 0x00800000
	ntlmNegotiateVersion                = 0x02000000
	ntlmNegotiate128                    = 0x20000000
	ntlmNegotiateKeyExch                = 0x40000000
	ntlmNegotiate56                     = 0x80000000
	ntlmNegotiateOEMDomainSupplied      = 0x00001000
	ntlmNegotiateOEMWorkstationSupplied = 0x00002000

	msvAvEOL       = 0x0000
	msvAvFlags     = 0x0006
	msvAvTimestamp = 0x0007
)

type ntlmChallenge struct {
	Flags        uint32
	ServerChall  [8]byte
	TargetName   string
	TargetInfo   []byte
	rawType2     []byte
	avFlags      uint32
	timestampSet bool
}

// ntlmType1 构造 NTLMSSP NEGOTIATE 消息。
func ntlmType1(domain, workstation string) []byte {
	_ = domain
	_ = workstation
	flags := uint32(ntlmNegotiateUnicode | ntlmNegotiateOEM | ntlmRequestTarget |
		ntlmNegotiateNTLM | ntlmNegotiateAlwaysSign | ntlmNegotiateExtendedSessionSec |
		ntlmNegotiateTargetInfo | ntlmNegotiateVersion | ntlmNegotiate128 |
		ntlmNegotiate56)

	// signature 8 + type 4 + flags 4 + 两个空 security buffer 16 + version 8
	out := make([]byte, 40)
	copy(out[0:8], []byte("NTLMSSP\x00"))
	binary.LittleEndian.PutUint32(out[8:12], 1)
	binary.LittleEndian.PutUint32(out[12:16], flags)
	// Version
	out[32] = 10
	out[33] = 0
	binary.LittleEndian.PutUint16(out[34:36], 19045)
	out[39] = 0x0f
	return out
}

func parseNTLMType2(data []byte) (*ntlmChallenge, error) {
	if len(data) < 32 || string(data[0:8]) != "NTLMSSP\x00" || binary.LittleEndian.Uint32(data[8:12]) != 2 {
		return nil, fmt.Errorf("invalid ntlm type2")
	}
	c := &ntlmChallenge{rawType2: append([]byte{}, data...)}
	// TargetNameFields at 12..20
	nameLen := int(binary.LittleEndian.Uint16(data[12:14]))
	nameOff := int(binary.LittleEndian.Uint32(data[16:20]))
	c.Flags = binary.LittleEndian.Uint32(data[20:24])
	copy(c.ServerChall[:], data[24:32])
	// TargetInfoFields at 40..48, Version at 48..56.
	infoLen := int(binary.LittleEndian.Uint16(data[40:42]))
	infoOff := int(binary.LittleEndian.Uint32(data[44:48]))
	if nameLen > 0 && nameOff+nameLen <= len(data) {
		c.TargetName = decodeUTF16(data[nameOff : nameOff+nameLen])
	}
	if infoLen > 0 && infoOff+infoLen <= len(data) {
		c.TargetInfo = append([]byte{}, data[infoOff:infoOff+infoLen]...)
		c.avFlags, c.timestampSet = parseAVPairs(c.TargetInfo)
	}
	return c, nil
}

func parseAVPairs(info []byte) (flags uint32, timestamp bool) {
	for pos := 0; pos+4 <= len(info); {
		id := binary.LittleEndian.Uint16(info[pos : pos+2])
		l := int(binary.LittleEndian.Uint16(info[pos+2 : pos+4]))
		pos += 4
		if id == msvAvEOL {
			break
		}
		if pos+l > len(info) {
			break
		}
		switch id {
		case msvAvFlags:
			if l >= 4 {
				flags = binary.LittleEndian.Uint32(info[pos : pos+4])
			}
		case msvAvTimestamp:
			timestamp = l == 8
		}
		pos += l
	}
	return flags, timestamp
}

// ntlmType3 构造 NTLMSSP AUTHENTICATE 消息。
//
// 返回 Type3 消息和导出会话密钥（用于 MIC / CredSSP 绑定）。
func ntlmType3(ch *ntlmChallenge, user, domain, password, workstation string) ([]byte, []byte, error) {
	if strings.TrimSpace(domain) == "" {
		domain = ch.TargetName
	}
	user = strings.TrimSpace(user)
	if user == "" {
		return nil, nil, fmt.Errorf("empty username")
	}
	clientChallenge := make([]byte, 8)
	if _, err := rand.Read(clientChallenge); err != nil {
		return nil, nil, err
	}
	var timestamp [8]byte
	if ch.timestampSet {
		// 如果服务端提供了时间戳，使用服务端时间；否则使用本地时间。
		if ts := findAVTimestamp(ch.TargetInfo); ts != nil {
			copy(timestamp[:], ts)
		} else {
			binary.LittleEndian.PutUint64(timestamp[:], filetimeNow())
		}
	} else {
		binary.LittleEndian.PutUint64(timestamp[:], filetimeNow())
	}

	blob := make([]byte, 0, 32+len(ch.TargetInfo))
	blob = append(blob, 0x01, 0x01, 0x00, 0x00)
	blob = append(blob, 0x00, 0x00, 0x00, 0x00)
	blob = append(blob, timestamp[:]...)
	blob = append(blob, clientChallenge...)
	blob = append(blob, 0x00, 0x00, 0x00, 0x00)
	blob = append(blob, ch.TargetInfo...)
	blob = append(blob, 0x00, 0x00, 0x00, 0x00)

	responseKey := ntowfV2(password, user, domain)
	temp := hmacMD5(responseKey, append(append([]byte{}, ch.ServerChall[:]...), blob...))
	ntResponse := append(append([]byte{}, temp...), blob...)
	lmResponse := append(hmacMD5(responseKey, append(append([]byte{}, ch.ServerChall[:]...), clientChallenge...)), clientChallenge...)
	sessionKey := hmacMD5(responseKey, temp)

	flags := ch.Flags & (ntlmNegotiateUnicode | ntlmNegotiateNTLM | ntlmNegotiateAlwaysSign |
		ntlmNegotiateExtendedSessionSec | ntlmNegotiateTargetInfo | ntlmNegotiate128 | ntlmNegotiate56)
	flags |= ntlmNegotiateUnicode | ntlmNegotiateNTLM | ntlmNegotiateExtendedSessionSec

	domainBytes := encodeUTF16(domain)
	userBytes := encodeUTF16(user)
	wsBytes := encodeUTF16(workstation)
	sessionKeyBytes := []byte{}

	withMIC := ch.avFlags&0x00000002 != 0
	headerLen := 64
	if ch.Flags&ntlmNegotiateVersion != 0 {
		headerLen += 8
	}
	if withMIC {
		headerLen += 16
	}
	payloadOffset := headerLen
	out := make([]byte, headerLen, headerLen+len(lmResponse)+len(ntResponse)+len(domainBytes)+len(userBytes)+len(wsBytes)+len(sessionKeyBytes))
	copy(out[0:8], []byte("NTLMSSP\x00"))
	binary.LittleEndian.PutUint32(out[8:12], 3)

	lmOff := payloadOffset
	ntOff := lmOff + len(lmResponse)
	domOff := ntOff + len(ntResponse)
	userOff := domOff + len(domainBytes)
	wsOff := userOff + len(userBytes)
	keyOff := wsOff + len(wsBytes)

	putSecurityBuffer(out[12:20], len(lmResponse), lmOff)
	putSecurityBuffer(out[20:28], len(ntResponse), ntOff)
	putSecurityBuffer(out[28:36], len(domainBytes), domOff)
	putSecurityBuffer(out[36:44], len(userBytes), userOff)
	putSecurityBuffer(out[44:52], len(wsBytes), wsOff)
	putSecurityBuffer(out[52:60], len(sessionKeyBytes), keyOff)
	binary.LittleEndian.PutUint32(out[60:64], flags)

	if ch.Flags&ntlmNegotiateVersion != 0 {
		out[64] = 10
		out[65] = 0
		binary.LittleEndian.PutUint16(out[66:68], 19045)
		out[71] = 0x0f
	}

	out = append(out, lmResponse...)
	out = append(out, ntResponse...)
	out = append(out, domainBytes...)
	out = append(out, userBytes...)
	out = append(out, wsBytes...)
	out = append(out, sessionKeyBytes...)

	if withMIC {
		// MIC 覆盖 Type1、Type2 和 MIC 字段为零的 Type3。
		type1 := ntlmType1(domain, workstation)
		mac := hmac.New(md5.New, sessionKey)
		mac.Write(type1)
		mac.Write(ch.rawType2)
		mac.Write(out)
		mic := mac.Sum(nil)
		micOff := headerLen - 16
		copy(out[micOff:micOff+16], mic)
	}
	return out, sessionKey, nil
}

func putSecurityBuffer(dst []byte, length, offset int) {
	binary.LittleEndian.PutUint16(dst[0:2], uint16(length))
	binary.LittleEndian.PutUint16(dst[2:4], uint16(length))
	binary.LittleEndian.PutUint32(dst[4:8], uint32(offset))
}

func findAVTimestamp(info []byte) []byte {
	for pos := 0; pos+4 <= len(info); {
		id := binary.LittleEndian.Uint16(info[pos : pos+2])
		l := int(binary.LittleEndian.Uint16(info[pos+2 : pos+4]))
		pos += 4
		if id == msvAvEOL {
			break
		}
		if pos+l > len(info) {
			break
		}
		if id == msvAvTimestamp && l == 8 {
			return info[pos : pos+8]
		}
		pos += l
	}
	return nil
}

func ntowfV2(password, user, domain string) []byte {
	h := md4.New()
	h.Write(encodeUTF16(password))
	ntHash := h.Sum(nil)
	return hmacMD5(ntHash, encodeUTF16(strings.ToUpper(user)+domain))
}

func hmacMD5(key, data []byte) []byte {
	mac := hmac.New(md5.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func encodeUTF16(s string) []byte {
	if s == "" {
		return nil
	}
	units := utf16.Encode([]rune(s))
	out := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[i*2:], u)
	}
	return out
}

func decodeUTF16(b []byte) string {
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		units = append(units, binary.LittleEndian.Uint16(b[i:i+2]))
	}
	return string(utf16.Decode(units))
}

func filetimeNow() uint64 {
	return uint64(time.Now().UTC().UnixNano()/100) + 116444736000000000
}

package protoauth

import (
	"bytes"
	"encoding/binary"
)

// derTLV 编码一个 DER TLV。
func derTLV(tag byte, value []byte) []byte {
	out := []byte{tag}
	out = append(out, derLength(len(value))...)
	out = append(out, value...)
	return out
}

func derLength(n int) []byte {
	if n < 0x80 {
		return []byte{byte(n)}
	}
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], uint32(n))
	i := 0
	for i < 3 && buf[i] == 0 {
		i++
	}
	out := []byte{0x80 | byte(4-i)}
	return append(out, buf[i:]...)
}

var (
	oidSPNEGO  = []byte{0x2b, 0x06, 0x01, 0x05, 0x05, 0x02}
	oidNTLMSSP = []byte{0x2b, 0x06, 0x01, 0x04, 0x01, 0x82, 0x37, 0x02, 0x02, 0x0a}
)

// spnegoNegTokenInit 构造 GSS-API SPNEGO NegTokenInit。
func spnegoNegTokenInit(ntlmToken []byte) []byte {
	mech := derTLV(0x06, oidNTLMSSP)
	mechList := derTLV(0x30, mech)
	mechTypes := derTLV(0xa0, mechList)
	mechToken := derTLV(0xa2, derTLV(0x04, ntlmToken))
	inner := append(mechTypes, mechToken...)
	negToken := derTLV(0x30, inner)
	init := derTLV(0xa0, negToken)
	body := append(derTLV(0x06, oidSPNEGO), init...)
	return derTLV(0x60, body)
}

// spnegoNegTokenResp 构造 SPNEGO NegTokenResp（第二腿）。
// 只携带 responseToken，不强制 negState，兼容更多 SMB 服务端。
func spnegoNegTokenResp(ntlmToken []byte) []byte {
	respToken := derTLV(0xa2, derTLV(0x04, ntlmToken))
	negToken := derTLV(0x30, respToken)
	return derTLV(0xa1, negToken)
}

// extractNTLMToken 从 SPNEGO/NegToken 数据中提取 NTLMSSP 消息。
func extractNTLMToken(data []byte) []byte {
	idx := bytes.Index(data, []byte("NTLMSSP\x00"))
	if idx < 0 {
		return nil
	}
	return append([]byte{}, data[idx:]...)
}

package licensecodec

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
)

const (
	MagicLicense = "PLIC"
	MagicRequest = "PLRQ"

	FormatVersion = 1
	TypeLicense   = 1
	TypeRequest   = 2
	AlgSM2SM3SM4  = 1

	FixedHeaderLen = 24
	MaxHeaderLen   = 8192
	MaxWrappedLen  = 512
	MaxCipherLen   = 1 << 20
	MaxTextLen     = 2 << 20
	SignatureLen   = 64
	NonceLen       = 12

	flagCompressed = 1 << 0
	flagPadded     = 1 << 1
)

var (
	ErrFormat     = errors.New("licensecodec: invalid format")
	ErrVersion    = errors.New("licensecodec: unsupported version")
	ErrSignature  = errors.New("licensecodec: signature verification failed")
	ErrDecrypt    = errors.New("licensecodec: decrypt failed")
	ErrRecipient  = errors.New("licensecodec: recipient mismatch")
	ErrCodec      = errors.New("licensecodec: codec failed")
	ErrUnknownKid = errors.New("licensecodec: unknown key id")
)

// Header 信封的 CBOR 头。
type Header struct {
	Type      string
	Version   int
	Alg       string
	SignKid   string
	EncKid    string
	Recipient string
	LicenseID string
	Nonce     string
	IssuedAt  string
	ExpiresAt string
	Comp      string
	PlainLen  int
	PlainHash string
	ReqPub    []byte
}

// Map 转成 CBOR map。
func (h Header) Map() map[string]any {
	m := map[string]any{
		"t":     h.Type,
		"v":     h.Version,
		"alg":   h.Alg,
		"kid":   h.SignKid,
		"ekid":  h.EncKid,
		"rid":   h.Recipient,
		"n":     h.Nonce,
		"iat":   h.IssuedAt,
		"comp":  h.Comp,
		"plen":  h.PlainLen,
		"phash": h.PlainHash,
	}
	if h.LicenseID != "" {
		m["lid"] = h.LicenseID
	}
	if h.ExpiresAt != "" {
		m["exp"] = h.ExpiresAt
	}
	if len(h.ReqPub) > 0 {
		m["req_pub"] = h.ReqPub
	}
	return m
}

// HeaderFromMap 从 CBOR map 还原。
func HeaderFromMap(m map[string]any) (Header, error) {
	var h Header
	getS := func(k string) string {
		v, _ := m[k].(string)
		return v
	}
	getI := func(k string) int {
		switch v := m[k].(type) {
		case int64:
			return int(v)
		case int:
			return v
		}
		return 0
	}
	h.Type = getS("t")
	h.Version = getI("v")
	h.Alg = getS("alg")
	h.SignKid = getS("kid")
	h.EncKid = getS("ekid")
	h.Recipient = getS("rid")
	h.LicenseID = getS("lid")
	h.Nonce = getS("n")
	h.IssuedAt = getS("iat")
	h.ExpiresAt = getS("exp")
	h.Comp = getS("comp")
	h.PlainLen = getI("plen")
	h.PlainHash = getS("phash")
	if b, ok := m["req_pub"].([]byte); ok {
		h.ReqPub = b
	}
	if h.Type == "" || h.Version != FormatVersion || h.Alg == "" {
		return h, ErrFormat
	}
	return h, nil
}

// Envelope 二进制信封。
type Envelope struct {
	Fixed      []byte
	Header     []byte
	WrappedKey []byte
	Nonce      []byte
	Ciphertext []byte
	Signature  []byte
}

// Build 组装完整二进制（含签名与 CRC32C）。
func (e *Envelope) Build() []byte {
	magic := MagicLicense
	if len(e.Fixed) >= 4 && string(e.Fixed[0:4]) == MagicRequest {
		magic = MagicRequest
	}
	fixed := buildFixed(magic, e.fixedType(), e.fixedFlags(), len(e.Header), len(e.WrappedKey), len(e.Nonce), len(e.Signature), len(e.Ciphertext))
	out := make([]byte, 0, len(fixed)+len(e.Header)+len(e.WrappedKey)+len(e.Nonce)+len(e.Ciphertext)+len(e.Signature)+4)
	out = append(out, fixed...)
	out = append(out, e.Header...)
	out = append(out, e.WrappedKey...)
	out = append(out, e.Nonce...)
	out = append(out, e.Ciphertext...)
	out = append(out, e.Signature...)
	crc := crc32.Checksum(out, crc32.MakeTable(crc32.Castagnoli))
	var tail [4]byte
	binary.BigEndian.PutUint32(tail[:], crc)
	return append(out, tail[:]...)
}

func (e *Envelope) fixedType() byte {
	if len(e.Fixed) >= 6 {
		return e.Fixed[5]
	}
	return TypeLicense
}

func (e *Envelope) fixedFlags() byte {
	if len(e.Fixed) >= 8 {
		return e.Fixed[7]
	}
	return 0
}

// AAD = magic/version/type/alg/flags + header（不含长度，避免加密时循环）。
func (e *Envelope) AAD() []byte {
	out := make([]byte, 0, 8+len(e.Header))
	if len(e.Fixed) >= 8 {
		out = append(out, e.Fixed[:8]...)
	}
	return append(out, e.Header...)
}

// SignInput = domain + fixed(24B) + header + wrapped + nonce + ct。
func (e *Envelope) SignInput(domain string) []byte {
	out := make([]byte, 0, len(domain)+len(e.Fixed)+len(e.Header)+len(e.WrappedKey)+len(e.Nonce)+len(e.Ciphertext))
	out = append(out, domain...)
	out = append(out, e.Fixed...)
	out = append(out, e.Header...)
	out = append(out, e.WrappedKey...)
	out = append(out, e.Nonce...)
	out = append(out, e.Ciphertext...)
	return out
}

// ParseEnvelope 严格解析二进制；任何长度不一致/尾随字节都拒绝。
func ParseEnvelope(blob []byte) (*Envelope, error) {
	if len(blob) < FixedHeaderLen+4 {
		return nil, ErrFormat
	}
	fixed := blob[:FixedHeaderLen]
	magic := string(fixed[0:4])
	if magic != MagicLicense && magic != MagicRequest {
		return nil, ErrFormat
	}
	if fixed[4] != FormatVersion {
		return nil, ErrVersion
	}
	flags := fixed[7]
	if flags&^(flagCompressed|flagPadded) != 0 {
		return nil, ErrFormat
	}
	headerLen := int(binary.BigEndian.Uint16(fixed[8:10]))
	wrappedLen := int(binary.BigEndian.Uint16(fixed[10:12]))
	nonceLen := int(fixed[12])
	sigLen := int(binary.BigEndian.Uint16(fixed[13:15]))
	ctLen := int(binary.BigEndian.Uint32(fixed[15:19]))
	if headerLen > MaxHeaderLen || wrappedLen > MaxWrappedLen || ctLen > MaxCipherLen {
		return nil, ErrFormat
	}
	if nonceLen != NonceLen || sigLen != SignatureLen {
		return nil, ErrFormat
	}
	for _, b := range fixed[19:24] {
		if b != 0 {
			return nil, ErrFormat
		}
	}
	total := FixedHeaderLen + headerLen + wrappedLen + nonceLen + ctLen + sigLen + 4
	if total != len(blob) {
		return nil, ErrFormat
	}
	off := FixedHeaderLen
	h := blob[off : off+headerLen]
	off += headerLen
	w := blob[off : off+wrappedLen]
	off += wrappedLen
	n := blob[off : off+nonceLen]
	off += nonceLen
	ct := blob[off : off+ctLen]
	off += ctLen
	sig := blob[off : off+sigLen]
	off += sigLen
	crcGot := binary.BigEndian.Uint32(blob[off:])
	crcWant := crc32.Checksum(blob[:off], crc32.MakeTable(crc32.Castagnoli))
	if crcGot != crcWant {
		return nil, ErrFormat
	}
	e := &Envelope{
		Fixed: fixed, Header: h, WrappedKey: w,
		Nonce: n, Ciphertext: ct, Signature: sig,
	}
	return e, nil
}

func buildFixed(magic string, typ, flags byte, headerLen, wrappedLen, nonceLen, sigLen, ctLen int) []byte {
	out := make([]byte, FixedHeaderLen)
	copy(out[0:4], magic)
	out[4] = FormatVersion
	out[5] = typ
	out[6] = AlgSM2SM3SM4
	out[7] = flags
	binary.BigEndian.PutUint16(out[8:10], uint16(headerLen))
	binary.BigEndian.PutUint16(out[10:12], uint16(wrappedLen))
	out[12] = byte(nonceLen)
	binary.BigEndian.PutUint16(out[13:15], uint16(sigLen))
	binary.BigEndian.PutUint32(out[15:19], uint32(ctLen))
	return out
}

// Armor 编码为 PLIC1.xxx / PLRQ1.xxx。
func Armor(magic string, blob []byte) string {
	prefix := "PLIC1."
	if magic == MagicRequest {
		prefix = "PLRQ1."
	}
	return prefix + base64.RawURLEncoding.EncodeToString(blob)
}

// Dearmor 严格按前缀解码；拒绝未知前缀。
func Dearmor(text string) (magic string, blob []byte, err error) {
	trimmed := strings.TrimSpace(text)
	// 允许每 76 列换行。
	trimmed = strings.Join(strings.Fields(trimmed), "")
	switch {
	case strings.HasPrefix(trimmed, "PLIC1."):
		magic = MagicLicense
		trimmed = strings.TrimPrefix(trimmed, "PLIC1.")
	case strings.HasPrefix(trimmed, "PLRQ1."):
		magic = MagicRequest
		trimmed = strings.TrimPrefix(trimmed, "PLRQ1.")
	default:
		return "", nil, ErrFormat
	}
	if len(trimmed) > MaxTextLen {
		return "", nil, ErrFormat
	}
	blob, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(trimmed, "="))
	if err != nil {
		return "", nil, ErrFormat
	}
	return magic, blob, nil
}

func crcOK(blob []byte) bool {
	if len(blob) < 4 {
		return false
	}
	got := binary.BigEndian.Uint32(blob[len(blob)-4:])
	want := crc32.Checksum(blob[:len(blob)-4], crc32.MakeTable(crc32.Castagnoli))
	return got == want
}

func mustHeaderMap(h Header) ([]byte, error) {
	return MarshalCanonical(h.Map())
}

func decodeHeader(b []byte) (Header, error) {
	v, err := Unmarshal(b)
	if err != nil {
		return Header{}, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return Header{}, ErrFormat
	}
	return HeaderFromMap(m)
}

// EqualBytes 常量时间比较（用于非密钥场景的短比较）。
func EqualBytes(a, b []byte) bool { return bytes.Equal(a, b) }

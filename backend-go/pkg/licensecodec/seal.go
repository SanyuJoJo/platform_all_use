package licensecodec

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

const (
	domainLicense = "PLATS-LICENSE-SEALED-V1\x00"
	domainRequest = "PLATS-REQUEST-SEALED-V1\x00"

	maxDecompress = 4 << 20
)

// SealLicense 把授权 payload 密封为 PLIC1.xxx。
func SealLicense(ctx context.Context, c Crypto, payload map[string]any,
	signKid, encKid string, recipientPub []byte,
	licenseID, nonce, issuedAt, expiresAt string) (string, error) {

	return seal(ctx, c, MagicLicense, TypeLicense, domainLicense, "license",
		payload, signKid, encKid, recipientPub, nil, licenseID, nonce, issuedAt, expiresAt)
}

// SealRequest 把申请信息密封为 PLRQ1.xxx。
//
// signerPub 是本机安装公钥，写入 header.req_pub，供厂商验申请签名。
func SealRequest(ctx context.Context, c Crypto, payload map[string]any,
	signKid, encKid string, recipientPub, signerPub []byte,
	nonce, issuedAt string) (string, error) {

	return seal(ctx, c, MagicRequest, TypeRequest, domainRequest, "request",
		payload, signKid, encKid, recipientPub, signerPub, "", nonce, issuedAt, "")
}

func seal(ctx context.Context, c Crypto, magic string, typ byte, domain, htype string,
	payload map[string]any, signKid, encKid string, recipientPub, reqPub []byte,
	licenseID, nonce, issuedAt, expiresAt string) (string, error) {

	plain, err := MarshalCanonical(payload)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrCodec, err)
	}
	body, comp, flags, err := compressAndPad(plain)
	if err != nil {
		return "", err
	}
	hash := c.SM3(plain)
	if len(hash) != 32 {
		return "", errors.New("SM3 不可用")
	}

	ck := make([]byte, 16)
	nb := make([]byte, 12)
	if _, err := rand.Read(ck); err != nil {
		return "", err
	}
	if _, err := rand.Read(nb); err != nil {
		return "", err
	}
	defer zero(ck)

	rid := fingerprintPub(c, recipientPub)
	h := Header{
		Type: htype, Version: FormatVersion, Alg: "SM2-SM3+SM4-GCM",
		SignKid: signKid, EncKid: encKid, Recipient: rid,
		LicenseID: licenseID, Nonce: nonce,
		IssuedAt: issuedAt, ExpiresAt: expiresAt,
		Comp: comp, PlainLen: len(plain),
		PlainHash: hex.EncodeToString(hash),
		ReqPub:    reqPub,
	}
	header, err := mustHeaderMap(h)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrCodec, err)
	}

	e := &Envelope{
		Fixed:  buildFixed(magic, typ, flags, len(header), 0, len(nb), SignatureLen, len(body)),
		Header: header, Nonce: nb,
	}
	aad := e.AAD()
	ct, err := c.SealAEAD(ck, nb, body, aad)
	if err != nil {
		return "", err
	}
	e.Ciphertext = ct
	wrapped, err := c.Encrypt(ctx, recipientPub, ck)
	if err != nil {
		return "", err
	}
	e.WrappedKey = wrapped
	e.Fixed = buildFixed(magic, typ, flags, len(header), len(wrapped), len(nb), SignatureLen, len(ct))

	sig, err := c.Sign(ctx, signKid, e.SignInput(domain))
	if err != nil {
		return "", err
	}
	if len(sig) != SignatureLen {
		return "", ErrFormat
	}
	e.Signature = sig
	return Armor(magic, e.Build()), nil
}

// OpenLicense 解封 PLIC1.xxx。
//
// localInstallPub 用于校验 header.rid；为空则跳过接收方指纹校验（仅测试）。
func OpenLicense(ctx context.Context, c Crypto, text string, localInstallPub []byte) (map[string]any, Header, error) {
	return open(ctx, c, MagicLicense, TypeLicense, domainLicense, "license", text, localInstallPub)
}

// OpenRequest 解封 PLRQ1.xxx。
//
// vendorEncPub 用于校验 header.rid；签名公钥使用 header.req_pub（TOFU，
// 签发端仍需人工核对订单）。
func OpenRequest(ctx context.Context, c Crypto, text string, vendorEncPub []byte) (map[string]any, Header, error) {
	return open(ctx, c, MagicRequest, TypeRequest, domainRequest, "request", text, vendorEncPub)
}

// PubVerifier 可选：用指定公钥验签（用于申请文件里的 req_pub）。
type PubVerifier interface {
	VerifyWithPub(ctx context.Context, pub []byte, data, sig []byte) (bool, error)
}

func open(ctx context.Context, c Crypto, magic string, typ byte, domain, htype,
	text string, recipientPub []byte) (map[string]any, Header, error) {

	gotMagic, blob, err := Dearmor(text)
	if err != nil {
		return nil, Header{}, err
	}
	if gotMagic != magic {
		return nil, Header{}, ErrFormat
	}
	e, err := ParseEnvelope(blob)
	if err != nil {
		return nil, Header{}, err
	}
	if string(e.Fixed[0:4]) != magic || e.Fixed[5] != typ {
		return nil, Header{}, ErrFormat
	}
	h, err := decodeHeader(e.Header)
	if err != nil {
		return nil, Header{}, err
	}
	if h.Type != htype {
		return nil, Header{}, ErrFormat
	}
	if len(recipientPub) > 0 && fingerprintPub(c, recipientPub) != h.Recipient {
		return nil, Header{}, ErrRecipient
	}

	signTarget := e.SignInput(domain)
	var ok bool
	if htype == "request" {
		pv, isPV := c.(PubVerifier)
		if !isPV || len(h.ReqPub) == 0 {
			return nil, Header{}, ErrFormat
		}
		ok, err = pv.VerifyWithPub(ctx, h.ReqPub, signTarget, e.Signature)
	} else {
		ok, err = c.Verify(ctx, h.SignKid, signTarget, e.Signature)
	}
	if err != nil {
		return nil, Header{}, err
	}
	if !ok {
		return nil, Header{}, ErrSignature
	}

	ck, err := c.Decrypt(ctx, h.EncKid, e.WrappedKey)
	if err != nil {
		return nil, Header{}, err
	}
	defer zero(ck)

	body, err := c.OpenAEAD(ck, e.Nonce, e.Ciphertext, e.AAD())
	if err != nil {
		return nil, Header{}, err
	}
	plain, err := unpadAndDecompress(body, h.Comp, h.PlainLen)
	if err != nil {
		return nil, Header{}, err
	}
	if len(plain) != h.PlainLen {
		return nil, Header{}, ErrFormat
	}
	sum := c.SM3(plain)
	if len(sum) != 32 || hex.EncodeToString(sum) != h.PlainHash {
		return nil, Header{}, ErrFormat
	}
	v, err := Unmarshal(plain)
	if err != nil {
		return nil, Header{}, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	payload, ok := v.(map[string]any)
	if !ok {
		return nil, Header{}, ErrFormat
	}
	return payload, h, nil
}

func fingerprintPub(c Crypto, pub []byte) string {
	if len(pub) == 0 {
		return ""
	}
	sum := c.SM3(pub)
	if len(sum) != 32 {
		return ""
	}
	return hex.EncodeToString(sum[:8])
}

func compressAndPad(plain []byte) (body []byte, comp string, flags byte, err error) {
	flags = flagPadded
	if len(plain) >= 512 {
		var buf bytes.Buffer
		w, err := flate.NewWriter(&buf, flate.BestSpeed)
		if err != nil {
			return nil, "", 0, err
		}
		if _, err := w.Write(plain); err != nil {
			return nil, "", 0, err
		}
		if err := w.Close(); err != nil {
			return nil, "", 0, err
		}
		body = buf.Bytes()
		comp = "flate"
		flags |= flagCompressed
	} else {
		body = append([]byte(nil), plain...)
		comp = "none"
	}
	body = padISO7816(body, 256)
	return body, comp, flags, nil
}

func padISO7816(in []byte, block int) []byte {
	pad := block - len(in)%block
	if pad == 0 {
		pad = block
	}
	out := make([]byte, len(in)+pad)
	copy(out, in)
	out[len(in)] = 0x80
	return out
}

func unpadAndDecompress(body []byte, comp string, plainLen int) ([]byte, error) {
	if len(body) == 0 {
		return nil, ErrCodec
	}
	i := len(body) - 1
	for i >= 0 && body[i] == 0 {
		i--
	}
	if i < 0 || body[i] != 0x80 {
		return nil, ErrCodec
	}
	unpadded := body[:i]
	switch comp {
	case "none":
		return append([]byte(nil), unpadded...), nil
	case "flate":
		r := flate.NewReader(bytes.NewReader(unpadded))
		defer r.Close()
		limited := io.LimitReader(r, int64(maxDecompress)+1)
		out, err := io.ReadAll(limited)
		if err != nil {
			return nil, ErrCodec
		}
		if len(out) > maxDecompress || len(out) != plainLen {
			return nil, ErrCodec
		}
		return out, nil
	default:
		return nil, ErrCodec
	}
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

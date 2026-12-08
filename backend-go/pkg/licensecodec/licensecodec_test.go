package licensecodec

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// fakeCrypto 只用于测试信封逻辑，不提供真实密码学安全性。
type fakeCrypto struct{}

func (fakeCrypto) Sign(_ context.Context, _ string, data []byte) ([]byte, error) {
	sum := sha256.Sum256(data)
	out := make([]byte, 64)
	copy(out, sum[:])
	copy(out[32:], sum[:])
	return out, nil
}

func (fakeCrypto) Verify(_ context.Context, _ string, data, sig []byte) (bool, error) {
	want, _ := fakeCrypto{}.Sign(context.Background(), "", data)
	return bytes.Equal(want, sig), nil
}

func (fakeCrypto) Encrypt(_ context.Context, _ []byte, plain []byte) ([]byte, error) {
	out := append([]byte(nil), plain...)
	for i := range out {
		out[i] ^= 0xa5
	}
	return append([]byte{0x04}, out...), nil
}

func (fakeCrypto) Decrypt(_ context.Context, _ string, wrapped []byte) ([]byte, error) {
	if len(wrapped) < 1 {
		return nil, ErrDecrypt
	}
	out := append([]byte(nil), wrapped[1:]...)
	for i := range out {
		out[i] ^= 0xa5
	}
	return out, nil
}

func (fakeCrypto) SealAEAD(key, nonce, plain, aad []byte) ([]byte, error) {
	out := make([]byte, 0, len(plain)+16)
	out = append(out, plain...)
	for i := range out {
		out[i] ^= key[i%len(key)] ^ nonce[i%len(nonce)] ^ aad[i%len(aad)]
	}
	sum := sha256.Sum256(append(append(append([]byte{}, key...), nonce...), aad...))
	return append(out, sum[:16]...), nil
}

func (fakeCrypto) OpenAEAD(key, nonce, ct, aad []byte) ([]byte, error) {
	if len(ct) < 16 {
		return nil, ErrDecrypt
	}
	body, tag := ct[:len(ct)-16], ct[len(ct)-16:]
	out := append([]byte(nil), body...)
	for i := range out {
		out[i] ^= key[i%len(key)] ^ nonce[i%len(nonce)] ^ aad[i%len(aad)]
	}
	sum := sha256.Sum256(append(append(append([]byte{}, key...), nonce...), aad...))
	if !bytes.Equal(tag, sum[:16]) {
		return nil, ErrDecrypt
	}
	return out, nil
}

func (fakeCrypto) SM3(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}

func TestCBORRoundTrip(t *testing.T) {
	in := map[string]any{
		"b": "二", "a": int64(1), "arr": []any{"x", int64(2)},
		"bytes": []byte{1, 2, 3}, "ok": true, "nil": nil,
	}
	raw, err := MarshalCanonical(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if m["b"] != "二" || m["a"] != int64(1) || m["ok"] != true {
		t.Fatalf("unexpected: %#v", m)
	}
}

func TestSealOpenRoundTrip(t *testing.T) {
	c := fakeCrypto{}
	pub := []byte("install-pub-pem")
	payload := map[string]any{
		"schema":     "plats-license/v3",
		"license_id": "0193",
		"expires_at": "2027-12-01T00:00:00Z",
		"modules":    []any{"ssl_proxy"},
	}
	text, err := SealLicense(context.Background(), c, payload,
		"lic-2026-01", "install-A1B2", pub, "0193", "n1",
		"2026-12-01T00:00:00Z", "2027-12-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, "PLIC1.") {
		t.Fatalf("bad prefix: %s", text[:12])
	}
	// Base64 解码后不应出现明文字段。
	_, blob, err := Dearmor(text)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(blob, []byte("expires_at")) || bytes.Contains(blob, []byte("ssl_proxy")) {
		t.Fatal("sealed blob contains plaintext")
	}
	got, h, err := OpenLicense(context.Background(), c, text, pub)
	if err != nil {
		t.Fatal(err)
	}
	if got["license_id"] != "0193" || h.SignKid != "lic-2026-01" {
		t.Fatalf("unexpected payload/header: %#v %#v", got, h)
	}
}

func TestSealedTamperFails(t *testing.T) {
	c := fakeCrypto{}
	pub := []byte("install-pub-pem")
	text, err := SealLicense(context.Background(), c, map[string]any{"a": "b"},
		"lic", "install", pub, "id", "n", "iat", "exp")
	if err != nil {
		t.Fatal(err)
	}
	_, blob, _ := Dearmor(text)
	blob[len(blob)/2] ^= 0x01
	bad := Armor(MagicLicense, blob)
	if _, _, err := OpenLicense(context.Background(), c, bad, pub); err == nil {
		t.Fatal("tampered envelope should fail")
	}
}

func TestRecipientMismatch(t *testing.T) {
	c := fakeCrypto{}
	text, err := SealLicense(context.Background(), c, map[string]any{"a": "b"},
		"lic", "install", []byte("pub-A"), "id", "n", "iat", "exp")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenLicense(context.Background(), c, text, []byte("pub-B")); err == nil {
		t.Fatal("recipient mismatch should fail")
	}
}

func TestHeaderHashHex(t *testing.T) {
	sum := sha256.Sum256([]byte("x"))
	if len(hex.EncodeToString(sum[:])) != 64 {
		t.Fatal("hex length")
	}
}

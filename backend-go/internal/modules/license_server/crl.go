package license_server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"backend-go/pkg/licensecodec"
)

const crlDomain = "PLATS-CRL-V1\x00"

// CRLEntry 单条吊销记录。
type CRLEntry struct {
	LicenseID  string    `json:"license_id"`
	LicenseKey string    `json:"license_key"`
	RevokedAt  time.Time `json:"revoked_at"`
	Reason     string    `json:"reason"`
}

// CRLDocument CRL 文档（签名覆盖 canonical JSON）。
type CRLDocument struct {
	Schema      string     `json:"schema"`
	Version     uint       `json:"version"`
	Kid         string     `json:"kid"`
	GeneratedAt time.Time  `json:"generated_at"`
	NextUpdate  time.Time  `json:"next_update"`
	Entries     []CRLEntry `json:"entries"`
}

// CRLResult 生成/查询结果。
type CRLResult struct {
	Document  CRLDocument `json:"document"`
	Signature string      `json:"signature"`
}

// GenerateCRL 根据已吊销记录生成新版本 CRL 并签名。
//
// 私钥只在服务端；客户端只拿 CRL 文档 + 签名。
func (s *Service) GenerateCRL(ctx context.Context, operator string) (*CRLResult, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("签发服务未初始化")
	}

	var maxVersion int64
	if err := s.db.Model(&LicenseCRL{}).
		Select("COALESCE(MAX(version),0)").Scan(&maxVersion).Error; err != nil {
		return nil, fmt.Errorf("查询 CRL 版本失败: %w", err)
	}

	var revoked []IssuedLicense
	if err := s.db.Where("revoked = ?", true).
		Order("license_id ASC").Find(&revoked).Error; err != nil {
		return nil, fmt.Errorf("查询吊销记录失败: %w", err)
	}
	entries := make([]CRLEntry, 0, len(revoked))
	for _, r := range revoked {
		revokedAt := time.Time{}
		if r.RevokedAt != nil {
			revokedAt = r.RevokedAt.UTC()
		}
		entries = append(entries, CRLEntry{
			LicenseID:  r.LicenseID,
			LicenseKey: r.LicenseKey,
			RevokedAt:  revokedAt,
			Reason:     r.RevokeReason,
		})
	}
	now := time.Now().UTC()
	kid := s.signKid
	if strings.TrimSpace(kid) == "" {
		kid = "lic-2026-01"
	}
	doc := CRLDocument{
		Schema:      "plats-license-crl/v1",
		Version:     uint(maxVersion + 1),
		Kid:         kid,
		GeneratedAt: now,
		NextUpdate:  now.Add(30 * 24 * time.Hour),
		Entries:     entries,
	}
	canonical, err := crlCanonical(&doc)
	if err != nil {
		return nil, err
	}
	sig, err := s.signCRL(ctx, canonical)
	if err != nil {
		s.audit("crl_generate", "", operator, err.Error(), false)
		return nil, err
	}

	rec := &LicenseCRL{
		Version: doc.Version, Kid: doc.Kid,
		Document: string(canonical), Signature: sig,
		GeneratedAt: doc.GeneratedAt, NextUpdate: doc.NextUpdate,
		CreatedAt: now,
	}
	if err := s.db.Create(rec).Error; err != nil {
		s.audit("crl_generate", "", operator, err.Error(), false)
		return nil, fmt.Errorf("保存 CRL 失败: %w", err)
	}
	s.audit("crl_generate", "", operator,
		fmt.Sprintf("version=%d entries=%d", doc.Version, len(entries)), true)

	return &CRLResult{Document: doc, Signature: sig}, nil
}

// CurrentCRL 返回最新 CRL。
func (s *Service) CurrentCRL() (*CRLResult, error) {
	var rec LicenseCRL
	if err := s.db.Order("version DESC").First(&rec).Error; err != nil {
		return nil, fmt.Errorf("CRL 不存在: %w", err)
	}
	var doc CRLDocument
	if err := json.Unmarshal([]byte(rec.Document), &doc); err != nil {
		return nil, fmt.Errorf("CRL 文档损坏: %w", err)
	}
	return &CRLResult{Document: doc, Signature: rec.Signature}, nil
}

func (s *Service) signCRL(ctx context.Context, data []byte) (string, error) {
	return s.signDomain(ctx, crlDomain, data)
}

func (s *Service) signDomain(ctx context.Context, domain string, data []byte) (string, error) {
	payload := append([]byte(domain), data...)
	if s.sealingEnabled() {
		cc := licensecodec.NewCoreCrypto(s.sealBin, s.sealKey, "", "")
		sig, err := cc.Sign(ctx, "", payload)
		if err != nil {
			return "", fmt.Errorf("签名失败: %w", err)
		}
		return base64.RawURLEncoding.EncodeToString(sig), nil
	}
	if s.signer == nil {
		return "", fmt.Errorf("未配置签名器")
	}
	sig, err := s.signer.Sign(ctx, payload)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func crlCanonical(doc *CRLDocument) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

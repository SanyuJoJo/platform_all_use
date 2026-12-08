package license_server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	lic "backend-go/internal/modules/license"
)

const timeTokenDomain = "PLATS-TIME-TOKEN-V1\x00"

// TimeTokenRequest 时间令牌请求。
type TimeTokenRequest struct {
	LicenseKey  string `json:"license_key" binding:"required"`
	MachineCode string `json:"machine_code" binding:"required"`
	InstallID   string `json:"install_id"`
	Nonce       string `json:"nonce" binding:"required"`
}

// TimeTokenDocument 时间令牌文档（字段顺序与产品端一致）。
type TimeTokenDocument struct {
	Schema     string    `json:"schema"`
	Kid        string    `json:"kid"`
	LicenseKey string    `json:"license_key"`
	MachineFP  string    `json:"machine_fp"`
	InstallID  string    `json:"install_id"`
	Nonce      string    `json:"nonce"`
	ServerTime time.Time `json:"server_time"`
	IssuedAt   time.Time `json:"issued_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// TimeTokenResult 时间令牌响应。
type TimeTokenResult struct {
	Document  TimeTokenDocument `json:"document"`
	Signature string            `json:"signature"`
}

// IssueTimeToken 为在线客户签发短期时间令牌。
//
// 离线签发/离线使用不依赖该接口。
func (s *Service) IssueTimeToken(ctx context.Context, req TimeTokenRequest) (*TimeTokenResult, error) {
	rec, err := s.mustLoad(req.LicenseKey)
	if err != nil {
		return nil, err
	}
	if rec.Revoked {
		return nil, fmt.Errorf("该授权已被吊销")
	}
	now := time.Now().UTC()
	if now.After(rec.ExpiresAt.AddDate(0, 0, rec.GraceDays)) {
		return nil, fmt.Errorf("该授权已过期")
	}
	if strings.TrimSpace(rec.MachineCode) != "" &&
		strings.TrimSpace(req.MachineCode) != strings.TrimSpace(rec.MachineCode) {
		return nil, fmt.Errorf("机器码不匹配")
	}
	if strings.TrimSpace(rec.InstallID) != "" &&
		strings.TrimSpace(req.InstallID) != "" &&
		!strings.EqualFold(req.InstallID, rec.InstallID) {
		return nil, fmt.Errorf("安装标识不匹配")
	}

	kid := s.signKid
	if strings.TrimSpace(kid) == "" {
		kid = "lic-2026-01"
	}
	doc := TimeTokenDocument{
		Schema:     "plats-time-token/v1",
		Kid:        kid,
		LicenseKey: rec.LicenseKey,
		MachineFP:  lic.MachineCodeFingerprint(req.MachineCode),
		InstallID:  strings.TrimSpace(req.InstallID),
		Nonce:      strings.TrimSpace(req.Nonce),
		ServerTime: now,
		IssuedAt:   now,
		ExpiresAt:  now.Add(time.Hour),
	}
	canonical, err := canonicalTimeTokenDoc(&doc)
	if err != nil {
		return nil, err
	}
	sig, err := s.signDomain(ctx, timeTokenDomain, canonical)
	if err != nil {
		return nil, err
	}
	return &TimeTokenResult{Document: doc, Signature: sig}, nil
}

func canonicalTimeTokenDoc(doc *TimeTokenDocument) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

package license_server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"backend-go/internal/models"
	lic "backend-go/internal/modules/license"
	"backend-go/pkg/licensecodec"
)

// 授权类型白名单。
var allowedTypes = []string{"trial", "standard", "enterprise"}

// Signer 签名抽象。
//
// 生产实现是 CoreSigner（调铜锁 license_core）；
// 测试注入固定签名的替身，避免每个用例都依赖真实私钥与二进制。
type Signer interface {
	Sign(ctx context.Context, canonical []byte) ([]byte, error)
}

// Service 签发服务。
type Service struct {
	db     *gorm.DB
	signer Signer

	sealBin string
	sealKey string
	signKid string
	encKid  string
}

// NewService 构造签发服务。
func NewService(db *gorm.DB, signer Signer) *Service {
	return &Service{db: db, signer: signer}
}

// EnableSealing 启用密封签发（PLIC1）。
//
// 需要 license_core、签发私钥与 kid/ekid。未启用时继续输出 v2 明文。
func (s *Service) EnableSealing(bin, signKey, signKid, encKid string) {
	s.sealBin = strings.TrimSpace(bin)
	s.sealKey = strings.TrimSpace(signKey)
	s.signKid = strings.TrimSpace(signKid)
	s.encKid = strings.TrimSpace(encKid)
}

func (s *Service) sealingEnabled() bool {
	return s != nil && s.sealBin != "" && s.sealKey != ""
}

func formatOfContent(content []byte) string {
	if strings.HasPrefix(strings.TrimSpace(string(content)), "PLIC1.") {
		return "plic1"
	}
	return "v2"
}

// IssueRequest 签发请求。
type IssueRequest struct {
	Customer         string          `json:"customer" binding:"max=200"`
	LicenseType      string          `json:"license_type" binding:"required"`
	MachineCode      string          `json:"machine_code" binding:"max=255"`
	MachineFPVersion int             `json:"machine_fp_version"`
	InstallPub       string          `json:"install_pub"`
	InstallID        string          `json:"install_id" binding:"max=64"`
	NotBefore        *time.Time      `json:"not_before"`
	ExpiresAt        time.Time       `json:"expires_at" binding:"required"`
	GraceDays        int             `json:"grace_days"`
	MaxServices      int             `json:"max_services"`
	ServiceQuotas    map[string]int  `json:"service_quotas"`
	MaxUsers         int             `json:"max_users"`
	Modules          []string        `json:"authorized_modules"`
	Features         map[string]bool `json:"features"`
	Limits           map[string]int  `json:"limits"`
	Issuer           string          `json:"issuer" binding:"max=100"`
	// LicenseKey 可选；留空自动生成。
	LicenseKey string `json:"license_key" binding:"max=255"`
}

// Result 签发结果。
type Result struct {
	LicenseKey string `json:"license_key"`
	// Format plic1 / v2。
	Format string `json:"format,omitempty"`
	// Content .lic/.plic 文件内容，可直接下发或写盘。
	Content []byte `json:"-"`
	// ContentText 便于 HTTP 直接返回字符串。
	ContentText    string         `json:"content"`
	ActivationCode string         `json:"activation_code,omitempty"`
	Record         *IssuedLicense `json:"record"`
}

// ---------------------------------------------------------------------------
// 签发
// ---------------------------------------------------------------------------

// Issue 签发一份新的 v2 License。
func (s *Service) Issue(ctx context.Context, req IssueRequest, operator string) (*Result, error) {
	if err := validateIssueRequest(&req); err != nil {
		s.audit("issue", req.LicenseKey, operator, err.Error(), false)
		return nil, err
	}

	if req.LicenseKey == "" {
		req.LicenseKey = generateLicenseKey()
	}

	var existing int64
	if err := s.db.Model(&IssuedLicense{}).
		Where("license_key = ?", req.LicenseKey).
		Count(&existing).Error; err != nil {
		return nil, fmt.Errorf("校验 license_key 失败: %w", err)
	}
	if existing > 0 {
		return nil, fmt.Errorf("license_key 已存在: %s", req.LicenseKey)
	}

	// 默认新签发使用 v3 复合指纹；旧客户可显式传 1/2。
	if req.MachineFPVersion <= 0 {
		req.MachineFPVersion = 3
	}

	notBefore := time.Now().UTC()
	if req.NotBefore != nil {
		notBefore = req.NotBefore.UTC()
	}

	activation, hash, err := generateActivationCode()
	if err != nil {
		return nil, fmt.Errorf("生成激活码失败: %w", err)
	}

	rec := &IssuedLicense{
		LicenseID:          uuid.Must(uuid.NewV7()).String(),
		LicenseKey:         req.LicenseKey,
		Nonce:              generateNonce(),
		Sequence:           1,
		Customer:           strings.TrimSpace(req.Customer),
		LicenseType:        req.LicenseType,
		MachineCode:        strings.TrimSpace(req.MachineCode),
		MachineFPVersion:   req.MachineFPVersion,
		InstallPub:         req.InstallPub,
		InstallID:          strings.TrimSpace(req.InstallID),
		IssuedAt:           time.Now().UTC(),
		NotBefore:          notBefore,
		ExpiresAt:          req.ExpiresAt.UTC(),
		GraceDays:          req.GraceDays,
		MaxServices:        req.MaxServices,
		ServiceQuotas:      models.IntMap(req.ServiceQuotas),
		MaxUsers:           req.MaxUsers,
		Modules:            models.StringArray(req.Modules),
		Features:           models.BoolMap(req.Features),
		Limits:             models.IntMap(req.Limits),
		Issuer:             req.Issuer,
		ActivationCodeHash: hash,
		FormatVersion:      lic.FormatVersionV2,
	}
	if s.sealingEnabled() && rec.InstallPub != "" {
		rec.FormatVersion = 3
	}

	content, sigHex, err := s.signRecord(ctx, rec)
	if err != nil {
		s.audit("issue", req.LicenseKey, operator, err.Error(), false)
		return nil, err
	}
	rec.LastSignature = sigHex
	rec.EnvelopeText = string(content)

	if err := s.db.Create(rec).Error; err != nil {
		s.audit("issue", req.LicenseKey, operator, err.Error(), false)
		return nil, fmt.Errorf("保存签发记录失败: %w", err)
	}

	s.audit("issue", rec.LicenseKey, operator,
		fmt.Sprintf("type=%s expires=%s quotas=%d", rec.LicenseType,
			rec.ExpiresAt.Format(time.RFC3339), len(rec.ServiceQuotas)), true)

	return &Result{
		LicenseKey:     rec.LicenseKey,
		Format:         formatOfContent(content),
		Content:        content,
		ContentText:    string(content),
		ActivationCode: activation,
		Record:         rec,
	}, nil
}

// ---------------------------------------------------------------------------
// 续期 / 换绑 / 调配额 / 吊销
// ---------------------------------------------------------------------------

// Renew 续期：延长到期时间并重新签发。
func (s *Service) Renew(ctx context.Context, licenseKey string, newExpiry time.Time, graceDays *int, operator string) (*Result, error) {
	rec, err := s.mustLoad(licenseKey)
	if err != nil {
		return nil, err
	}
	if newExpiry.UTC().Before(rec.NotBefore) {
		return nil, fmt.Errorf("新到期时间不能早于生效时间")
	}
	if limit := maxExpiryFor(time.Now().UTC()); newExpiry.UTC().After(limit) {
		return nil, fmt.Errorf("续期后有效期不能超过 3 年（最晚 %s）", limit.Format(time.RFC3339))
	}
	rec.ExpiresAt = newExpiry.UTC()
	if graceDays != nil {
		if *graceDays < 0 || *graceDays > 365 {
			return nil, fmt.Errorf("宽限天数必须在 0-365 之间")
		}
		rec.GraceDays = *graceDays
	}
	return s.resignAndSave(ctx, rec, "renew", operator)
}

// Rebind 换绑：修改机器码并重新签发。
func (s *Service) Rebind(ctx context.Context, licenseKey, newMachineCode, operator string, installPub, installID string, fpVersion int) (*Result, error) {
	rec, err := s.mustLoad(licenseKey)
	if err != nil {
		return nil, err
	}
	rec.MachineCode = strings.TrimSpace(newMachineCode)
	if installPub != "" {
		rec.InstallPub = installPub
	}
	if installID != "" {
		rec.InstallID = strings.TrimSpace(installID)
	}
	if fpVersion > 0 {
		rec.MachineFPVersion = fpVersion
	}
	return s.resignAndSave(ctx, rec, "rebind", operator)
}

// SetQuotas 调整服务配额与用户上限，并重新签发。
func (s *Service) SetQuotas(
	ctx context.Context, licenseKey string,
	quotas map[string]int, maxServices, maxUsers *int, operator string,
) (*Result, error) {
	rec, err := s.mustLoad(licenseKey)
	if err != nil {
		return nil, err
	}

	if quotas != nil {
		for name, q := range quotas {
			if strings.TrimSpace(name) == "" {
				return nil, fmt.Errorf("服务名不能为空")
			}
			if q < 0 {
				return nil, fmt.Errorf("服务 %s 配额不能为负数", name)
			}
		}
		rec.ServiceQuotas = models.IntMap(quotas)
	}
	if maxServices != nil {
		if *maxServices < 0 {
			return nil, fmt.Errorf("服务种类上限不能为负数")
		}
		rec.MaxServices = *maxServices
	}
	if maxUsers != nil {
		if *maxUsers < 0 {
			return nil, fmt.Errorf("用户数上限不能为负数")
		}
		rec.MaxUsers = *maxUsers
	}
	if rec.MaxServices > 0 && len(rec.ServiceQuotas) > rec.MaxServices {
		return nil, fmt.Errorf("服务种类上限(%d)少于已配置配额的服务数(%d)",
			rec.MaxServices, len(rec.ServiceQuotas))
	}

	return s.resignAndSave(ctx, rec, "set_quotas", operator)
}

// Revoke 吊销。吊销后不再允许重新签发或激活。
func (s *Service) Revoke(ctx context.Context, licenseKey, reason, operator string) error {
	rec, err := s.mustLoad(licenseKey)
	if err != nil {
		return err
	}
	if rec.Revoked {
		return fmt.Errorf("License 已处于吊销状态")
	}
	now := time.Now().UTC()
	rec.Revoked = true
	rec.RevokedAt = &now
	rec.RevokeReason = truncate(reason, 255)
	if err := s.db.Save(rec).Error; err != nil {
		s.audit("revoke", licenseKey, operator, err.Error(), false)
		return fmt.Errorf("吊销失败: %w", err)
	}
	s.audit("revoke", licenseKey, operator, reason, true)
	return nil
}

// ---------------------------------------------------------------------------
// 删除
// ---------------------------------------------------------------------------

// Delete 删除一条签发记录。
//
// 与吊销的区别：
//   - 吊销（revoke）：记录保留，标记 revoked=true，用于追溯"曾经授权又作废"；
//   - 删除（delete）：彻底移除记录，**不再可查、不可续期/换绑/下载**。
//
// 为可回退考虑，删除前先写一条审计，失败不影响已删除记录本身。
func (s *Service) Delete(ctx context.Context, licenseKey, operator string) error {
	rec, err := s.mustLoad(licenseKey)
	if err != nil {
		return err
	}
	if err := s.db.Delete(&IssuedLicense{}, "license_key = ?", licenseKey).Error; err != nil {
		s.audit("delete", licenseKey, operator, err.Error(), false)
		return fmt.Errorf("删除失败: %w", err)
	}
	s.audit("delete", licenseKey, operator,
		fmt.Sprintf("customer=%s type=%s", rec.Customer, rec.LicenseType), true)
	return nil
}

// ---------------------------------------------------------------------------
// 查询 / 激活
// ---------------------------------------------------------------------------

// Get 查询签发记录。
func (s *Service) Get(licenseKey string) (*IssuedLicense, error) {
	return s.mustLoad(licenseKey)
}

// List 分页查询签发记录。
func (s *Service) List(page, pageSize int, keyword string) ([]*IssuedLicense, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}

	q := s.db.Model(&IssuedLicense{})
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("license_key LIKE ? OR customer LIKE ?", like, like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var list []*IssuedLicense
	if err := q.Order("id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// Activate 用激活码换取 .lic 内容。
//
// 激活码只存摘要，因此这里做全表比对不现实；实际部署应改为
// "激活码前 8 位作索引 + 摘要比对"。MVP 阶段授权量小，直接线性比对。
func (s *Service) Activate(ctx context.Context, activationCode, machineCode string, install ...string) (*Result, error) {
	code := strings.TrimSpace(activationCode)
	if code == "" {
		return nil, fmt.Errorf("激活码不能为空")
	}
	installPub, installID := "", ""
	if len(install) > 0 {
		installPub = install[0]
	}
	if len(install) > 1 {
		installID = strings.TrimSpace(install[1])
	}
	hash := hashCode(code)

	var rec IssuedLicense
	if err := s.db.Where("activation_code_hash = ?", hash).First(&rec).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, fmt.Errorf("激活码无效")
		}
		return nil, fmt.Errorf("查询激活码失败: %w", err)
	}

	if rec.Revoked {
		return nil, fmt.Errorf("该授权已被吊销")
	}
	if time.Now().UTC().After(rec.ExpiresAt.AddDate(0, 0, rec.GraceDays)) {
		return nil, fmt.Errorf("该授权已过期")
	}

	// 绑定机器码的授权必须机器一致；未绑定则不校验。
	if strings.TrimSpace(rec.MachineCode) != "" &&
		strings.TrimSpace(machineCode) != rec.MachineCode {
		return nil, fmt.Errorf("机器码不匹配")
	}

	// 激活码一次性：首次绑定机器；之后仅允许同一机器重复下载。
	machineCode = strings.TrimSpace(machineCode)
	if rec.ActivationUsedAt != nil {
		if rec.ActivationUsedMachine != "" && rec.ActivationUsedMachine != machineCode {
			return nil, fmt.Errorf("激活码已使用（已绑定其他机器 %s）",
				truncate(rec.ActivationUsedMachine, 12))
		}
	} else {
		now := time.Now().UTC()
		rec.ActivationUsedAt = &now
		rec.ActivationUsedMachine = machineCode
	}
	rec.ActivationCount++
	if rec.LicenseID == "" {
		rec.LicenseID = uuid.Must(uuid.NewV7()).String()
	}
	if rec.Nonce == "" {
		rec.Nonce = generateNonce()
	}
	if rec.Sequence < 1 {
		rec.Sequence = 1
	}
	if installPub != "" {
		rec.InstallPub = installPub
		if installID != "" {
			rec.InstallID = installID
		}
		if s.sealingEnabled() {
			rec.FormatVersion = 3
		}
	}
	if strings.TrimSpace(rec.InstallPub) == "" {
		rec.FormatVersion = lic.FormatVersionV2
	}

	content, sigHex, err := s.signRecord(ctx, &rec)
	if err != nil {
		return nil, err
	}
	rec.LastSignature = sigHex
	rec.EnvelopeText = string(content)
	_ = s.db.Save(&rec).Error

	s.audit("activate", rec.LicenseKey, "", "machine="+machineCode, true)

	return &Result{
		LicenseKey:  rec.LicenseKey,
		Format:      formatOfContent(content),
		Content:     content,
		ContentText: string(content),
		Record:      &rec,
	}, nil
}

// ---------------------------------------------------------------------------
// 内部
// ---------------------------------------------------------------------------

func (s *Service) mustLoad(licenseKey string) (*IssuedLicense, error) {
	var rec IssuedLicense
	if err := s.db.Where("license_key = ?", strings.TrimSpace(licenseKey)).First(&rec).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, fmt.Errorf("License 不存在: %s", licenseKey)
		}
		return nil, fmt.Errorf("查询 License 失败: %w", err)
	}
	return &rec, nil
}

func (s *Service) resignAndSave(ctx context.Context, rec *IssuedLicense, action, operator string) (*Result, error) {
	if rec.Revoked {
		return nil, fmt.Errorf("License 已吊销，不能重新签发")
	}
	if rec.LicenseID == "" {
		rec.LicenseID = uuid.Must(uuid.NewV7()).String()
	}
	// 每次续期/换绑/调配额都换新 nonce，旧文件不能重放到新状态。
	rec.Nonce = generateNonce()
	if rec.Sequence < 1 {
		rec.Sequence = 1
	} else {
		rec.Sequence++
	}
	if s.sealingEnabled() && strings.TrimSpace(rec.InstallPub) != "" {
		rec.FormatVersion = 3
	} else if rec.FormatVersion == 3 && strings.TrimSpace(rec.InstallPub) == "" {
		rec.FormatVersion = lic.FormatVersionV2
	}
	content, sigHex, err := s.signRecord(ctx, rec)
	if err != nil {
		s.audit(action, rec.LicenseKey, operator, err.Error(), false)
		return nil, err
	}
	rec.LastSignature = sigHex
	rec.EnvelopeText = string(content)
	rec.UpdatedAt = time.Now().UTC()
	if err := s.db.Save(rec).Error; err != nil {
		s.audit(action, rec.LicenseKey, operator, err.Error(), false)
		return nil, fmt.Errorf("保存失败: %w", err)
	}
	s.audit(action, rec.LicenseKey, operator, "resigned", true)
	return &Result{
		LicenseKey:  rec.LicenseKey,
		Format:      formatOfContent(content),
		Content:     content,
		ContentText: string(content),
		Record:      rec,
	}, nil
}

// signRecord 由存根构造 payload、canonical 化、调 license_core 签名，返回 .lic 内容。
//
// ★ 关键：文档里的 payload 直接内嵌 canonical 字符串。
//
// 产品侧存在两种验签路径：
//   - internal/modules/license 会解析 payload 后**重算** canonical；
//   - pkg/licenseclient 直接对 payload **原始字节**验签。
//
// 只有让"文档内 payload 字节 == canonical 字节"时，两条路径才会得出同一个结果。
// 否则会出现"某种客户端能验过、另一种验不过"的诡异问题。
func (s *Service) signRecord(ctx context.Context, rec *IssuedLicense) ([]byte, string, error) {
	if s.sealingEnabled() && strings.TrimSpace(rec.InstallPub) != "" {
		return s.signSealedRecord(ctx, rec)
	}

	payload := &lic.PayloadV2{
		LicenseKey:        rec.LicenseKey,
		LicenseType:       rec.LicenseType,
		Customer:          rec.Customer,
		MachineCode:       rec.MachineCode,
		MachineFPVersion:  rec.MachineFPVersion,
		IssuedAt:          rec.IssuedAt,
		NotBefore:         rec.NotBefore,
		ExpiresAt:         rec.ExpiresAt,
		GraceDays:         rec.GraceDays,
		MaxServices:       rec.MaxServices,
		ServiceQuotas:     lic.ServiceQuotas(rec.ServiceQuotas),
		MaxUsers:          rec.MaxUsers,
		AuthorizedModules: []string(rec.Modules),
		Features:          lic.FeatureFlags(rec.Features),
		Limits:            map[string]int(rec.Limits),
		Issuer:            rec.Issuer,
		LicenseID:         rec.LicenseID,
		Nonce:             rec.Nonce,
		Sequence:          int(rec.Sequence),
	}

	canonical, err := payload.CanonicalString()
	if err != nil {
		return nil, "", fmt.Errorf("规范化 payload 失败: %w", err)
	}

	sig, err := s.signer.Sign(ctx, []byte(canonical))
	if err != nil {
		return nil, "", err
	}
	sigHex := hex.EncodeToString(sig)

	doc, err := lic.BuildSingleLineLicense(payload, sigHex)
	if err != nil {
		return nil, "", fmt.Errorf("生成单行 License 失败: %w", err)
	}

	// verifyProduced 对产物做自校验（签发后立即自验一遍）。
	// 签发服务如果签出一份"自己都验不过"的文件，比不签更糟。
	if err := verifyProduced(doc); err != nil {
		return nil, "", fmt.Errorf("签发结果自校验失败: %w", err)
	}

	return []byte(doc), sigHex, nil
}

// signSealedRecord 生成 PLIC1 密封授权。
func (s *Service) signSealedRecord(ctx context.Context, rec *IssuedLicense) ([]byte, string, error) {
	payload := map[string]any{
		"license_key":        rec.LicenseKey,
		"license_type":       rec.LicenseType,
		"customer":           rec.Customer,
		"machine_code":       rec.MachineCode,
		"machine_fp_version": rec.MachineFPVersion,
		"install_id":         rec.InstallID,
		"issued_at":          rec.IssuedAt.UTC().Format(time.RFC3339),
		"not_before":         rec.NotBefore.UTC().Format(time.RFC3339),
		"expires_at":         rec.ExpiresAt.UTC().Format(time.RFC3339),
		"grace_days":         rec.GraceDays,
		"max_services":       rec.MaxServices,
		"service_quotas":     map[string]int(rec.ServiceQuotas),
		"max_users":          rec.MaxUsers,
		"authorized_modules": []string(rec.Modules),
		"features":           map[string]bool(rec.Features),
		"limits":             map[string]int(rec.Limits),
		"issuer":             rec.Issuer,
		"license_id":         rec.LicenseID,
		"nonce":              rec.Nonce,
		"sequence":           rec.Sequence,
	}
	cc := licensecodec.NewCoreCrypto(s.sealBin, s.sealKey, "", "")
	text, err := licensecodec.SealLicense(ctx, cc, payload,
		s.signKid, s.encKid, []byte(rec.InstallPub),
		rec.LicenseID, rec.Nonce,
		rec.IssuedAt.UTC().Format(time.RFC3339),
		rec.ExpiresAt.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, "", fmt.Errorf("密封签发失败: %w", err)
	}
	if err := verifySealedProduced(text); err != nil {
		return nil, "", fmt.Errorf("密封签发自校验失败: %w", err)
	}
	sum := sha256.Sum256([]byte(text))
	return []byte(text), hex.EncodeToString(sum[:]), nil
}

func verifySealedProduced(text string) error {
	magic, blob, err := licensecodec.Dearmor(text)
	if err != nil {
		return err
	}
	if magic != licensecodec.MagicLicense {
		return fmt.Errorf("产物不是授权文件")
	}
	if _, err := licensecodec.ParseEnvelope(blob); err != nil {
		return err
	}
	return nil
}

func (s *Service) audit(action, licenseKey, operator, detail string, success bool) {
	evt := &AuditEvent{
		Action:     action,
		LicenseKey: truncate(licenseKey, 255),
		Operator:   truncate(operator, 100),
		Detail:     truncate(detail, 4000),
		Success:    success,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.db.Create(evt).Error; err != nil {
		// 审计写失败不能影响主流程，但要让运维能看到。
		fmt.Printf("license_server: 写入审计失败: %v\n", err)
	}
}

// ---------------------------------------------------------------------------
// 辅助
// ---------------------------------------------------------------------------

// maxLicenseTerm 单个离线授权文件的最大有效期（自生效/签发起 3 年）。
const maxLicenseTerm = 3

// maxExpiryFor 返回 base 起 3 年的最晚到期时间。
func maxExpiryFor(base time.Time) time.Time {
	return base.UTC().AddDate(maxLicenseTerm, 0, 0)
}

func validateIssueRequest(req *IssueRequest) error {
	if !containsStr(allowedTypes, req.LicenseType) {
		return fmt.Errorf("license_type 不支持: %s（允许 %v）", req.LicenseType, allowedTypes)
	}
	if req.ExpiresAt.IsZero() {
		return fmt.Errorf("expires_at 必填")
	}
	notBefore := time.Now().UTC()
	if req.NotBefore != nil {
		notBefore = req.NotBefore.UTC()
	}
	if !req.ExpiresAt.UTC().After(notBefore) {
		return fmt.Errorf("expires_at 必须晚于生效时间")
	}
	base := notBefore
	if now := time.Now().UTC(); now.After(base) {
		base = now
	}
	if limit := maxExpiryFor(base); req.ExpiresAt.UTC().After(limit) {
		return fmt.Errorf("单份离线授权有效期不能超过 3 年（最晚 %s）", limit.Format(time.RFC3339))
	}
	if req.GraceDays < 0 || req.GraceDays > 365 {
		return fmt.Errorf("grace_days 必须在 0-365 之间")
	}
	if req.MaxServices < 0 {
		return fmt.Errorf("max_services 不能为负数")
	}
	if req.MaxUsers < 0 {
		return fmt.Errorf("max_users 不能为负数")
	}
	for name, q := range req.ServiceQuotas {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("service_quotas 存在空服务名")
		}
		if q < 0 {
			return fmt.Errorf("服务 %s 配额不能为负数", name)
		}
	}
	if req.MaxServices > 0 && len(req.ServiceQuotas) > req.MaxServices {
		return fmt.Errorf("max_services(%d) 少于已配置配额的服务数(%d)",
			req.MaxServices, len(req.ServiceQuotas))
	}
	return nil
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// generateLicenseKey 生成形如 LIC-20261129-<32 hex> 的授权标识。
// 16 字节随机（128 bit），避免 32 bit 规模下的碰撞与枚举。
func generateLicenseKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("LIC-%s-%s",
		time.Now().UTC().Format("20060102"),
		strings.ToUpper(hex.EncodeToString(b)))
}

// generateNonce 生成 128 bit 随机 nonce。
func generateNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// generateActivationCode 生成激活码，返回 (明文, 摘要)。
//
// 明文只在签发响应里出现一次；库里只留摘要。
func generateActivationCode() (string, string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	code := strings.ToUpper(hex.EncodeToString(b))
	return code, hashCode(code), nil
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:])
}

// verifyProduced 用产品侧同款解析逻辑自校验。
//
// 这里只复用 canonical 重算路径（不依赖公钥）；
// 真正的签名验证由签发自测与产品侧测试覆盖。
func verifyProduced(doc string) error {
	// 单行格式自检：解析回 payload，再重算 canonical，必须逐字节一致。
	payload, canonical, _, err := lic.ParseSingleLineLicense(doc)
	if err != nil {
		return fmt.Errorf("产物不是合法的单行 License: %w", err)
	}
	recomputed, err := payload.CanonicalString()
	if err != nil {
		return err
	}
	if recomputed != canonical {
		return fmt.Errorf("产物 canonical 重算不一致，会导致客户端验签失败")
	}
	return nil
}

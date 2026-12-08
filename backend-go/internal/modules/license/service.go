package license

import (
	"backend-go/internal/config"
	"backend-go/internal/exception"
	"backend-go/internal/models"
	"backend-go/internal/modules/auth"
	"errors"
	"fmt"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"strings"
	"sync"
	"time"
)

// Service License 管理服务。
type Service struct {
	db    *gorm.DB
	cfg   *config.Config
	clock Clock

	verifyMu    sync.Mutex
	verifyCache map[string]verifyCacheEntry
}

type verifyCacheEntry struct {
	at  time.Time
	err error
}

// NewService 创建 License 管理服务。
func NewService(db *gorm.DB, cfg *config.Config) *Service {
	svc := &Service{
		db:          db,
		cfg:         cfg,
		clock:       NewSystemClock(NewMultiClockStore(NewDBClockStore(db)), DefaultClockTolerances()),
		verifyCache: map[string]verifyCacheEntry{},
	}
	if cfg != nil && strings.TrimSpace(cfg.LicenseClockFile) != "" {
		stores := []ClockStore{
			NewDBClockStore(db),
			NewFileClockStore(cfg.LicenseClockFile),
			NewFileClockStore(cfg.LicenseClockFile + ".state"),
		}
		svc.clock = NewSystemClock(NewMultiClockStore(stores...), DefaultClockTolerances())
	}
	if sc, ok := svc.clock.(*SystemClock); ok {
		sc.SetFloorProvider(svc.licenseFloor)
	}
	return svc
}

// licenseFloor 返回当前 active License 的生效时间地板。
//
// 只做最小查询，不调用 loadActiveLicense，避免与时钟初始化递归。
func (s *Service) licenseFloor() time.Time {
	if s == nil || s.db == nil {
		return time.Time{}
	}
	var lic models.License
	if err := s.db.Where("is_active = ?", 1).
		Order("expires_at DESC").Limit(1).First(&lic).Error; err != nil {
		return time.Time{}
	}
	// 地板只取签发时间，不能用未来的 not_before，否则会把 pending 变成 active。
	if !lic.IssuedAt.IsZero() {
		return lic.IssuedAt
	}
	return lic.EffectiveNotBefore()
}

// SetClock 注入自定义时钟（测试用）。
func (s *Service) SetClock(c Clock) {
	if c != nil {
		s.clock = c
	}
}

// now 返回授权时钟读数。业务代码不得直接使用 time.Now() 判定有效期。
func (s *Service) now() ClockReading {
	if s.clock == nil {
		now := time.Now().UTC()
		return ClockReading{Now: now, Source: ClockSourceWall, Watermark: now}
	}
	return s.clock.Now()
}

// ---------------------------------------------------------------------------
// 内部工具
// ---------------------------------------------------------------------------
// ptr 泛型辅助函数，返回 v 的指针（Go-P3-03）。
func ptr[T any](v T) *T {
	return &v
}

// normalizeAuthorizedModules 保证 nil slice 归一化为空数组（Go-P1-01）。
//
// 与 Python 版的 `list(license_obj.authorized_modules or [])` 行为一致：
//   - DB 存储 NULL 时，models.StringArray 为 nil，直接序列化为 JSON null；
//   - 归一化后统一返回 []string{}，序列化为 JSON []。
//
// 该函数是 v1.1 修复 P1-01 的核心，必须同时在
// serializeLicenseForImport 与 GetLicenseStatus 中调用。
func normalizeAuthorizedModules(a models.StringArray) []string {
	if a == nil {
		return []string{}
	}
	return []string(a)
}

// parseISODateTime 解析 ISO 8601 字符串为 UTC 时间。
func parseISODateTime(value interface{}, field string) (time.Time, error) {
	s, ok := value.(string)
	if !ok || s == "" {
		return time.Time{}, exception.New(
			exception.CodeLicenseInvalidFile,
			fmt.Sprintf("License 字段 %s 必须为时间字符串", field),
			400, nil,
		)
	}
	// 规范化：Z 后缀 → +00:00
	normalized := s
	if strings.HasSuffix(normalized, "Z") {
		normalized = strings.TrimSuffix(normalized, "Z") + "+00:00"
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05.000000",
		"2006-01-02 15:04:05.000000",
		"2006-01-02T15:04:05.000",
		"2006-01-02 15:04:05.000",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, normalized); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, exception.New(
		exception.CodeLicenseInvalidFile,
		fmt.Sprintf("License 字段 %s 时间格式无效：%s", field, s),
		400, nil,
	)
}

// loadActiveLicense 查询当前生效的 License（is_active=1，取 expires_at 最新一条）。
//
// 如果记录了授权原文，会在本地重新验签；验签失败视为无效（fail-closed），
// 防止攻击者直接改 DB 字段扩权。
func (s *Service) loadActiveLicense() (*models.License, error) {
	var licenseObj models.License
	err := s.db.
		Where("is_active = ?", 1).
		Order("expires_at DESC").
		Limit(1).
		First(&licenseObj).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(licenseObj.EnvelopeText) != "" {
		if err := s.verifyCached(&licenseObj); err != nil {
			log.Error().Err(err).
				Str("license_key", licenseObj.LicenseKey).
				Msg("授权原文重新验签失败，已按无效处理")
			licenseObj.IsActive = 0
		}
	}
	return &licenseObj, nil
}

// verifyCached 对同一份授权原文做 5 分钟缓存，避免每个请求都起子进程。
func (s *Service) verifyCached(lic *models.License) error {
	key := lic.FileSHA256
	if key == "" {
		key = sha256HexBytes([]byte(lic.EnvelopeText))
	}
	s.verifyMu.Lock()
	if e, ok := s.verifyCache[key]; ok && time.Since(e.at) < 5*time.Minute {
		s.verifyMu.Unlock()
		return e.err
	}
	s.verifyMu.Unlock()

	_, err := s.verifyStoredLicense(lic)

	s.verifyMu.Lock()
	s.verifyCache[key] = verifyCacheEntry{at: time.Now(), err: err}
	// 防止缓存无限增长（正常只有 1~2 份授权）。
	if len(s.verifyCache) > 32 {
		s.verifyCache = map[string]verifyCacheEntry{key: {at: time.Now(), err: err}}
	}
	s.verifyMu.Unlock()
	return err
}

// countCurrentUsers 统计当前用户数。
//
// 与 Python 版对齐：统计全部用户（含禁用），与产品对"用户数"的定义一致。
func (s *Service) countCurrentUsers() (int64, error) {
	var count int64
	if err := s.db.Model(&models.User{}).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// isUniqueConstraintError 判断错误是否为唯一约束冲突。
func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, ActiveLicenseUniqueIndex)
}

// containsString 判断切片中是否包含目标字符串。
func containsString(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}

// validateMaxUsers 校验 max_users 字段。
//
// 与 Python 版对齐：
//   - nil 或字段缺失 → 返回 (nil, nil)；
//   - bool 类型显式拒绝；
//   - 正整数 → 返回指针；
//   - 其他 → 50001。
func validateMaxUsers(payload map[string]interface{}) (*int, error) {
	v, ok := payload["max_users"]
	if !ok || v == nil {
		return nil, nil
	}
	switch val := v.(type) {
	case bool:
		return nil, exception.New(
			exception.CodeLicenseInvalidFile,
			"License 字段 max_users 必须为正整数或 null",
			400, nil,
		)
	case float64:
		intVal := int(val)
		if float64(intVal) != val || intVal <= 0 {
			return nil, exception.New(
				exception.CodeLicenseInvalidFile,
				"License 字段 max_users 必须为正整数或 null",
				400, nil,
			)
		}
		return &intVal, nil
	case int:
		if val <= 0 {
			return nil, exception.New(
				exception.CodeLicenseInvalidFile,
				"License 字段 max_users 必须为正整数或 null",
				400, nil,
			)
		}
		return &val, nil
	case int64:
		if val <= 0 {
			return nil, exception.New(
				exception.CodeLicenseInvalidFile,
				"License 字段 max_users 必须为正整数或 null",
				400, nil,
			)
		}
		intVal := int(val)
		return &intVal, nil
	default:
		return nil, exception.New(
			exception.CodeLicenseInvalidFile,
			"License 字段 max_users 必须为正整数或 null",
			400, nil,
		)
	}
}

// validateAuthorizedModules 校验 authorized_modules 字段。
func validateAuthorizedModules(payload map[string]interface{}) ([]string, error) {
	v, ok := payload["authorized_modules"]
	if !ok || v == nil {
		return []string{}, nil
	}
	arr, ok := v.([]interface{})
	if !ok {
		return nil, exception.New(
			exception.CodeLicenseInvalidFile,
			"License 字段 authorized_modules 必须为数组",
			400, nil,
		)
	}
	result := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok || s == "" {
			return nil, exception.New(
				exception.CodeLicenseInvalidFile,
				"License 字段 authorized_modules 元素必须为非空字符串",
				400, nil,
			)
		}
		result = append(result, s)
	}
	return result, nil
}

// validateFeatureFlags 解析 features 字段。
func validateFeatureFlags(payload map[string]interface{}) (models.BoolMap, error) {
	v, ok := payload["features"]
	if !ok || v == nil {
		return nil, nil
	}
	obj, ok := v.(map[string]interface{})
	if !ok {
		return nil, exception.New(exception.CodeLicenseInvalidFile,
			"License 字段 features 必须为对象", 400, nil)
	}
	out := make(models.BoolMap, len(obj))
	for k, raw := range obj {
		b, ok := raw.(bool)
		if !ok {
			return nil, exception.New(exception.CodeLicenseInvalidFile,
				fmt.Sprintf("License 字段 features.%s 必须为布尔值", k), 400, nil)
		}
		out[k] = b
	}
	return out, nil
}

// validateLimits 解析 limits 字段。
func validateLimits(payload map[string]interface{}) (models.IntMap, error) {
	v, ok := payload["limits"]
	if !ok || v == nil {
		return nil, nil
	}
	obj, ok := v.(map[string]interface{})
	if !ok {
		return nil, exception.New(exception.CodeLicenseInvalidFile,
			"License 字段 limits 必须为对象", 400, nil)
	}
	out := make(models.IntMap, len(obj))
	for k, raw := range obj {
		q, ok := asInt(raw)
		if !ok || q < 0 {
			return nil, exception.New(exception.CodeLicenseInvalidFile,
				fmt.Sprintf("License 字段 limits.%s 必须为非负整数", k), 400, nil)
		}
		out[k] = q
	}
	return out, nil
}

// validateMachineCodeField 校验 machine_code 字段类型。
//
// 返回空串表示未绑定机器码。
func validateMachineCodeField(payload map[string]interface{}) string {
	v, ok := payload["machine_code"]
	if !ok || v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

// validateServiceQuotas 解析并校验 service_quotas 字段。
//
// 缺失或 null → 返回 nil（表示未配置服务配额，此时服务类资源不受数量约束）。
// 与 pkg/licenseclient 的语义一致：键存在但值为 0 表示"已禁用该服务"，
// 键不存在表示"从未授权"。
func validateServiceQuotas(payload map[string]interface{}) (models.IntMap, error) {
	v, ok := payload["service_quotas"]
	if !ok || v == nil {
		return nil, nil
	}
	obj, ok := v.(map[string]interface{})
	if !ok {
		return nil, exception.New(
			exception.CodeLicenseInvalidFile,
			"License 字段 service_quotas 必须为对象", 400, nil)
	}
	out := make(models.IntMap, len(obj))
	for name, raw := range obj {
		if strings.TrimSpace(name) == "" {
			return nil, exception.New(
				exception.CodeLicenseInvalidFile,
				"License 字段 service_quotas 存在空服务名", 400, nil)
		}
		q, ok := asInt(raw)
		if !ok || q < 0 {
			return nil, exception.New(
				exception.CodeLicenseInvalidFile,
				fmt.Sprintf("License 字段 service_quotas.%s 必须为非负整数", name), 400, nil)
		}
		out[name] = q
	}
	return out, nil
}

// asInt 兼容 JSON(float64) 与 CBOR(int64) 的整数值。
func asInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		i := int(x)
		if float64(i) == x {
			return i, true
		}
	}
	return 0, false
}

// positiveIntField 读取可选的非负整数字段，缺失返回 0。
func positiveIntField(payload map[string]interface{}, field string) (int, error) {
	v, ok := payload[field]
	if !ok || v == nil {
		return 0, nil
	}
	if q, ok := asInt(v); ok && q >= 0 {
		return q, nil
	}
	return 0, exception.New(
		exception.CodeLicenseInvalidFile,
		fmt.Sprintf("License 字段 %s 必须为非负整数", field), 400, nil)
}

// optionalDateTime 解析可选的时间字段，缺失返回 nil。
func optionalDateTime(payload map[string]interface{}, field string) (*time.Time, error) {
	v, ok := payload[field]
	if !ok || v == nil || v == "" {
		return nil, nil
	}
	t, err := parseISODateTime(v, field)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// serializeLicenseForImport 序列化 License 用于导入响应。
//
// v1.1（Go-P1-01）：AuthorizedModules 使用 normalizeAuthorizedModules 归一化，
// 保证 DB 存储 NULL 时响应为 [] 而非 null。
func serializeLicenseForImport(licenseObj *models.License) *LicenseImportResp {
	return &LicenseImportResp{
		ID:                licenseObj.ID,
		LicenseKey:        licenseObj.LicenseKey,
		LicenseType:       licenseObj.LicenseType,
		ExpiresAt:         formatDateTime(licenseObj.ExpiresAt),
		AuthorizedModules: normalizeAuthorizedModules(licenseObj.AuthorizedModules),
		MaxUsers:          licenseObj.MaxUsers,
		MachineCode:       licenseObj.MachineCode,
	}
}

// ---------------------------------------------------------------------------
// 状态查询
// ---------------------------------------------------------------------------
// GetLicenseStatus 获取当前 License 状态。
//
// 若未导入或已失效（is_active=0），返回 50009。
// 过期 License 仍返回状态，但 is_expired=true / is_valid=false。
//
// v1.1（Go-P1-01）：AuthorizedModules 使用 normalizeAuthorizedModules 归一化。
// v1.1（Go-P3-03）：使用 ptr[T] 泛型辅助函数简化指针构造。
func (s *Service) GetLicenseStatus() (*LicenseStatusOut, error) {
	licenseObj, err := s.loadActiveLicense()
	if err != nil {
		return nil, exception.New(exception.CodeInternalError, "查询 License 失败", 500, nil)
	}
	if licenseObj == nil {
		return nil, exception.New(exception.CodeLicenseNotFound, "License不存在", 404, nil)
	}
	currentUsers, err := s.countCurrentUsers()
	if err != nil {
		return nil, exception.New(exception.CodeInternalError, "统计用户数失败", 500, nil)
	}
	ev := s.evaluateLicense(licenseObj)
	daysRemaining := int(licenseObj.ExpiresAt.Sub(ev.Now).Hours() / 24)
	if daysRemaining < 0 {
		daysRemaining = 0
	}
	isExpired := ev.State == StateExpired
	isExpiringSoon := ev.State == StateExpiringSoon
	isActive := ev.State == StateActive || ev.State == StateExpiringSoon || ev.State == StateGrace
	isValid := isActive && ev.MachineMatched

	status := &LicenseStatusOut{
		IsValid:           isValid,
		State:             string(ev.State),
		LicenseType:       ptr(licenseObj.LicenseType),
		ExpiresAt:         ptr(formatDateTime(licenseObj.ExpiresAt)),
		DaysRemaining:     ptr(daysRemaining),
		MaxUsers:          licenseObj.MaxUsers,
		CurrentUsers:      int(currentUsers),
		ServiceQuotas:     map[string]int(licenseObj.ServiceQuotas),
		Features:          map[string]bool(licenseObj.Features),
		Limits:            map[string]int(licenseObj.Limits),
		AuthorizedModules: normalizeAuthorizedModules(licenseObj.AuthorizedModules),
		IsExpired:         isExpired,
		IsExpiringSoon:    isExpiringSoon,
		IsInGrace:         ev.State == StateGrace,
		MachineMatched:    ev.MachineMatched,
		ClockSource:       ev.Reading.Source,
	}
	if !ev.Reading.Watermark.IsZero() {
		status.ClockWatermark = formatDateTime(ev.Reading.Watermark)
	}
	if ev.Reading.Anomaly != nil {
		status.ClockAnomaly = ev.Reading.Anomaly.Type
	}

	// 机器码仅写入服务端日志，便于排障（与 Python 版一致）
	log.Debug().
		Str("license_key", licenseObj.LicenseKey).
		Str("state", string(ev.State)).
		Str("clock_source", ev.Reading.Source).
		Msg("License 状态查询")
	return status, nil
}

// ---------------------------------------------------------------------------
// License 落库（核心）
// ---------------------------------------------------------------------------
// persistLicense 将已校验的 payload 落库。
//
// 事务顺序（与 Python v1.2 一致）：
//  1. 字段校验；
//  2. 查询 existing；
//  3. existing.is_active==1 → 50004；
//  4. 先 UPDATE 其他 active 为 0；
//  5. 插入新记录 或 更新 existing 为 active；
//  6. commit，捕获唯一约束冲突 → 50004。
//
// 并发保证：部分唯一索引 uq_license_license_active 保证同一时刻最多一条 active。
func (s *Service) persistLicense(
	verified *verifiedLicense,
	operatorID uint,
	operatorName string,
) (*models.License, error) {
	payload := verified.Payload
	// 1. license_type 白名单
	licenseType, _ := payload["license_type"].(string)
	if !containsString(LicenseTypes, licenseType) {
		return nil, exception.New(
			exception.CodeLicenseTypeUnsupported,
			fmt.Sprintf("License 类型不支持：%s", licenseType),
			400, nil,
		)
	}
	// 2. 必需字段
	for _, field := range RequiredPayloadFields {
		v, ok := payload[field]
		if !ok || v == nil || v == "" {
			return nil, exception.New(
				exception.CodeLicenseInvalidFile,
				fmt.Sprintf("License 缺少必需字段：%s", field),
				400, nil,
			)
		}
	}
	// 3. license_key 长度
	licenseKey, _ := payload["license_key"].(string)
	if len(licenseKey) < LicenseKeyMinLen || len(licenseKey) > LicenseKeyMaxLen {
		return nil, exception.New(
			exception.CodeLicenseInvalidFile,
			fmt.Sprintf("License 字段 license_key 长度必须为 %d-%d 位", LicenseKeyMinLen, LicenseKeyMaxLen),
			400, nil,
		)
	}
	// 4. 时间解析与逻辑校验
	issuedAt, err := parseISODateTime(payload["issued_at"], "issued_at")
	if err != nil {
		return nil, err
	}
	expiresAt, err := parseISODateTime(payload["expires_at"], "expires_at")
	if err != nil {
		return nil, err
	}
	if !issuedAt.Before(expiresAt) {
		return nil, exception.New(
			exception.CodeLicenseInvalidFile,
			"License 字段 issued_at 必须早于 expires_at",
			400, nil,
		)
	}
	now := s.now().Now
	if !expiresAt.After(now) {
		return nil, exception.New(exception.CodeLicenseExpired, "License 已过期", 400, nil)
	}
	// 5. machine_code 校验（按 machine_fp_version 选择算法）
	fpVersion, err := positiveIntField(payload, "machine_fp_version")
	if err != nil {
		return nil, err
	}
	if fpVersion <= 0 {
		fpVersion = 1
	}
	currentMachineCode := GetMachineCodeForVersion(fpVersion)
	boundMachine := validateMachineCodeField(payload)
	if boundMachine != "" && boundMachine != currentMachineCode {
		return nil, exception.New(
			exception.CodeLicenseMachineMismatch,
			fmt.Sprintf("License 绑定机器码不匹配（license=%s, current=%s）", boundMachine, currentMachineCode),
			400, nil,
		)
	}
	// 6. max_users 校验
	maxUsers, err := validateMaxUsers(payload)
	if err != nil {
		return nil, err
	}
	// 7. authorized_modules 校验
	authorizedModules, err := validateAuthorizedModules(payload)
	if err != nil {
		return nil, err
	}
	features, err := validateFeatureFlags(payload)
	if err != nil {
		return nil, err
	}
	limits, err := validateLimits(payload)
	if err != nil {
		return nil, err
	}

	// 7.1 v2 字段：服务配额 / 生效时间 / 宽限期 / 服务种类上限
	serviceQuotas, err := validateServiceQuotas(payload)
	if err != nil {
		return nil, err
	}
	notBefore, err := optionalDateTime(payload, "not_before")
	if err != nil {
		return nil, err
	}
	graceDays, err := positiveIntField(payload, "grace_days")
	if err != nil {
		return nil, err
	}
	maxServices, err := positiveIntField(payload, "max_services")
	if err != nil {
		return nil, err
	}
	if maxServices > 0 && len(serviceQuotas) > maxServices {
		return nil, exception.New(
			exception.CodeLicenseInvalidFile,
			fmt.Sprintf("License 声明的服务种类上限(%d)少于已列举配额的服务数(%d)",
				maxServices, len(serviceQuotas)), 400, nil)
	}
	// 7.2 防降级：同一 license_id 的 sequence 必须递增。
	sequence, err := positiveIntField(payload, "sequence")
	if err != nil {
		return nil, err
	}
	if verified.LicenseID != "" && sequence > 0 {
		var maxSeq int64
		if err := s.db.Model(&models.License{}).
			Where("license_id = ?", verified.LicenseID).
			Select("COALESCE(MAX(sequence),0)").Scan(&maxSeq).Error; err != nil {
			return nil, exception.New(exception.CodeInternalError, "查询授权序号失败", 500, nil)
		}
		if st := s.loadSequenceState(); st.LicenseID == verified.LicenseID && st.Sequence > maxSeq {
			maxSeq = st.Sequence
		}
		if maxSeq > 0 && int64(sequence) < maxSeq {
			return nil, exception.New(
				exception.CodeLicenseVersionUnsupported,
				fmt.Sprintf("授权文件序号低于本地记录（%d < %d），拒绝降级", sequence, maxSeq),
				400, nil)
		}
	}
	// 不同 license_id：拒绝明显更旧且到期不更晚的文件。
	var activeForDowngrade models.License
	if err := s.db.Where("is_active = ?", 1).First(&activeForDowngrade).Error; err == nil {
		if activeForDowngrade.LicenseID != "" &&
			verified.LicenseID != "" &&
			activeForDowngrade.LicenseID != verified.LicenseID &&
			issuedAt.Before(activeForDowngrade.IssuedAt) &&
			!expiresAt.After(activeForDowngrade.ExpiresAt) {
			return nil, exception.New(
				exception.CodeLicenseVersionUnsupported,
				"授权文件早于当前授权，拒绝降级", 400, nil)
		}
	}
	// 8. 查询 existing
	var existing models.License
	err = s.db.Where("license_key = ?", licenseKey).First(&existing).Error
	existingExists := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, exception.New(exception.CodeInternalError, "查询 License 失败", 500, nil)
	}
	// 9. existing 且 is_active==1：只拒绝“没有更新”的重复导入。
	//
	// 续期/换绑后的新文件 license_key 不变，必须允许替换；
	// sequence 递增或到期时间更晚（且签发时间不更早）视为更新。
	if existingExists && existing.IsActive == 1 {
		sameID := verified.LicenseID != "" && existing.LicenseID == verified.LicenseID
		if sameID && sequence > 0 {
			// 同一 license_id：必须靠 sequence 递增证明是续期/换绑后的新文件。
			if int64(sequence) <= existing.Sequence {
				return nil, exception.New(exception.CodeLicenseAlreadyActive, "License 已激活", 409, nil)
			}
		} else {
			// 旧格式无 sequence：只接受到期更晚且签发不更早的文件。
			newerExpiry := expiresAt.After(existing.ExpiresAt) &&
				!issuedAt.Before(existing.IssuedAt)
			if !newerExpiry {
				return nil, exception.New(exception.CodeLicenseAlreadyActive, "License 已激活", 409, nil)
			}
		}
	}
	// 10-11. 事务：先 UPDATE 其他 active，再插入/更新当前
	var result *models.License
	txErr := s.db.Transaction(func(tx *gorm.DB) error {
		// 10. 先把其他 active 置 0
		if err := tx.Model(&models.License{}).
			Where("is_active = ? AND license_key != ?", 1, licenseKey).
			Updates(map[string]interface{}{
				"is_active":  0,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}
		// 11. 插入或更新
		if existingExists {
			existing.LicenseType = licenseType
			existing.MaxUsers = maxUsers
			existing.AuthorizedModules = models.StringArray(authorizedModules)
			existing.ServiceQuotas = serviceQuotas
			existing.Features = features
			existing.Limits = limits
			existing.NotBefore = notBefore
			existing.GraceDays = graceDays
			existing.MaxServices = maxServices
			existing.MachineFPVersion = fpVersion
			if boundMachine != "" {
				machineCopy := boundMachine
				existing.MachineCode = &machineCopy
			} else {
				existing.MachineCode = nil
			}
			existing.IssuedAt = issuedAt
			existing.ExpiresAt = expiresAt
			existing.IsActive = 1
			existing.ActivatedAt = &now
			existing.UpdatedAt = now
			existing.PayloadJSON = string(verified.PayloadJSON)
			existing.Signature = verified.Signature
			existing.Kid = verified.Kid
			existing.FormatVersion = verified.Format
			existing.FileSHA256 = verified.FileSHA256
			existing.EnvelopeText = string(verified.RawDocument)
			if verified.LicenseID != "" {
				existing.LicenseID = verified.LicenseID
			} else if v, _ := payload["license_id"].(string); strings.TrimSpace(v) != "" {
				existing.LicenseID = v
			} else if existing.LicenseID == "" {
				existing.LicenseID = licenseIDFor(licenseKey, now)
			}
			if verified.Nonce != "" {
				existing.Nonce = verified.Nonce
			} else if existing.Nonce == "" {
				existing.Nonce = newNonce()
			}
			if verified.Sequence > 0 {
				existing.Sequence = verified.Sequence
			}
			if err := tx.Save(&existing).Error; err != nil {
				return err
			}
			result = &existing
			return nil
		}
		licenseID := verified.LicenseID
		if licenseID == "" {
			if v, _ := payload["license_id"].(string); strings.TrimSpace(v) != "" {
				licenseID = v
			} else {
				licenseID = licenseIDFor(licenseKey, now)
			}
		}
		nonce := verified.Nonce
		if nonce == "" {
			nonce = newNonce()
		}
		newLicense := models.License{
			LicenseKey:        licenseKey,
			LicenseType:       licenseType,
			MaxUsers:          maxUsers,
			AuthorizedModules: models.StringArray(authorizedModules),
			ServiceQuotas:     serviceQuotas,
			Features:          features,
			Limits:            limits,
			NotBefore:         notBefore,
			GraceDays:         graceDays,
			MaxServices:       maxServices,
			MachineFPVersion:  fpVersion,
			IssuedAt:          issuedAt,
			ExpiresAt:         expiresAt,
			IsActive:          1,
			ActivatedAt:       &now,
			CreatedAt:         now,
			UpdatedAt:         now,
			LicenseID:         licenseID,
			Nonce:             nonce,
			Sequence:          verified.Sequence,
			PayloadJSON:       string(verified.PayloadJSON),
			Signature:         verified.Signature,
			Kid:               verified.Kid,
			FormatVersion:     verified.Format,
			FileSHA256:        verified.FileSHA256,
			EnvelopeText:      string(verified.RawDocument),
		}
		if boundMachine != "" {
			machineCopy := boundMachine
			newLicense.MachineCode = &machineCopy
		}
		if err := tx.Create(&newLicense).Error; err != nil {
			return err
		}
		result = &newLicense
		return nil
	})
	if txErr != nil {
		if isUniqueConstraintError(txErr) {
			return nil, exception.New(exception.CodeLicenseAlreadyActive, "License 已激活", 409, nil)
		}
		var pe *exception.PlatformError
		if errors.As(txErr, &pe) {
			return nil, pe
		}
		return nil, exception.New(
			exception.CodeInternalError,
			fmt.Sprintf("License 保存失败：%v", txErr),
			500, nil,
		)
	}
	if result != nil {
		if err := s.SyncQuotaUsage(result); err != nil {
			log.Warn().Err(err).Msg("同步配额计数器失败")
		}
		s.saveSequenceState(result.LicenseID, result.Sequence)
	}
	// 审计日志
	if operatorID != 0 {
		auth.LogAuthEvent(
			"license_import",
			&operatorID, operatorName, "success", nil, "", "",
			fmt.Sprintf(
				"导入 License %s（type=%s, modules=%d, expires=%s）",
				licenseKey, licenseType, len(authorizedModules),
				expiresAt.Format(time.RFC3339),
			),
		)
	}
	log.Info().
		Str("license_key", licenseKey).
		Str("license_type", licenseType).
		Time("expires_at", expiresAt).
		Msg("License 导入成功")
	return result, nil
}

// ---------------------------------------------------------------------------
// 导入
// ---------------------------------------------------------------------------
// ImportLicense 导入 License 文件（离线唯一入口）。
func (s *Service) ImportLicense(
	fileContent []byte,
	operatorID uint,
	operatorName string,
) (*models.License, error) {
	if len(fileContent) == 0 {
		return nil, exception.New(
			exception.CodeLicenseInvalidFile,
			"必须提供 license_file 或 license_text",
			400, nil,
		)
	}
	// v1(HMAC) 与 v2(SM2)/v3 密封都支持，具体分派见 v2_import.go。
	lic, err := s.importContent(fileContent, operatorID, operatorName)
	if err != nil {
		return nil, err
	}
	return lic, nil
}

// ---------------------------------------------------------------------------
// 模块授权
// ---------------------------------------------------------------------------
// GetModuleAuthorization 获取所有已安装模块的授权状态。
func (s *Service) GetModuleAuthorization() ([]*ModuleAuthorizationOut, error) {
	licenseObj, err := s.loadActiveLicense()
	if err != nil {
		return nil, exception.New(exception.CodeInternalError, "查询 License 失败", 500, nil)
	}
	authorizedModules := map[string]struct{}{}
	var expiresAt *time.Time
	usable := false
	if licenseObj != nil {
		for _, m := range licenseObj.AuthorizedModules {
			authorizedModules[m] = struct{}{}
		}
		expiresAt = &licenseObj.ExpiresAt
		ev := s.evaluateLicense(licenseObj)
		usable = ev.State == StateActive || ev.State == StateExpiringSoon || ev.State == StateGrace
	}
	var modules []models.Module
	if err := s.db.Order("id ASC").Find(&modules).Error; err != nil {
		return nil, exception.New(exception.CodeInternalError, "查询模块失败", 500, nil)
	}
	result := make([]*ModuleAuthorizationOut, 0, len(modules))
	for _, m := range modules {
		_, isAuth := authorizedModules[m.ID]
		_, isCore := CoreModulesBypass[m.ID]
		isAuthorized := isCore || (isAuth && usable)
		var expiresAtStr *string
		if expiresAt != nil && isAuthorized {
			s := formatDateTime(*expiresAt)
			expiresAtStr = &s
		}
		result = append(result, &ModuleAuthorizationOut{
			ModuleID:     m.ID,
			ModuleName:   m.Name,
			IsAuthorized: isAuthorized,
			ExpiresAt:    expiresAtStr,
		})
	}
	return result, nil
}

// CheckModuleAuthorized 校验模块是否已授权。
//
// 核心模块直接放行；业务模块需查 active license 是否包含该 module_id。
func (s *Service) CheckModuleAuthorized(moduleID string) error {
	if _, ok := CoreModulesBypass[moduleID]; ok {
		return nil
	}
	licenseObj, err := s.loadActiveLicense()
	if err != nil {
		return exception.New(exception.CodeInternalError, "查询 License 失败", 500, nil)
	}
	ev := s.evaluateLicense(licenseObj)
	if err := ev.availabilityError(); err != nil {
		return err
	}
	for _, m := range licenseObj.AuthorizedModules {
		if m == moduleID {
			return nil
		}
	}
	return exception.New(
		exception.CodeLicenseModuleNotAuth,
		fmt.Sprintf("模块未授权：%s", moduleID),
		403, nil,
	)
}

// ---------------------------------------------------------------------------
// 用户配额
// ---------------------------------------------------------------------------
// CheckUserQuota 校验当前用户数是否超过 License 限制。
//
// 与 Python 版对齐：统计全部用户（含禁用）。
func (s *Service) CheckUserQuota() error {
	licenseObj, err := s.loadActiveLicense()
	if err != nil {
		return exception.New(exception.CodeInternalError, "查询 License 失败", 500, nil)
	}
	ev := s.evaluateLicense(licenseObj)
	if err := ev.availabilityError(); err != nil {
		return err
	}
	if licenseObj.MaxUsers == nil {
		return nil
	}
	currentUsers, err := s.countCurrentUsers()
	if err != nil {
		return exception.New(exception.CodeInternalError, "统计用户数失败", 500, nil)
	}
	if int(currentUsers) >= *licenseObj.MaxUsers {
		return exception.New(
			exception.CodeLicenseUserQuotaExceed,
			fmt.Sprintf("用户数超限：当前 %d，License 上限 %d", currentUsers, *licenseObj.MaxUsers),
			400, nil,
		)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 启动校验
// ---------------------------------------------------------------------------
// VerifyLicenseOnStartup 启动时校验 License 状态。
//
// 不阻断启动（允许运维通过 API 导入/更新 License）。
// 返回状态字典，供调用方记录日志或决定是否阻断。
func (s *Service) VerifyLicenseOnStartup() map[string]interface{} {
	if clock := s.GetClockState(); clock.Anomaly != nil {
		log.Warn().
			Str("anomaly", clock.Anomaly.Type).
			Time("system_time", clock.Anomaly.SystemTime).
			Time("watermark", clock.Anomaly.Watermark).
			Msg("启动校验：检测到系统时间异常")
	}
	status, err := s.GetLicenseStatus()
	if err != nil {
		var pe *exception.PlatformError
		if errors.As(err, &pe) && pe.Code == exception.CodeLicenseNotFound {
			log.Warn().Msg("启动校验：未导入 License（code=50009）")
			return map[string]interface{}{
				"ok": false, "code": pe.Code, "message": pe.Message,
			}
		}
		log.Error().Err(err).Msg("启动校验失败")
		return map[string]interface{}{
			"ok": false, "code": 90000, "message": err.Error(),
		}
	}
	if lic, lerr := s.loadActiveLicense(); lerr == nil && lic != nil {
		if qerr := s.SyncQuotaUsage(lic); qerr != nil {
			log.Warn().Err(qerr).Msg("启动校验：同步配额计数器失败")
		}
	}
	if status.IsExpired {
		log.Error().
			Interface("expires_at", status.ExpiresAt).
			Msg("启动校验：License 已过期")
	} else if !status.IsValid {
		log.Error().Msg("启动校验：License 无效（machine_code 不匹配或 is_active=0）")
	} else if status.IsExpiringSoon {
		log.Warn().
			Interface("days_remaining", status.DaysRemaining).
			Msg("启动校验：License 即将过期")
	} else {
		log.Info().
			Interface("license_type", status.LicenseType).
			Interface("days_remaining", status.DaysRemaining).
			Msg("启动校验：License 有效")
	}
	return map[string]interface{}{"ok": true, "status": status}
}

// SerializeLicenseForImport 对外暴露序列化辅助（供 handler 使用）。
func SerializeLicenseForImport(licenseObj *models.License) *LicenseImportResp {
	return serializeLicenseForImport(licenseObj)
}

// GetClockState 返回授权时钟诊断信息（脱敏，不含密钥/路径）。
func (s *Service) GetClockState() ClockStateView {
	if s.clock == nil {
		now := time.Now().UTC()
		return ClockStateView{EffectiveNow: now, Source: ClockSourceWall, Watermark: now, SystemTime: now}
	}
	return s.clock.State()
}

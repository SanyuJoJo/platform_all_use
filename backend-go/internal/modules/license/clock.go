package license

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"backend-go/internal/models"
)

// 授权时钟的时间来源。业务代码只能通过 Clock.Now() 取时间，
// 禁止直接使用 time.Now() 做有效期判断。
const (
	ClockSourceServer    = "server"
	ClockSourceNTP       = "ntp"
	ClockSourceNTS       = "nts"
	ClockSourceMonotonic = "monotonic"
	ClockSourceWatermark = "watermark"
	ClockSourceWall      = "wall"
)

// 时间异常类型。
const (
	AnomalyRollback          = "rollback"
	AnomalyForward           = "forward"
	AnomalyForwardUnverified = "forward_unverified"
	AnomalyWatermarkMissing  = "watermark_missing"
	AnomalyWatermarkMismatch = "watermark_mismatch"
	AnomalyWatermarkConflict = "watermark_conflict"
	AnomalyBootRegression    = "boot_regression"
)

// ClockTolerances 时间判定容差。
type ClockTolerances struct {
	BackTolerance    time.Duration
	ForwardTolerance time.Duration
	// PersistInterval 水位落盘最小间隔。
	PersistInterval time.Duration
	// PersistDelta 水位前进超过该值时强制落盘。
	PersistDelta time.Duration
	// MaxForwardJump 跨重启超大前跳告警阈值。
	MaxForwardJump time.Duration
}

// DefaultClockTolerances 默认容差：NTP 抖动 5 分钟、同启动前跳 10 分钟。
func DefaultClockTolerances() ClockTolerances {
	return ClockTolerances{
		BackTolerance:    5 * time.Minute,
		ForwardTolerance: 10 * time.Minute,
		PersistInterval:  60 * time.Second,
		PersistDelta:     5 * time.Minute,
		MaxForwardJump:   400 * 24 * time.Hour,
	}
}

// ClockAnomaly 一次时间异常。
type ClockAnomaly struct {
	Type       string    `json:"type"`
	DetectedAt time.Time `json:"detected_at"`
	SystemTime time.Time `json:"system_time"`
	Watermark  time.Time `json:"watermark"`
	Effective  time.Time `json:"effective"`
	Delta      int64     `json:"delta_seconds"`
	Detail     string    `json:"detail,omitempty"`
}

// ClockReading 一次时间读取结果。
type ClockReading struct {
	Now       time.Time
	Source    string
	Watermark time.Time
	Anomaly   *ClockAnomaly
}

// ClockStateView 诊断快照。
type ClockStateView struct {
	EffectiveNow time.Time     `json:"effective_now"`
	Source       string        `json:"source"`
	Watermark    time.Time     `json:"watermark"`
	SystemTime   time.Time     `json:"system_time"`
	BootID       string        `json:"boot_id"`
	Anomaly      *ClockAnomaly `json:"anomaly,omitempty"`
}

// Clock 授权时钟。
type Clock interface {
	Now() ClockReading
	State() ClockStateView
}

// TrustedTimeApplier 可选：接受签名时间令牌/可信 NTP 的校准。
type TrustedTimeApplier interface {
	ApplyTrusted(t time.Time) *ClockAnomaly
}

// FakeClock 测试用可控时钟；禁止在授权测试里使用 time.Sleep。
type FakeClock struct {
	mu        sync.Mutex
	wall      time.Time
	mono      time.Time
	bootID    string
	watermark time.Time
	anomaly   *ClockAnomaly
}

// NewFakeClock 构造固定时钟。
func NewFakeClock(now time.Time) *FakeClock {
	now = now.UTC()
	return &FakeClock{
		wall: now, mono: now, bootID: "fake-boot", watermark: now,
	}
}

// Now 实现 Clock。
func (c *FakeClock) Now() ClockReading {
	c.mu.Lock()
	defer c.mu.Unlock()
	effective := c.wall
	anomaly := c.anomaly
	if c.wall.Before(c.watermark) {
		effective = c.watermark
		anomaly = &ClockAnomaly{
			Type: AnomalyRollback, DetectedAt: c.wall,
			SystemTime: c.wall, Watermark: c.watermark, Effective: effective,
			Delta: int64(c.wall.Sub(c.watermark).Seconds()),
		}
	} else if effective.After(c.watermark) {
		c.watermark = effective
	}
	return ClockReading{
		Now: effective, Source: ClockSourceWatermark, Watermark: c.watermark,
		Anomaly: anomaly,
	}
}

// State 实现 Clock。
func (c *FakeClock) State() ClockStateView {
	c.mu.Lock()
	defer c.mu.Unlock()
	effective := c.wall
	if effective.Before(c.watermark) {
		effective = c.watermark
	}
	return ClockStateView{
		EffectiveNow: effective, Source: ClockSourceWatermark, Watermark: c.watermark,
		SystemTime: c.wall, BootID: c.bootID, Anomaly: c.anomaly,
	}
}

// SetWall 直接设置墙钟（模拟回拨/前跳）。
func (c *FakeClock) SetWall(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = t.UTC()
}

// Advance 单调前进（模拟时间正常流逝）。
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = c.wall.Add(d)
	c.mono = c.mono.Add(d)
	if c.anomaly == nil && c.wall.After(c.watermark) {
		c.watermark = c.wall
	}
}

// Reboot 模拟重启：单调时钟清零，墙钟由调用方设置。
func (c *FakeClock) Reboot(bootID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bootID = bootID
}

// SetWatermark 设置历史水位。
func (c *FakeClock) SetWatermark(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.watermark = t.UTC()
}

// ApplyTrusted 实现 TrustedTimeApplier。
func (c *FakeClock) ApplyTrusted(t time.Time) *ClockAnomaly {
	c.mu.Lock()
	defer c.mu.Unlock()
	t = t.UTC()
	if t.Before(c.watermark.Add(-5 * time.Minute)) {
		c.anomaly = &ClockAnomaly{
			Type: AnomalyWatermarkConflict, DetectedAt: t,
			SystemTime: t, Watermark: c.watermark, Effective: c.watermark,
		}
		return c.anomaly
	}
	c.watermark = t
	c.anomaly = nil
	return nil
}

// ---------------------------------------------------------------------------
// 水位存储
// ---------------------------------------------------------------------------

// ClockStore 水位持久化抽象。
//
// 允许部分副本失败：读取时取所有有效副本的最大值，写入时尽力而为。
type ClockStore interface {
	Load() (models.LicenseClockState, bool)
	Save(state models.LicenseClockState) error
}

// MultiClockStore 多副本水位：DB + 文件 +（可选）安全存储。
type MultiClockStore struct {
	stores []ClockStore
}

// NewMultiClockStore 组合多个副本。
func NewMultiClockStore(stores ...ClockStore) *MultiClockStore {
	return &MultiClockStore{stores: stores}
}

// Load 取所有有效副本中 watermark 最大的一个。
func (m *MultiClockStore) Load() (models.LicenseClockState, bool) {
	var best models.LicenseClockState
	found := false
	for _, st := range m.stores {
		if st == nil {
			continue
		}
		if s, ok := st.Load(); ok {
			if !found || s.WatermarkUTC.After(best.WatermarkUTC) {
				best = s
				found = true
			}
		}
	}
	return best, found
}

// Save 写所有副本；任一失败只返回错误供调用方告警，不影响其它副本。
func (m *MultiClockStore) Save(state models.LicenseClockState) error {
	var firstErr error
	for _, st := range m.stores {
		if st == nil {
			continue
		}
		if err := st.Save(state); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// DBClockStore 基于 license_clock_state 单行表。
type DBClockStore struct {
	db *gorm.DB
}

// NewDBClockStore 构造 DB 副本。
func NewDBClockStore(db *gorm.DB) *DBClockStore { return &DBClockStore{db: db} }

// Load 读取 id=1 的行。
func (s *DBClockStore) Load() (models.LicenseClockState, bool) {
	if s == nil || s.db == nil {
		return models.LicenseClockState{}, false
	}
	var st models.LicenseClockState
	if err := s.db.Where("id = ?", 1).First(&st).Error; err != nil {
		return models.LicenseClockState{}, false
	}
	if st.WatermarkUTC.IsZero() {
		return models.LicenseClockState{}, false
	}
	return st, true
}

// Save upsert id=1。
func (s *DBClockStore) Save(st models.LicenseClockState) error {
	if s == nil || s.db == nil {
		return nil
	}
	st.ID = 1
	var existing models.LicenseClockState
	err := s.db.Select("id").Where("id = ?", 1).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return s.db.Create(&st).Error
	}
	if err != nil {
		return err
	}
	return s.db.Model(&models.LicenseClockState{}).Where("id = ?", 1).Updates(map[string]interface{}{
		"license_id":        st.LicenseID,
		"watermark_utc":     st.WatermarkUTC,
		"watermark_source":  st.WatermarkSource,
		"last_wall_utc":     st.LastWallUTC,
		"last_monotonic_ns": st.LastMonotonicNS,
		"boot_id":           st.BootID,
		"anomaly_state":     st.AnomalyState,
		"anomaly_since":     st.AnomalySince,
		"anomaly_detail":    st.AnomalyDetail,
		"updated_at":        st.UpdatedAt,
	}).Error
}

// FileClockStore 文件副本（默认 <install_root>/data/.license_clock）。
type FileClockStore struct {
	path string
}

// NewFileClockStore 构造文件副本；path 为空时 no-op。
func NewFileClockStore(path string) *FileClockStore { return &FileClockStore{path: path} }

// Load 读取并校验 checksum。
func (s *FileClockStore) Load() (models.LicenseClockState, bool) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return models.LicenseClockState{}, false
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return models.LicenseClockState{}, false
	}
	var st models.LicenseClockState
	if err := json.Unmarshal(b, &st); err != nil {
		return models.LicenseClockState{}, false
	}
	if st.WatermarkUTC.IsZero() {
		return models.LicenseClockState{}, false
	}
	if st.Checksum != "" && st.Checksum != clockChecksum(st) {
		return models.LicenseClockState{}, false
	}
	return st, true
}

// Save 原子写（临时文件 + rename），权限 0600。
func (s *FileClockStore) Save(st models.LicenseClockState) error {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return nil
	}
	st.Checksum = clockChecksum(st)
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(s.path); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o750)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// clockChecksum 用水位字段 + 本机机器码做 HMAC，防止随手改文件。
// 注意：root 仍可重算，checksum 只提高门槛，不是安全边界。
func clockChecksum(st models.LicenseClockState) string {
	raw := fmt.Sprintf("%s|%s|%s|%s|%s|%d",
		st.LicenseID,
		st.WatermarkUTC.UTC().Format(time.RFC3339Nano),
		st.WatermarkSource,
		st.BootID,
		st.LastWallUTC.UTC().Format(time.RFC3339Nano),
		st.LastMonotonicNS,
	)
	mac := hmac.New(sha256.New, []byte(GetMachineCode()))
	mac.Write([]byte(raw))
	return hex.EncodeToString(mac.Sum(nil))
}

// ---------------------------------------------------------------------------
// 系统时钟
// ---------------------------------------------------------------------------

// SystemClock 生产时钟：墙钟 + 单调时钟 + 历史水位。
type SystemClock struct {
	mu      sync.Mutex
	store   ClockStore
	tol     ClockTolerances
	start   time.Time
	startAt time.Time
	bootID  string

	watermark          time.Time
	source             string
	lastWall           time.Time
	lastSave           time.Time
	lastSavedWatermark time.Time
	anomaly            *ClockAnomaly
	licenseID          string
	sameBoot           bool
	lastReading        ClockReading
	hasWatermark       bool
	floor              func() time.Time
}

// NewSystemClock 构造生产时钟。
//
// 首次读取失败不报错：没有水位时退化为墙钟，但会在 State() 中标记。
func NewSystemClock(store ClockStore, tol ClockTolerances) *SystemClock {
	now := time.Now().UTC()
	c := &SystemClock{
		store: store, tol: tol,
		start: now, startAt: time.Now(), bootID: currentBootID(),
		source: ClockSourceWall, sameBoot: true,
	}
	if st, ok := store.Load(); ok {
		c.watermark = st.WatermarkUTC.UTC()
		c.hasWatermark = true
		c.source = st.WatermarkSource
		c.lastWall = st.LastWallUTC.UTC()
		c.licenseID = st.LicenseID
		c.lastSavedWatermark = c.watermark
		if st.BootID != "" && st.BootID != c.bootID {
			// 机器重启：不做同启动单调封顶，但仍用地板水位防回拨。
			c.source = ClockSourceWatermark
			c.sameBoot = false
		}
	} else {
		c.watermark = now
		c.anomaly = &ClockAnomaly{
			Type: AnomalyWatermarkMissing, DetectedAt: now,
			SystemTime: now, Effective: now, Watermark: now,
			Detail: "未找到历史水位，已以当前时间初始化",
		}
	}
	c.lastSave = time.Time{}
	c.lastSavedWatermark = c.watermark
	return c
}

// SetFloorProvider 设置水位缺失时的 License 地板（issued_at/not_before）。
//
// 仅在没有任何持久化水位时使用，避免删除全部副本后把时间重置到授权之前。
func (c *SystemClock) SetFloorProvider(f func() time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.floor = f
}

// Now 实现 Clock。
func (c *SystemClock) Now() ClockReading {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.hasWatermark && c.floor != nil {
		if f := c.floor(); !f.IsZero() {
			if f.After(c.watermark) {
				c.watermark = f
			}
			c.hasWatermark = true
			c.anomaly = &ClockAnomaly{
				Type: AnomalyWatermarkMissing, DetectedAt: time.Now().UTC(),
				SystemTime: time.Now().UTC(), Watermark: c.watermark,
				Effective: c.watermark,
				Detail:    "水位全部缺失，以 License 生效时间为地板",
			}
		}
	}

	wall := time.Now().UTC()
	elapsed := time.Since(c.startAt)
	monoNow := c.start.Add(elapsed)

	// 防御：单调时钟异常回退（极少数平台/虚拟化）。
	if monoNow.Before(c.start) {
		monoNow = c.start
	}

	sameBoot := c.sameBoot

	if sameBoot {
		if wall.Before(monoNow.Add(-c.tol.BackTolerance)) {
			return c.finishLocked(wall, monoNow, AnomalyRollback,
				"系统时间早于单调时钟，判定为回拨")
		}
		if wall.After(monoNow.Add(c.tol.ForwardTolerance)) {
			return c.finishLocked(wall, monoNow, AnomalyForward,
				"系统时间快于单调时钟，判定为前跳")
		}
		return c.acceptLocked(wall, ClockSourceWall)
	}

	// 跨重启/首次：墙钟为主；低于水位视为回拨。
	if wall.Before(c.watermark.Add(-c.tol.BackTolerance)) {
		c.sameBoot = true
		return c.finishLocked(wall, c.watermark, AnomalyRollback,
			"系统时间早于历史水位，判定为回拨或快照回滚")
	}
	if wall.After(c.watermark.Add(c.tol.MaxForwardJump)) {
		// 超大前跳：接受墙钟，但记录异常；避免误杀的同时留下证据。
		reading := c.acceptLocked(wall, ClockSourceWall)
		c.sameBoot = true
		if reading.Anomaly == nil {
			reading.Anomaly = &ClockAnomaly{
				Type: AnomalyForwardUnverified, DetectedAt: wall,
				SystemTime: wall, Watermark: c.watermark, Effective: wall,
				Delta:  int64(wall.Sub(c.watermark).Seconds()),
				Detail: "跨重启检测到超大时间前跳",
			}
		}
		return reading
	}
	reading := c.acceptLocked(wall, ClockSourceWall)
	c.sameBoot = true
	return reading
}

func (c *SystemClock) acceptLocked(wall time.Time, source string) ClockReading {
	effective := wall
	if c.watermark.After(effective) {
		// 不变量：授权时间不得低于历史水位。
		effective = c.watermark
		source = ClockSourceWatermark
	} else {
		c.watermark = effective
	}
	c.source = source
	c.lastWall = wall
	c.anomaly = nil
	c.persistLocked()
	reading := ClockReading{Now: effective, Source: source, Watermark: c.watermark}
	c.lastReading = reading
	return reading
}

func (c *SystemClock) finishLocked(wall, effective time.Time, anomalyType, detail string) ClockReading {
	if effective.After(c.watermark) {
		// 异常情况下也不把水位推进到不可信的未来；只记录到 effective。
		c.watermark = effective
	} else {
		effective = c.watermark
	}
	c.source = ClockSourceMonotonic
	if anomalyType == AnomalyRollback {
		c.source = ClockSourceWatermark
	}
	c.lastWall = wall
	c.anomaly = &ClockAnomaly{
		Type: anomalyType, DetectedAt: wall,
		SystemTime: wall, Watermark: c.watermark, Effective: effective,
		Delta:  int64(wall.Sub(c.watermark).Seconds()),
		Detail: detail,
	}
	c.persistLocked()
	reading := ClockReading{
		Now: effective, Source: c.source, Watermark: c.watermark,
		Anomaly: c.anomaly,
	}
	c.lastReading = reading
	return reading
}

// persistLocked 限频落盘，避免每个请求都写 DB。
func (c *SystemClock) persistLocked() {
	now := time.Now().UTC()
	advanced := c.watermark.Sub(c.lastSavedWatermark)
	if !c.lastSave.IsZero() &&
		now.Sub(c.lastSave) < c.tol.PersistInterval &&
		advanced < c.tol.PersistDelta {
		return
	}
	c.lastSave = now
	c.lastSavedWatermark = c.watermark
	if c.store == nil {
		return
	}
	st := models.LicenseClockState{
		ID: 1, LicenseID: c.licenseID,
		WatermarkUTC: c.watermark, WatermarkSource: c.source,
		LastWallUTC: c.lastWall, LastMonotonicNS: time.Since(c.startAt).Nanoseconds(),
		BootID: c.bootID, UpdatedAt: now,
	}
	if c.anomaly != nil {
		st.AnomalyState = c.anomaly.Type
		st.AnomalySince = &c.anomaly.DetectedAt
		st.AnomalyDetail = c.anomaly.Detail
	}
	_ = c.store.Save(st)
}

// ApplyTrusted 用签名时间令牌/可信 NTP 校准水位。
//
// 若可信时间明显低于水位，保留水位并记录 conflict，避免被旧令牌拉回过去。
func (c *SystemClock) ApplyTrusted(t time.Time) *ClockAnomaly {
	c.mu.Lock()
	defer c.mu.Unlock()
	t = t.UTC()
	if t.Before(c.watermark.Add(-c.tol.BackTolerance)) {
		c.anomaly = &ClockAnomaly{
			Type: AnomalyWatermarkConflict, DetectedAt: t,
			SystemTime: t, Watermark: c.watermark, Effective: c.watermark,
			Delta:  int64(t.Sub(c.watermark).Seconds()),
			Detail: "可信时间早于历史水位，保留水位",
		}
		c.lastReading = ClockReading{
			Now: c.watermark, Source: ClockSourceWatermark,
			Watermark: c.watermark, Anomaly: c.anomaly,
		}
		return c.anomaly
	}
	c.watermark = t
	c.source = ClockSourceServer
	c.lastWall = t
	c.anomaly = nil
	c.persistLocked()
	c.lastReading = ClockReading{
		Now: t, Source: ClockSourceServer, Watermark: c.watermark,
	}
	return nil
}

// State 实现 Clock。
func (c *SystemClock) State() ClockStateView {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.lastReading.Now.IsZero() {
		return ClockStateView{
			EffectiveNow: c.lastReading.Now, Source: c.lastReading.Source,
			Watermark: c.lastReading.Watermark, SystemTime: c.lastWall,
			BootID: c.bootID, Anomaly: c.lastReading.Anomaly,
		}
	}
	now := time.Now().UTC()
	return ClockStateView{
		EffectiveNow: now, Source: c.source, Watermark: c.watermark,
		SystemTime: now, BootID: c.bootID, Anomaly: c.anomaly,
	}
}

// currentBootID 尽力读取系统启动标识。
//
// Linux 读 /proc/sys/kernel/random/boot_id；其它平台退化为"进程启动标识"，
// 这样应用重启会被当作新 boot（更保守），但跨重启回拨仍由水位兜底。
func currentBootID() string {
	if b, err := os.ReadFile("/proc/sys/kernel/random/boot_id"); err == nil {
		s := strings.TrimSpace(string(b))
		if s != "" {
			return s
		}
	}
	host, _ := os.Hostname()
	return fmt.Sprintf("proc-%s-%d", host, time.Now().UnixNano())
}

// StaticClock 固定时间时钟（用于构造不依赖时间流逝的场景）。
type StaticClock struct{ T time.Time }

// Now 实现 Clock。
func (c StaticClock) Now() ClockReading {
	return ClockReading{Now: c.T, Source: ClockSourceWall, Watermark: c.T}
}

// State 实现 Clock。
func (c StaticClock) State() ClockStateView {
	return ClockStateView{EffectiveNow: c.T, Source: ClockSourceWall, Watermark: c.T, SystemTime: c.T}
}

// ErrClockUnavailable 保留给未来可信时间源实现。
var ErrClockUnavailable = errors.New("可信时间源不可用")

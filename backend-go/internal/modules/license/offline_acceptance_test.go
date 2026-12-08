package license

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"backend-go/internal/config"
	"backend-go/internal/exception"
	"backend-go/internal/models"
	"backend-go/pkg/licensecodec"
)

// offlineAcceptanceEnv 真实 license_core 的离线验收夹具。
type offlineAcceptanceEnv struct {
	bin  string
	cfg  *config.Config
	svc  *Service
	id   *installIdentity
	seal func(seq int, machineCode string, expires time.Time) string
}

// newOfflineAcceptanceEnv 生成厂商签名密钥、安装身份与密封函数。
func newOfflineAcceptanceEnv(t *testing.T) *offlineAcceptanceEnv {
	t.Helper()
	bin := os.Getenv("LICENSE_CORE_BIN")
	if bin == "" {
		t.Skip("LICENSE_CORE_BIN 未设置")
	}
	dir := t.TempDir()
	signPriv := filepath.Join(dir, "sign_priv.pem")
	signPub := filepath.Join(dir, "sign_pub.pem")
	if out, err := exec.Command(bin, "keygen", "--out", signPriv, "--pub-out", signPub).CombinedOutput(); err != nil {
		t.Fatalf("keygen: %v: %s", err, out)
	}

	cfg := &config.Config{
		LicenseSignBin:    bin,
		LicensePublicKey:  signPub,
		LicenseInstallDir: filepath.Join(dir, "install"),
		LicenseSignKid:    "lic-2026-01",
		LicenseEncKid:     "enc-2026-01",
		LicenseClockFile:  filepath.Join(dir, "data", ".license_clock"),
	}
	svc := NewService(setupTestDB(t), cfg)
	id, err := svc.ensureInstallIdentity()
	if err != nil {
		t.Fatalf("install identity: %v", err)
	}
	sealer := licensecodec.NewCoreCrypto(bin, signPriv, signPub, "")
	now := time.Now().UTC()

	seal := func(seq int, machineCode string, expires time.Time) string {
		t.Helper()
		payload := map[string]any{
			"license_key":        "LIC-OFFLINE-E2E",
			"license_type":       "enterprise",
			"customer":           "离线验收",
			"machine_code":       machineCode,
			"machine_fp_version": int64(id.FPVersion),
			"install_id":         id.InstallID,
			"issued_at":          now.Format(time.RFC3339),
			"not_before":         now.Format(time.RFC3339),
			"expires_at":         expires.UTC().Format(time.RFC3339),
			"grace_days":         int64(7),
			"max_services":       int64(4),
			"service_quotas":     map[string]any{"ssl_proxy": int64(2)},
			"max_users":          int64(10),
			"authorized_modules": []any{"ssl_proxy", "tcps_proxy"},
			"features":           map[string]any{"audit_export": true},
			"limits":             map[string]any{"max_nodes": int64(2)},
			"issuer":             "license-center",
			"license_id":         "0193-offline-e2e",
			"nonce":              "nonce-offline-e2e",
			"sequence":           int64(seq),
		}
		text, err := licensecodec.SealLicense(context.Background(), sealer, payload,
			"lic-2026-01", "install-"+id.Recipient, id.PubPEM,
			"0193-offline-e2e", "nonce-offline-e2e",
			now.Format(time.RFC3339), expires.UTC().Format(time.RFC3339))
		if err != nil {
			t.Fatalf("seal seq=%d: %v", seq, err)
		}
		return text
	}

	return &offlineAcceptanceEnv{bin: bin, cfg: cfg, svc: svc, id: id, seal: seal}
}

// TestOfflineAcceptanceSealedFlow 离线主链路：
// 导入密封授权 → 模块/配额/功能/限制 → 降级拒绝 → 换机拒绝。
func TestOfflineAcceptanceSealedFlow(t *testing.T) {
	env := newOfflineAcceptanceEnv(t)
	now := time.Now().UTC()
	machine := GetMachineCodeForVersion(env.id.FPVersion)

	text := env.seal(1, machine, now.Add(30*24*time.Hour))
	lic, err := env.svc.ImportLicense([]byte(text), 0, "")
	if err != nil {
		t.Fatalf("import sealed: %v", err)
	}
	if lic.FormatVersion != 3 {
		t.Fatalf("expected sealed format 3, got %d", lic.FormatVersion)
	}
	status, err := env.svc.GetLicenseStatus()
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !status.IsValid || status.State != string(StateActive) {
		t.Fatalf("授权应 active: %+v", status)
	}

	if err := env.svc.CheckModuleAuthorized("ssl_proxy"); err != nil {
		t.Fatalf("模块应授权: %v", err)
	}
	if err := env.svc.CheckServiceQuota(QuotaServiceSSLProxy, 1); err != nil {
		t.Fatalf("配额 1/2 应放行: %v", err)
	}
	if err := env.svc.CheckFeature("audit_export"); err != nil {
		t.Fatalf("功能应授权: %v", err)
	}
	if err := env.svc.CheckLimit("max_nodes", 1); err != nil {
		t.Fatalf("限制 1/2 应放行: %v", err)
	}

	// L-08：新 sequence 接受。
	if _, err := env.svc.ImportLicense([]byte(env.seal(2, machine, now.Add(60*24*time.Hour))), 0, ""); err != nil {
		t.Fatalf("新 sequence 应接受: %v", err)
	}

	// L-07：回滚到旧 sequence 必须被拒绝。
	_, err = env.svc.ImportLicense([]byte(env.seal(1, machine, now.Add(30*24*time.Hour))), 0, "")
	var pe *exception.PlatformError
	if !errors.As(err, &pe) || pe.Code != exception.CodeLicenseVersionUnsupported {
		t.Fatalf("旧 sequence 应拒绝，实际 %v", err)
	}

	// L-09/L-11：换机（机器码不匹配）必须拒绝。
	_, err = env.svc.ImportLicense([]byte(env.seal(3, "OTHER-MACHINE", now.Add(90*24*time.Hour))), 0, "")
	if !errors.As(err, &pe) || pe.Code != exception.CodeLicenseMachineMismatch {
		t.Fatalf("换机应拒绝，实际 %v", err)
	}
}

// TestOfflineAcceptanceClockRestartAndReplicas 重启后回拨不复活 + 水位多副本。
func TestOfflineAcceptanceClockRestartAndReplicas(t *testing.T) {
	db := setupTestDB(t)
	dir := t.TempDir()
	fileA := filepath.Join(dir, ".license_clock")
	fileB := filepath.Join(dir, ".license_clock.state")
	stores := NewMultiClockStore(
		NewDBClockStore(db),
		NewFileClockStore(fileA),
		NewFileClockStore(fileB),
	)

	now := time.Now().UTC()
	issued := now.Add(-30 * 24 * time.Hour)
	expires := now.Add(time.Hour)
	// 历史水位已在授权到期之后，且 boot_id 与本次启动不同（模拟重启）。
	watermark := expires.Add(time.Hour)
	if err := stores.Save(models.LicenseClockState{
		ID: 1, LicenseID: "LIC-CLOCK-E2E",
		WatermarkUTC: watermark, WatermarkSource: ClockSourceWall,
		LastWallUTC: watermark, BootID: "other-boot", UpdatedAt: now,
	}); err != nil {
		t.Fatalf("save clock: %v", err)
	}

	lic := models.License{
		LicenseKey:  "LIC-CLOCK-E2E",
		LicenseType: "enterprise",
		LicenseID:   "LIC-CLOCK-E2E",
		IssuedAt:    issued,
		ExpiresAt:   expires,
		IsActive:    1,
	}
	if err := db.Create(&lic).Error; err != nil {
		t.Fatalf("create license: %v", err)
	}

	cfg := &config.Config{LicenseClockFile: fileA}
	svc := NewService(db, cfg)
	status, err := svc.GetLicenseStatus()
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.State != string(StateExpired) || status.IsValid {
		t.Fatalf("重启后回拨应仍为 expired: %+v", status)
	}

	// T-04/T-05：删除任一副本不影响读取。
	if err := os.Remove(fileA); err != nil {
		t.Fatalf("remove replica A: %v", err)
	}
	if st, ok := stores.Load(); !ok || st.WatermarkUTC.Before(watermark) {
		t.Fatalf("删除单文件后应仍能读到水位: %+v", st)
	}
	if err := db.Where("1 = 1").Delete(&models.LicenseClockState{}).Error; err != nil {
		t.Fatalf("delete db replica: %v", err)
	}
	if st, ok := stores.Load(); !ok || st.WatermarkUTC.Before(watermark) {
		t.Fatalf("删除 DB 副本后应仍有文件兜底: %+v", st)
	}

	// T-06：删除全部水位后以 License issued_at 为地板。
	if err := os.Remove(fileB); err != nil {
		t.Fatalf("remove replica B: %v", err)
	}
	clock := NewSystemClock(stores, DefaultClockTolerances())
	clock.SetFloorProvider(func() time.Time { return issued })
	if got := clock.Now(); got.Now.Before(issued.Add(-time.Minute)) {
		t.Fatalf("水位全失时应退到 issued_at: %v < %v", got.Now, issued)
	}
}

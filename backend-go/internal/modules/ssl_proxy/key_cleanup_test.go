package ssl_proxy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// stubProvider 实现 CertProvider，只提供 Render 走到「写明文私钥」所需的最小能力。
//
// Resolve 在 server 模式下会调 GetCertPath + GetPrivateKeyPEM 并把私钥写到 confDir，
// 我们正是要复现那一步，再让后续的 nginx -t 失败。
type stubProvider struct {
	dir string
}

func (s *stubProvider) GetCertPath(string) (string, error) {
	p := filepath.Join(s.dir, "server.crt")
	if err := os.WriteFile(p, []byte("-----BEGIN CERTIFICATE-----\n"), 0o644); err != nil {
		return "", err
	}
	return p, nil
}

func (s *stubProvider) GetCACertPath(string) (string, error) {
	return "", os.ErrNotExist
}

func (s *stubProvider) GetPrivateKeyPEM(_, _ string) ([]byte, error) {
	return []byte("-----BEGIN PRIVATE KEY-----\nSTUB\n-----END PRIVATE KEY-----\n"), nil
}

func (s *stubProvider) GetGMPair(_, _ string) ([]byte, []byte, []byte, []byte, error) {
	return nil, nil, nil, nil, os.ErrNotExist
}

func (s *stubProvider) SealPrivateKey(string) error { return nil }

// failingBin 写一个必定失败的假 tengine。
//
// 模拟「nginx -t 校验失败」：该失败发生在 Seal 之前，
// 修复前会把已写出的明文私钥留在 confDir 直到下次 Stop。
func failingBin(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tengine-fail.sh")
	script := "#!/bin/sh\n" +
		"case \"$*\" in\n" +
		"  *\"-t\"*) echo 'nginx: [emerg] fake config error' >&2; exit 1 ;;\n" +
		"esac\n" +
		"echo 'nginx: [emerg] cannot start' >&2\nexit 1\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func setupSSLTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "t.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if sqlDB, err3 := db.DB(); err3 == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(&PlatformSSLProxy{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// TestStartFailureRemovesPlaintextKey 启动失败时不得残留明文私钥（D-02 回归）。
func TestStartFailureRemovesPlaintextKey(t *testing.T) {
	db := setupSSLTestDB(t)

	work := t.TempDir()
	oldConfRoot, oldPidRoot, oldTmpRoot := ConfRoot, PidRoot, TmpRoot
	ConfRoot, PidRoot, TmpRoot = work, filepath.Join(work, "pid"), filepath.Join(work, "tmp")
	t.Cleanup(func() { ConfRoot, PidRoot, TmpRoot = oldConfRoot, oldPidRoot, oldTmpRoot })

	provider := &stubProvider{dir: t.TempDir()}
	resolver := NewCertResolver(provider)
	m := NewProcessManager(db, resolver)
	m.binPath = failingBin(t)
	m.gen = NewNginxGenerator(resolver)
	m.gen.ConfRoot = ConfRoot
	m.gen.PidRoot = PidRoot
	m.gen.TmpRoot = TmpRoot
	m.gen.LogRoot = t.TempDir()
	m.gen.TemplateDir = TemplateDir
	m.kv = NewConfigGenerator(t.TempDir())

	p := &PlatformSSLProxy{
		ServiceID: "svc-cleanup",
		Mode:      ModeServer,
		Protocol:  ProtocolHTTP,
		ListenSSL: true,
		CertID:    "cert1",
	}

	err := m.Start(p)
	if err == nil {
		t.Fatal("假 tengine 必然失败，Start 不应返回 nil")
	}
	t.Logf("Start 按预期失败: %v", err)

	confDir := filepath.Join(ConfRoot, p.ServiceID)
	left, _ := filepath.Glob(filepath.Join(confDir, "*.key"))
	if len(left) > 0 {
		t.Fatalf("启动失败后 confDir 仍残留私钥文件: %v", left)
	}
}

// TestCleanupRemovesAllKeyNames 覆盖 keyFileNames 全表。
func TestCleanupRemovesAllKeyNames(t *testing.T) {
	dir := t.TempDir()
	for _, name := range keyFileNames {
		// keyFileNames 自带 .key 后缀
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	r := NewCertResolver(&stubProvider{dir: dir})
	if err := r.Cleanup(&PlatformSSLProxy{ServiceID: "x"}, dir); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}

	left, _ := filepath.Glob(filepath.Join(dir, "*.key"))
	if len(left) > 0 {
		t.Fatalf("Cleanup 后仍有私钥: %v", left)
	}
}

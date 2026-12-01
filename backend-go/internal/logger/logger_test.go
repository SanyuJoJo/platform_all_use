package logger

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func TestParseModuleLevels(t *testing.T) {
	got := ParseModuleLevels(" ssl_proxy:debug, media:info,,bad,foo:nope ")
	if got["ssl_proxy"] != zerolog.DebugLevel {
		t.Fatalf("ssl_proxy = %v, want debug", got["ssl_proxy"])
	}
	if got["media"] != zerolog.InfoLevel {
		t.Fatalf("media = %v, want info", got["media"])
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2 (%v)", len(got), got)
	}
}

func TestRedactingWriter(t *testing.T) {
	var buf bytes.Buffer
	w := newRedactingWriter(&buf)

	line := `{"level":"info","module":"auth","password":"p@ss","token":"abc","private_key":"KEY","authorization":"Bearer x","safe":"ok"}` + "\n"
	if _, err := w.Write([]byte(line)); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	out := buf.String()
	for _, secret := range []string{"p@ss", "abc", "KEY", "Bearer x"} {
		if strings.Contains(out, secret) {
			t.Errorf("secret %q leaked: %s", secret, out)
		}
	}
	if strings.Count(out, redactedPlaceholder) != 4 {
		t.Errorf("redacted count = %d, want 4: %s", strings.Count(out, redactedPlaceholder), out)
	}
	if !strings.Contains(out, `"safe":"ok"`) {
		t.Errorf("safe field missing: %s", out)
	}

	// 非敏感行必须原样输出（快速路径）。
	buf.Reset()
	plain := `{"level":"info","module":"auth","message":"hello"}` + "\n"
	if _, err := w.Write([]byte(plain)); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if buf.String() != plain {
		t.Errorf("plain line changed: %q", buf.String())
	}
}

func TestModuleFilterWriter(t *testing.T) {
	var buf bytes.Buffer
	w := newModuleFilterWriter(&buf, map[string]zerolog.Level{
		"ssl_proxy": zerolog.DebugLevel,
		"media":     zerolog.InfoLevel,
	})

	lines := []string{
		`{"level":"debug","module":"ssl_proxy","message":"keep"}`,
		`{"level":"debug","module":"media","message":"drop"}`,
		`{"level":"info","module":"media","message":"keep"}`,
		`{"level":"debug","module":"other","message":"keep"}`,
	}
	for _, line := range lines {
		if _, err := w.Write([]byte(line + "\n")); err != nil {
			t.Fatalf("write failed: %v", err)
		}
	}

	out := buf.String()
	if strings.Contains(out, `"drop"`) {
		t.Errorf("media debug should be dropped: %s", out)
	}
	for _, want := range []string{`"keep"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s: %s", want, out)
		}
	}
	if strings.Count(out, `"keep"`) != 3 {
		t.Errorf("keep count = %d, want 3: %s", strings.Count(out, `"keep"`), out)
	}
}

func TestRotatingWriter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	w, err := newRotatingWriter(path, 64, 14)
	if err != nil {
		t.Fatalf("new rotating writer failed: %v", err)
	}
	defer func() { _ = w.Close() }()

	chunk := []byte(strings.Repeat("x", 40) + "\n")
	for i := 0; i < 5; i++ {
		if _, err := w.Write(chunk); err != nil {
			t.Fatalf("write %d failed: %v", i, err)
		}
	}

	matches, err := filepath.Glob(filepath.Join(dir, "app.*.log"))
	if err != nil {
		t.Fatalf("glob failed: %v", err)
	}
	if len(matches) == 0 {
		t.Fatalf("expected rotated files, got none")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("current log missing: %v", err)
	}
}

func TestSetupWritesFileAndRedacts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	oldLogger := log.Logger
	oldLevel := zerolog.GlobalLevel()
	defer func() {
		log.Logger = oldLogger
		zerolog.SetGlobalLevel(oldLevel)
	}()

	closer, err := Setup(Options{
		Level:     "debug",
		File:      path,
		MaxSizeMB: 1,
		KeepDays:  1,
	})
	if err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	if closer != nil {
		defer func() { _ = closer.Close() }()
	}

	log.Info().Str("module", "auth").Str("password", "secret-value").Msg("login")
	if closer != nil {
		_ = closer.Close()
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log failed: %v", err)
	}
	if bytes.Contains(data, []byte("secret-value")) {
		t.Errorf("password leaked to file: %s", data)
	}
	var entry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(data), &entry); err != nil {
		t.Fatalf("invalid json log: %v (%s)", err, data)
	}
	if entry["password"] != redactedPlaceholder {
		t.Errorf("password = %v, want %s", entry["password"], redactedPlaceholder)
	}
}

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/uvwt/agentdock/internal/config"
)

func writeRuntimeSpillTestFile(t *testing.T, dir, name string, modTime time.Time) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("spilled"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
	return path
}

func newSpillTestConfig(t *testing.T, home string, retentionDays int) config.Config {
	t.Helper()
	cfg := config.Config{
		AgentDockDefaultDir:      filepath.Dir(home),
		AgentDockHome:            home,
		TraceMode:                config.TraceModeMemory,
		OutputSpillRetentionDays: retentionDays,
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Runtime 启动时同步清一次过期外挂，未过期与非匹配文件保留；
// Close 不挂（需等清理 goroutine 退出）。
func TestNewRuntimeCleansExpiredSpillOutputsAtStartup(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, ".agentdock")
	tmpDir := filepath.Join(home, "tmp")
	expired := writeRuntimeSpillTestFile(t, tmpDir, "command-output-expired.txt", time.Now().Add(-8*24*time.Hour))
	fresh := writeRuntimeSpillTestFile(t, tmpDir, "command-output-fresh.txt", time.Now())
	other := writeRuntimeSpillTestFile(t, tmpDir, "keep-me.txt", time.Now().Add(-30*24*time.Hour))

	rt, err := NewRuntime(newSpillTestConfig(t, home, 7))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rt.Close(); err != nil {
			t.Errorf("close runtime: %v", err)
		}
	}()

	if _, err := os.Stat(expired); !os.IsNotExist(err) {
		t.Fatalf("expired spill file should be cleaned at startup, stat err = %v", err)
	}
	for name, path := range map[string]string{"fresh": fresh, "other": other} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s spill file must survive startup cleanup: %v", name, err)
		}
	}
	if rt.spillCleanupDone == nil {
		t.Fatal("retention>0 must start the spill cleanup loop")
	}
}

// retention=0 表示永久保留、不清理：不起 ticker，文件原样保留；
// Close 仍须干净返回。
func TestNewRuntimeKeepsSpillOutputsWhenRetentionZero(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, ".agentdock")
	tmpDir := filepath.Join(home, "tmp")
	expired := writeRuntimeSpillTestFile(t, tmpDir, "command-output-expired.txt", time.Now().Add(-365*24*time.Hour))

	rt, err := NewRuntime(newSpillTestConfig(t, home, 0))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rt.Close(); err != nil {
			t.Errorf("close runtime: %v", err)
		}
	}()

	if _, err := os.Stat(expired); err != nil {
		t.Fatalf("retention=0 must keep every spill file: %v", err)
	}
	if rt.spillCleanupDone != nil {
		t.Fatal("retention=0 must not start the spill cleanup loop")
	}
}

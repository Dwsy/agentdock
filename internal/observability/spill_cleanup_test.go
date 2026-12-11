package observability

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeSpillTestFile(t *testing.T, dir, name string, size int, modTime time.Time) string {
	t.Helper()
	path := filepath.Join(dir, name)
	content := make([]byte, size)
	for i := range content {
		content[i] = 'x'
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCleanupExpiredSpillOutputsDeletesOnlyExpiredMatches(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()

	expired := writeSpillTestFile(t, dir, "command-output-123.txt", 100, now.Add(-8*24*time.Hour))
	fresh := writeSpillTestFile(t, dir, "command-output-456.txt", 50, now)
	nonMatchingExpired := writeSpillTestFile(t, dir, "other-output-789.txt", 70, now.Add(-30*24*time.Hour))
	// 同前缀但非 .txt：不属于外挂写入方（CreateTemp pattern 为 *.txt），不能误删。
	nonTxtExpired := writeSpillTestFile(t, dir, "command-output-999.log", 70, now.Add(-30*24*time.Hour))
	subdir := filepath.Join(dir, "command-output-dir.txt")
	if err := os.Mkdir(subdir, 0o700); err != nil {
		t.Fatal(err)
	}

	deleted, freed, err := CleanupExpiredSpillOutputs(dir, 7)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 || freed != 100 {
		t.Fatalf("deleted = %d, freed = %d bytes, want 1 / 100", deleted, freed)
	}
	for path, wantExists := range map[string]bool{
		expired:            false,
		fresh:              true,
		nonMatchingExpired: true,
		nonTxtExpired:      true,
		subdir:             true,
	} {
		if _, err := os.Stat(path); (err == nil) != wantExists {
			t.Fatalf("stat %s exists = %v, want %v (err = %v)", path, err == nil, wantExists, err)
		}
	}
}

func TestCleanupExpiredSpillOutputsZeroRetentionDeletesNothing(t *testing.T) {
	dir := t.TempDir()
	old := writeSpillTestFile(t, dir, "command-output-old.txt", 10, time.Now().Add(-365*24*time.Hour))

	deleted, freed, err := CleanupExpiredSpillOutputs(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 0 || freed != 0 {
		t.Fatalf("deleted = %d, freed = %d, want 0 / 0（retention=0 表示永久保留）", deleted, freed)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("retention=0 不应删除文件: %v", err)
	}
}

func TestCleanupExpiredSpillOutputsMissingDirIsNoop(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if deleted, freed, err := CleanupExpiredSpillOutputs(missing, 7); err != nil || deleted != 0 || freed != 0 {
		t.Fatalf("missing dir = (%d, %d, %v), want (0, 0, nil)", deleted, freed, err)
	}
	if deleted, freed, err := CleanupExpiredSpillOutputs("", 7); err != nil || deleted != 0 || freed != 0 {
		t.Fatalf("empty dir = (%d, %d, %v), want (0, 0, nil)", deleted, freed, err)
	}
}

func TestRunSpillCleanupLoopExitsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := RunSpillCleanupLoop(ctx, t.TempDir(), 7, time.Hour)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("spill cleanup loop did not exit after context cancel")
	}

	// interval<=0 不启动 goroutine，done 立即关闭。
	closed := RunSpillCleanupLoop(context.Background(), t.TempDir(), 7, 0)
	select {
	case <-closed:
	default:
		t.Fatal("interval<=0 should return an already-closed channel")
	}
}

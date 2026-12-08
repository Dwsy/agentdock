package observability

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	archiveTestDay     = "2020-01-01.jsonl"
	archiveTestZstdDay = archiveTestDay + ".zst"
)

func seedArchivedDay(t *testing.T, root string) {
	t.Helper()
	preview := `{"id":1,"tool":"legacy","source":"mcp","started_at":"2020-01-01T00:00:00Z","duration_ms":1,"success":true,"arguments":"old-request","result":"old-result"}` + "\n"
	if err := os.WriteFile(filepath.Join(root, archiveTestDay), []byte(preview), 0o600); err != nil {
		t.Fatal(err)
	}
	fullDir := filepath.Join(root, "full")
	if err := os.MkdirAll(fullDir, 0o700); err != nil {
		t.Fatal(err)
	}
	full := `{"id":1,"arguments":"old-request-full"}` + "\n"
	if err := os.WriteFile(filepath.Join(fullDir, archiveTestDay), []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertCompressed(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, archiveTestDay)); !os.IsNotExist(err) {
		t.Fatalf("plaintext trace file still present in %s: %v", dir, err)
	}
	if _, err := os.Stat(filepath.Join(dir, archiveTestZstdDay)); err != nil {
		t.Fatalf("compressed trace file missing in %s: %v", dir, err)
	}
}

func TestTraceStoreArchivesOldDaysAndKeepsThemQueryable(t *testing.T) {
	root := t.TempDir()
	seedArchivedDay(t, root)

	options := TraceOptions{
		Mode:          TraceModeDisk,
		Root:          root,
		ArchiveAfter:  24 * time.Hour,
		BufferSize:    1,
		FlushInterval: 20 * time.Millisecond,
	}
	store, err := NewTraceStore(options)
	if err != nil {
		t.Fatal(err)
	}

	assertCompressed(t, root)
	assertCompressed(t, filepath.Join(root, "full"))
	if status := store.Status(); status.ArchiveDays != 1 {
		t.Fatalf("status archive days = %d", status.ArchiveDays)
	}

	records := store.Query(TraceQuery{})
	if len(records) != 1 || records[0].Tool != "legacy" || records[0].Arguments != "old-request" {
		t.Fatalf("archived records = %#v", records)
	}
	if record, ok := store.RecordByID(records[0].ID); !ok || record.Result != "old-result" {
		t.Fatalf("archived detail = %#v, ok = %v", record, ok)
	}
	if full, ok := store.FullRecord(records[0].ID); !ok || full.Arguments != "old-request-full" {
		t.Fatalf("archived full copy = %#v, ok = %v", full, ok)
	}
	if names := store.ToolNames(); len(names) != 1 || names[0] != "legacy" {
		t.Fatalf("tool names = %v", names)
	}
	if store.DiskBytes() <= 0 {
		t.Fatalf("disk bytes = %d, want compressed size", store.DiskBytes())
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	// 重启后压缩包必须仍然可索引、可读，否则归档等于丢历史。
	reloaded, err := NewTraceStore(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reloaded.Close() })
	again := reloaded.Query(TraceQuery{})
	if len(again) != 1 || again[0].Arguments != "old-request" {
		t.Fatalf("reloaded archived records = %#v", again)
	}
	if full, ok := reloaded.FullRecord(again[0].ID); !ok || full.Arguments != "old-request-full" {
		t.Fatalf("reloaded full copy = %#v, ok = %v", full, ok)
	}
}

func TestTraceStoreKeepsRecentDaysUncompressed(t *testing.T) {
	root := t.TempDir()
	recentDay := traceDay(time.Now().Add(-48*time.Hour)) + ".jsonl"
	preview := `{"id":1,"tool":"recent","source":"mcp","started_at":"2020-01-01T00:00:00Z","duration_ms":1,"success":true,"arguments":"fresh"}` + "\n"
	if err := os.WriteFile(filepath.Join(root, recentDay), []byte(preview), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := NewTraceStore(TraceOptions{
		Mode:          TraceModeDisk,
		Root:          root,
		ArchiveAfter:  30 * 24 * time.Hour,
		BufferSize:    1,
		FlushInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if _, err := os.Stat(filepath.Join(root, recentDay)); err != nil {
		t.Fatalf("plaintext trace file removed inside archive window: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, recentDay+".zst")); !os.IsNotExist(err) {
		t.Fatalf("unexpected compressed file: %v", err)
	}
	if records := store.Query(TraceQuery{}); len(records) != 1 || records[0].Tool != "recent" {
		t.Fatalf("records = %#v", records)
	}
}

func TestTraceStoreRetentionRemovesCompressedDays(t *testing.T) {
	root := t.TempDir()
	seedArchivedDay(t, root)

	store, err := NewTraceStore(TraceOptions{
		Mode:          TraceModeDisk,
		Root:          root,
		Retention:     24 * time.Hour,
		ArchiveAfter:  time.Hour,
		BufferSize:    1,
		FlushInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	for _, dir := range []string{root, filepath.Join(root, "full")} {
		if _, err := os.Stat(filepath.Join(dir, archiveTestZstdDay)); !os.IsNotExist(err) {
			t.Fatalf("expired compressed file survived in %s: %v", dir, err)
		}
	}
	if records := store.Query(TraceQuery{}); len(records) != 0 {
		t.Fatalf("expired records still indexed = %#v", records)
	}
}

func TestTraceStoreClearRemovesCompressedDays(t *testing.T) {
	root := t.TempDir()
	seedArchivedDay(t, root)

	store, err := NewTraceStore(TraceOptions{
		Mode:          TraceModeDisk,
		Root:          root,
		ArchiveAfter:  24 * time.Hour,
		BufferSize:    1,
		FlushInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cleared, err := store.Clear()
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 1 {
		t.Fatalf("cleared = %d", cleared)
	}
	for _, dir := range []string{root, filepath.Join(root, "full")} {
		if _, err := os.Stat(filepath.Join(dir, archiveTestZstdDay)); !os.IsNotExist(err) {
			t.Fatalf("compressed file survived Clear in %s: %v", dir, err)
		}
	}
}

func TestCompressTraceArchiveShrinksRepetitivePayload(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, archiveTestDay)
	payload := strings.Repeat(`{"id":1,"tool":"bash","result":"`+strings.Repeat("x", 512)+`"}`+"\n", 200)
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := compressTraceArchive(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path + ".zst")
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() >= int64(len(payload))/4 {
		t.Fatalf("compressed size = %d, plain = %d", info.Size(), len(payload))
	}
	restored, err := decompressTraceArchive(path+".zst", traceArchiveMaxBlobBytes)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != payload {
		t.Fatalf("round trip mismatch: got %d bytes, want %d", len(restored), len(payload))
	}
}

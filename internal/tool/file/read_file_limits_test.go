package file

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFileRejectsOversizedInputBeforeReading(t *testing.T) {
	rt, root := newCodeToolsRuntime(t)
	path := filepath.Join(root, "oversized.txt")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxTextFileReadBytes + 1); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	_, err = rt.readFileTest(context.Background(), ReadRequest{Path: "oversized.txt"})
	var toolErr *ToolError
	if !errors.As(err, &toolErr) {
		t.Fatalf("expected ToolError, got %T: %v", err, err)
	}
	if toolErr.Code != "FILE_TOO_LARGE" || toolErr.Details["max_size_bytes"] != maxTextFileReadBytes {
		t.Fatalf("unexpected error: %#v", toolErr)
	}
}

func TestReadFileBoundsRequestedOutput(t *testing.T) {
	rt, root := newCodeToolsRuntime(t)
	content := strings.Repeat("line content\n", 30000)
	if err := os.WriteFile(filepath.Join(root, "large.txt"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, maxBytes := range []int{-1, 0, maxTextOutputBytes + 1} {
		result, err := rt.readFileTest(context.Background(), ReadRequest{Path: "large.txt", MaxBytes: &maxBytes})
		if err != nil {
			t.Fatal(err)
		}
		got := len(result["content"].(string))
		limit := DefaultReadMaxBytes
		if maxBytes > maxTextOutputBytes {
			limit = maxTextOutputBytes
		}
		if got > limit {
			t.Fatalf("max_bytes=%d returned %d bytes, want <= %d", maxBytes, got, limit)
		}
	}
}

// 默认调用必须在 2000 行处停下，并给出可续读的 next_start_line，与 pi read 的 2000 行/50KB 对齐。
func TestReadFileDefaultsToLineCap(t *testing.T) {
	rt, root := newCodeToolsRuntime(t)
	var b strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(root, "many.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := rt.readFileTest(context.Background(), ReadRequest{Path: "many.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if result["truncated"] != true || result["truncated_reason"] != "max_lines" {
		t.Fatalf("expected max_lines truncation, got %#v", result)
	}
	if result["start_line"] != 1 || result["end_line"] != DefaultReadMaxLines {
		t.Fatalf("returned range = %v-%v, want 1-%d", result["start_line"], result["end_line"], DefaultReadMaxLines)
	}
	if result["next_start_line"] != DefaultReadMaxLines+1 {
		t.Fatalf("next_start_line = %v, want %d", result["next_start_line"], DefaultReadMaxLines+1)
	}
	if result["total_lines"] != 5001 {
		t.Fatalf("total_lines = %v, want 5001 (既有口径：尾部换行多计一行)", result["total_lines"])
	}
	if lines := strings.Count(result["content"].(string), "\n"); lines > DefaultReadMaxLines {
		t.Fatalf("content has %d newlines, want <= %d", lines, DefaultReadMaxLines)
	}
}

// 显式放大 max_bytes 表示要完整内容，此时不再被 2000 行截断（与 exec_command 规则一致）。
func TestReadFileLargerMaxBytesLiftsLineCap(t *testing.T) {
	rt, root := newCodeToolsRuntime(t)
	var b strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(root, "many.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	maxBytes := 1 << 20
	result, err := rt.readFileTest(context.Background(), ReadRequest{Path: "many.txt", MaxBytes: &maxBytes})
	if err != nil {
		t.Fatal(err)
	}
	if result["truncated"] != false {
		t.Fatalf("expected no truncation with 1MB budget, got %#v", result)
	}
	if result["end_line"] != 5001 {
		t.Fatalf("end_line = %v, want 5001 (既有口径：尾部换行多计一行)", result["end_line"])
	}
}

// 宽行文件应先撞字节上限并如实报告 max_bytes，不能被行数上限抢先误报。
func TestReadFileReportsBytesCapWhenBytesHitFirst(t *testing.T) {
	rt, root := newCodeToolsRuntime(t)
	var b strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&b, "row %04d %s\n", i, strings.Repeat("x", 60))
	}
	if err := os.WriteFile(filepath.Join(root, "wide.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := rt.readFileTest(context.Background(), ReadRequest{Path: "wide.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if result["truncated_reason"] != "max_bytes" {
		t.Fatalf("truncated_reason = %v, want max_bytes", result["truncated_reason"])
	}
	content := result["content"].(string)
	if len(content) > DefaultReadMaxBytes {
		t.Fatalf("returned %d bytes, want <= %d", len(content), DefaultReadMaxBytes)
	}
	if !strings.HasSuffix(content, "\n") {
		t.Fatalf("content should end on a complete line, got tail %q", content[len(content)-20:])
	}
	if result["end_line"].(int) >= DefaultReadMaxLines {
		t.Fatalf("bytes cap should stop well before %d lines, got end_line=%v", DefaultReadMaxLines, result["end_line"])
	}
}

// 行数上限在 start_line 偏移后仍按行数计，不会把后续页面读成空。
func TestReadFileLineCapWithStartLineOffset(t *testing.T) {
	rt, root := newCodeToolsRuntime(t)
	var b strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(root, "many.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	start := DefaultReadMaxLines + 1
	result, err := rt.readFileTest(context.Background(), ReadRequest{Path: "many.txt", StartLine: &start})
	if err != nil {
		t.Fatal(err)
	}
	if result["start_line"] != start || result["end_line"] != 2*DefaultReadMaxLines {
		t.Fatalf("returned range = %v-%v, want %d-%d", result["start_line"], result["end_line"], start, 2*DefaultReadMaxLines)
	}
	if !strings.HasPrefix(result["content"].(string), fmt.Sprintf("line %d\n", start)) {
		t.Fatalf("content should start at line %d, got %.20q", start, result["content"].(string))
	}
}

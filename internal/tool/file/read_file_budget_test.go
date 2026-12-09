package file

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/workspace"
)

// newRuntimeWithConfig 造一个注入指定运行时配置的 file Service。
func newRuntimeWithConfig(t *testing.T, cfg config.Config) (*Service, string) {
	t.Helper()
	root := t.TempDir()
	ws, err := workspace.New(root)
	if err != nil {
		t.Fatal(err)
	}
	service := New(func() config.Config { return cfg }, ws, func(context.Context, string) (string, string, func(), error) {
		return "", "", nil, os.ErrNotExist
	}, func(string, map[string]string) ([]string, error) {
		return os.Environ(), nil
	})
	return service, root
}

func writeLines(t *testing.T, root, name string, count int) {
	t.Helper()
	var b strings.Builder
	for i := 1; i <= count; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(root, name), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// 配置里的行数预算必须真的生效：默认 2000 行，调小后按新值截断。
func TestReadFileHonorsConfiguredLineBudget(t *testing.T) {
	cfg := config.Config{ReadMaxLines: 100, ReadMaxBytes: 50 * 1024}
	svc, root := newRuntimeWithConfig(t, cfg)
	writeLines(t, root, "many.txt", 5000)

	result, err := svc.readFileTest(context.Background(), ReadRequest{Path: "many.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if result["truncated"] != true || result["truncated_reason"] != "max_lines" {
		t.Fatalf("expected max_lines truncation, got %#v", result)
	}
	if result["end_line"] != 100 {
		t.Fatalf("end_line = %v, want the configured 100", result["end_line"])
	}
	if result["next_start_line"] != 101 {
		t.Fatalf("next_start_line = %v, want 101", result["next_start_line"])
	}
}

// 配置里的字节预算必须真的生效。
func TestReadFileHonorsConfiguredByteBudget(t *testing.T) {
	cfg := config.Config{ReadMaxLines: 2000, ReadMaxBytes: 1024}
	svc, root := newRuntimeWithConfig(t, cfg)
	writeLines(t, root, "many.txt", 5000)

	result, err := svc.readFileTest(context.Background(), ReadRequest{Path: "many.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if result["truncated"] != true || result["truncated_reason"] != "max_bytes" {
		t.Fatalf("expected max_bytes truncation, got %#v", result)
	}
	if got := len(result["content"].(string)); got > 1024 {
		t.Fatalf("content = %d bytes, want <= the configured 1024", got)
	}
}

// 没注入配置（或零值）时回退到内置默认值，不因配置缺失而失效。
func TestReadFileFallsBackToDefaultBudget(t *testing.T) {
	svc, root := newRuntimeWithConfig(t, config.Config{})
	writeLines(t, root, "many.txt", 5000)

	result, err := svc.readFileTest(context.Background(), ReadRequest{Path: "many.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if result["end_line"] != DefaultReadMaxLines {
		t.Fatalf("end_line = %v, want the built-in default %d", result["end_line"], DefaultReadMaxLines)
	}
}

// 显式放大 max_bytes 仍然取消行数限制（既有语义）：调用方要完整内容时
// 不该被行数悄悄削掉。
func TestReadFileExplicitMaxBytesStillDisablesLineCap(t *testing.T) {
	cfg := config.Config{ReadMaxLines: 100, ReadMaxBytes: 50 * 1024}
	svc, root := newRuntimeWithConfig(t, cfg)
	writeLines(t, root, "many.txt", 500)

	explicit := 200 * 1024
	result, err := svc.readFileTest(context.Background(), ReadRequest{Path: "many.txt", MaxBytes: &explicit})
	if err != nil {
		t.Fatal(err)
	}
	if result["truncated"] == true {
		t.Fatalf("explicit max_bytes must disable the line cap, got %#v", result)
	}
	if result["end_line"] != 501 {
		t.Fatalf("end_line = %v, want the whole file (501)", result["end_line"])
	}
}

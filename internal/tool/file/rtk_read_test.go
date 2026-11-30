package file

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/rtk"
	"github.com/uvwt/agentdock/internal/workspace"
)

// newRTKReadService 组装一个带运行时配置的文件服务，并写入待读取文件。
func newRTKReadService(t *testing.T, cfg config.Config, content string) (*Service, string) {
	t.Helper()
	root := t.TempDir()
	ws, err := workspace.New(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sample.go"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	service := New(func() config.Config { return cfg }, ws, nil, nil)
	return service, root
}

// stubRTKReadFilter 替换 rtk 调用点，测试不依赖本机是否装了 rtk。
func stubRTKReadFilter(t *testing.T, fn func(ctx context.Context, level, content string, extraEnv []string) (string, error)) {
	t.Helper()
	previous := rtkReadFilter
	rtkReadFilter = fn
	t.Cleanup(func() { rtkReadFilter = previous })
}

func TestReadFileSkipsRTKFilterWhenDisabled(t *testing.T) {
	called := false
	stubRTKReadFilter(t, func(context.Context, string, string, []string) (string, error) {
		called = true
		return "", nil
	})
	service, _ := newRTKReadService(t, config.Config{RTKReadEnabled: false}, "package main\n")
	result, err := service.ReadFile(context.Background(), ReadRequest{Path: "sample.go"})
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("rtk filter ran while the switch was disabled")
	}
	if _, ok := result["rtk_filtered"]; ok {
		t.Fatalf("result reports rtk_filtered while disabled: %#v", result)
	}
}

func TestReadFileAppliesRTKFilterWhenEnabled(t *testing.T) {
	var gotLevel, gotContent string
	var gotEnv []string
	stubRTKReadFilter(t, func(_ context.Context, level, content string, extraEnv []string) (string, error) {
		gotLevel = level
		gotContent = content
		gotEnv = extraEnv
		return "package main\n", nil
	})
	service, _ := newRTKReadService(t, config.Config{
		RTKReadEnabled: true,
		RTKReadLevel:   rtk.ReadLevelMinimal,
		AgentDockHome:  "/tmp/agentdock-home",
	}, "package main\n// 注释\nfunc main() {}\n")
	result, err := service.ReadFile(context.Background(), ReadRequest{Path: "sample.go"})
	if err != nil {
		t.Fatal(err)
	}
	if gotLevel != rtk.ReadLevelMinimal {
		t.Fatalf("filter level = %q, want %q", gotLevel, rtk.ReadLevelMinimal)
	}
	if !strings.Contains(gotContent, "// 注释") {
		t.Fatalf("filter did not receive the sliced content: %q", gotContent)
	}
	foundDB := false
	for _, item := range gotEnv {
		if item == "RTK_DB_PATH="+filepath.Join("/tmp/agentdock-home", "rtk-tracking.db") {
			foundDB = true
		}
	}
	if !foundDB {
		t.Fatalf("filter env misses RTK_DB_PATH: %v", gotEnv)
	}
	if result["content"].(string) != "package main\n" {
		t.Fatalf("content = %q, want filtered content", result["content"])
	}
	if result["rtk_filtered"] != true {
		t.Fatalf("result rtk_filtered = %v, want true", result["rtk_filtered"])
	}
	if result["rtk_level"] != rtk.ReadLevelMinimal {
		t.Fatalf("result rtk_level = %v, want %q", result["rtk_level"], rtk.ReadLevelMinimal)
	}
	if saved, ok := result["rtk_saved_bytes"].(int); !ok || saved <= 0 {
		t.Fatalf("result rtk_saved_bytes = %v, want positive int", result["rtk_saved_bytes"])
	}
}

func TestReadFileKeepsOriginalContentWhenRTKFilterFails(t *testing.T) {
	stubRTKReadFilter(t, func(context.Context, string, string, []string) (string, error) {
		return "", errors.New("rtk not installed")
	})
	original := "package main\n// 注释\n"
	service, _ := newRTKReadService(t, config.Config{RTKReadEnabled: true, RTKReadLevel: rtk.ReadLevelMinimal}, original)
	result, err := service.ReadFile(context.Background(), ReadRequest{Path: "sample.go"})
	if err != nil {
		t.Fatal(err)
	}
	if result["content"].(string) != original {
		t.Fatalf("content = %q, want original %q", result["content"], original)
	}
	if _, ok := result["rtk_filtered"]; ok {
		t.Fatalf("result reports rtk_filtered after a failed filter: %#v", result)
	}
}

func TestReadFileSkipsRTKFilterForNoneLevel(t *testing.T) {
	called := false
	stubRTKReadFilter(t, func(context.Context, string, string, []string) (string, error) {
		called = true
		return "", nil
	})
	service, _ := newRTKReadService(t, config.Config{RTKReadEnabled: true, RTKReadLevel: rtk.ReadLevelNone}, "package main\n")
	result, err := service.ReadFile(context.Background(), ReadRequest{Path: "sample.go"})
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("rtk filter ran for level none")
	}
	if _, ok := result["rtk_filtered"]; ok {
		t.Fatalf("result reports rtk_filtered for level none: %#v", result)
	}
}

func TestReadFileRTKFilterKeepsLineMetadataFromOriginal(t *testing.T) {
	stubRTKReadFilter(t, func(context.Context, string, string, []string) (string, error) {
		return "kept\n", nil
	})
	service, _ := newRTKReadService(t, config.Config{RTKReadEnabled: true, RTKReadLevel: rtk.ReadLevelMinimal}, "l1\nl2\nl3\nl4")
	result, err := service.ReadFile(context.Background(), ReadRequest{Path: "sample.go", StartLine: intPtr(2), EndLine: intPtr(3)})
	if err != nil {
		t.Fatal(err)
	}
	if result["start_line"] != 2 || result["end_line"] != 3 {
		t.Fatalf("line range = %v-%v, want 2-3", result["start_line"], result["end_line"])
	}
	if result["total_lines"] != 4 {
		t.Fatalf("total_lines = %v, want 4", result["total_lines"])
	}
}

func intPtr(value int) *int {
	return &value
}

// TestReadFileRTKFilterWithRealBinary 走真实的 rtk 二进制，验证端到端行为。
// 本机没装 rtk 时跳过。
func TestReadFileRTKFilterWithRealBinary(t *testing.T) {
	if rtk.Binary() == "" {
		t.Skip("rtk binary not available")
	}
	service, _ := newRTKReadService(t, config.Config{
		RTKReadEnabled: true,
		RTKReadLevel:   rtk.ReadLevelMinimal,
	}, "package main\n\n// 中文注释应当被过滤掉\nfunc main() {\n\tprintln(\"hi\")\n}\n")
	result, err := service.ReadFile(context.Background(), ReadRequest{Path: "sample.go"})
	if err != nil {
		t.Fatal(err)
	}
	content, _ := result["content"].(string)
	if !strings.Contains(content, "func main()") {
		t.Fatalf("filtered content lost the function body: %q", content)
	}
	if strings.Contains(content, "中文注释") {
		t.Fatalf("filtered content still carries the comment: %q", content)
	}
	if result["rtk_filtered"] != true {
		t.Fatalf("result rtk_filtered = %v, want true", result["rtk_filtered"])
	}
}

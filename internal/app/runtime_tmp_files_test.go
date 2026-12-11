package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/uvwt/agentdock/internal/observability"
)

func newTmpFilesTestRuntime(t *testing.T, retentionDays int) (*Runtime, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), ".agentdock")
	cfg := newSpillTestConfig(t, home, retentionDays)
	rt, err := NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return rt, filepath.Join(home, observability.TmpFilesDirName)
}

// 过期批量只删 command-output-*.txt（复用 spill 保留天数），
// other 类哪怕更旧也保留；新外挂保留。
// 注意写文件时间都取过去时刻，避开 NewRuntime 启动同步清理的窗口干扰——
// 启动清理用同样的 retention=7，先把过期文件放好后它会立刻删掉，
// 因此这里直接验证「启动后手动触发批量」的最终状态依然符合契约。
func TestRuntimeTmpFileCleanupExpiredDeletesOnlyExpiredSpills(t *testing.T) {
	rt, tmpDir := newTmpFilesTestRuntime(t, 7)
	defer func() {
		if err := rt.Close(); err != nil {
			t.Errorf("close runtime: %v", err)
		}
	}()

	now := time.Now()
	// 启动时的同步清理已跑过一轮；从此刻起放文件再触发批量，观察增量语义。
	expiredSpill := writeRuntimeSpillTestFile(t, tmpDir, "command-output-expired.txt", now.Add(-8*24*time.Hour))
	freshSpill := writeRuntimeSpillTestFile(t, tmpDir, "command-output-fresh.txt", now)
	oldOther := writeRuntimeSpillTestFile(t, tmpDir, "keep-me.txt", now.Add(-30*24*time.Hour))

	result, err := rt.RuntimeTmpFileCleanupExpired(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result["deleted"] != 1 {
		t.Fatalf("deleted = %v, want 1（只删过期的 command-output）", result["deleted"])
	}
	if _, err := os.Stat(expiredSpill); !os.IsNotExist(err) {
		t.Fatalf("expired spill should be deleted, stat err = %v", err)
	}
	for name, path := range map[string]string{"fresh spill": freshSpill, "old other": oldOther} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s must survive cleanup: %v", name, err)
		}
	}
}

func TestRuntimeTmpFilesListPreviewDelete(t *testing.T) {
	rt, tmpDir := newTmpFilesTestRuntime(t, 0)
	defer func() {
		if err := rt.Close(); err != nil {
			t.Errorf("close runtime: %v", err)
		}
	}()

	writeRuntimeSpillTestFile(t, tmpDir, "command-output-a.txt", time.Now())

	list, err := rt.RuntimeTmpFiles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if list["total_count"] != 1 || list["truncated"] != false {
		t.Fatalf("list = %v, want total_count=1 truncated=false", list)
	}

	preview, err := rt.RuntimeTmpFilePreview("command-output-a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if preview["kind"] != observability.TmpFileKindCommandOutput || preview["content"] != "spilled" {
		t.Fatalf("preview = %v, want command-output/spilled", preview)
	}

	deleted, err := rt.RuntimeTmpFileDelete("command-output-a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if deleted["action"] != "delete" || deleted["name"] != "command-output-a.txt" {
		t.Fatalf("deleted = %v, want delete/command-output-a.txt", deleted)
	}

	// 越界删除经 app 层仍是明确错误码，不漏到文件系统。
	if _, err := rt.RuntimeTmpFileDelete("../x.txt"); err == nil {
		t.Fatal("traversal delete must fail")
	} else if toolErr, ok := err.(*ToolError); !ok || toolErr.Code != observability.TmpFileErrInvalidName {
		t.Fatalf("traversal err = %v, want ToolError %s", err, observability.TmpFileErrInvalidName)
	}
}

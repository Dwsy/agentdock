package file

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTreeDirFDEngineListsFilteredEntries(t *testing.T) {
	if _, err := exec.LookPath("fd"); err != nil {
		t.Skip("fd is not installed")
	}
	service, root := newFileTestService(t)
	for path, content := range map[string]string{
		"visible.txt":          "visible",
		".hidden.txt":          "hidden",
		"nested/child.txt":     "child",
		"nested/deep/file.txt": "deep",
		"node_modules/skip.js": "skip",
	} {
		absolute := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(absolute, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	result, err := service.treeDirTest(context.Background(), map[string]any{"path": ".", "max_depth": 2, "max_entries": 100, "format": "entries"})
	if err != nil {
		t.Fatalf("tree_dir error = %v", err)
	}
	if result["engine"] != "fd" {
		t.Fatalf("engine = %#v, want fd", result["engine"])
	}
	paths := map[string]bool{}
	for _, entry := range result["entries"].([]map[string]any) {
		paths[entry["path"].(string)] = true
	}
	for _, expected := range []string{"visible.txt", "nested", "nested/child.txt", "nested/deep"} {
		if !paths[expected] {
			t.Fatalf("missing path %q in %#v", expected, paths)
		}
	}
	if paths[".hidden.txt"] || paths["nested/deep/file.txt"] || paths["node_modules"] {
		t.Fatalf("hidden, over-depth, or skipped path leaked: %#v", paths)
	}
}

func TestTreeDirFDHandlesDifferentlyCasedRoot(t *testing.T) {
	if _, err := exec.LookPath("fd"); err != nil {
		t.Skip("fd is not installed")
	}
	service, root := newFileTestService(t)
	actual := filepath.Join(root, "MixedCase")
	if err := os.Mkdir(actual, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "mixedcase")); os.IsNotExist(err) {
		t.Skip("test requires a case-insensitive filesystem")
	} else if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(actual, "visible.txt"), []byte("visible"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := service.TreeDir(t.Context(), TreeRequest{Path: "mixedcase", Format: TreeFormatEntries})
	if err != nil {
		t.Fatal(err)
	}
	entries := result["entries"].([]map[string]any)
	if result["engine"] != "fd" || len(entries) != 1 || entries[0]["path"] != "visible.txt" {
		t.Fatalf("tree_dir returned engine %v and entries %v, want fd and visible.txt", result["engine"], entries)
	}
}

func TestTreeDirReportsListingEngine(t *testing.T) {
	service, root := newFileTestService(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := service.treeDirTest(context.Background(), map[string]any{"path": "."})
	if err != nil {
		t.Fatal(err)
	}
	engine, _ := result["engine"].(string)
	if engine != "fd" && engine != "go_fallback" {
		t.Fatalf("engine = %#v, want fd or go_fallback", result["engine"])
	}
}

func TestTreeDirGoKernelKeepsPatternAndLimitSemantics(t *testing.T) {
	service, root := newFileTestService(t)
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "d.txt"), []byte("d"), 0o600); err != nil {
		t.Fatal(err)
	}
	request := TreeRequest{Path: ".", EntryType: "file", Patterns: []string{"*.txt"}}
	depth := 2
	request.MaxDepth = &depth
	maxEntries := 3
	request.MaxEntries = &maxEntries

	opts, err := parseTreeOptions(request)
	if err != nil {
		t.Fatal(err)
	}
	path, err := service.ws.ResolveExisting(".")
	if err != nil {
		t.Fatal(err)
	}

	// *.txt 单段语义不该匹配 sub/d.txt；这是回滚内核也必须保持的过滤契约。
	exact, truncated, _, err := service.treeDirGo(context.Background(), path, opts)
	if err != nil {
		t.Fatalf("treeDirGo error = %v", err)
	}
	if truncated != false || len(exact) != 3 || exact[0]["path"] != "a.txt" || exact[2]["path"] != "c.txt" {
		t.Fatalf("exact entries = %#v (truncated=%v), want a.txt..c.txt untruncated", exact, truncated)
	}

	*request.MaxEntries = 2
	overflowOpts, err := parseTreeOptions(request)
	if err != nil {
		t.Fatal(err)
	}
	overflow, truncated, _, err := service.treeDirGo(context.Background(), path, overflowOpts)
	if err != nil {
		t.Fatalf("treeDirGo error = %v", err)
	}
	if truncated != true || len(overflow) != 2 {
		t.Fatalf("overflow entries = %#v (truncated=%v), want two entries and truncated=true", overflow, truncated)
	}
}

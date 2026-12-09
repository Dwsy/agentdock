package file

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderTreeNestsEntriesAndKeepsImplicitDirectories(t *testing.T) {
	entries := []map[string]any{
		{"path": "src/app/main.go", "type": "file"},
		{"path": "src/app/util.go", "type": "file"},
		{"path": "src/README.md", "type": "file"},
		{"path": "Makefile", "type": "file"},
	}
	want := "src/\n  app/\n    main.go\n    util.go\n  README.md\nMakefile\n"
	if got := renderTree(entries); got != want {
		t.Fatalf("tree =\n%s\nwant\n%s", got, want)
	}
}

func TestRenderTreeMarksDirectoriesAndKeepsEmptyDirectories(t *testing.T) {
	entries := []map[string]any{
		{"path": "empty", "type": "directory"},
		{"path": "nested/file.txt", "type": "file"},
	}
	want := "empty/\nnested/\n  file.txt\n"
	if got := renderTree(entries); got != want {
		t.Fatalf("tree =\n%s\nwant\n%s", got, want)
	}
}

func TestRenderTreeReturnsEmptyTextForNoEntries(t *testing.T) {
	if got := renderTree(nil); got != "" {
		t.Fatalf("tree = %q, want empty", got)
	}
}

func TestTreeDirDefaultsToTreeFormat(t *testing.T) {
	service, root := newFileTestService(t)
	for path, content := range map[string]string{
		"src/main.go":      "package main\n",
		"src/util/util.go": "package util\n",
		"README.md":        "docs\n",
	} {
		absolute := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(absolute, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	result, err := service.treeDirTest(context.Background(), map[string]any{"path": ".", "max_depth": 3})
	if err != nil {
		t.Fatalf("tree_dir error = %v", err)
	}
	if _, ok := result["entries"]; ok {
		t.Fatalf("tree format must not carry the entries array: %#v", result["entries"])
	}
	tree, _ := result["tree"].(string)
	want := "src/\n  util/\n    util.go\n  main.go\nREADME.md\n"
	if tree != want {
		t.Fatalf("tree =\n%s\nwant\n%s", tree, want)
	}
	if result["entry_count"] != 5 {
		t.Fatalf("entry_count = %#v, want 5", result["entry_count"])
	}
	if result["max_depth"] != 3 {
		t.Fatalf("max_depth = %#v, want 3", result["max_depth"])
	}
}

func TestTreeDirEntriesFormatKeepsStructuredMetadata(t *testing.T) {
	service, root := newFileTestService(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := service.treeDirTest(context.Background(), map[string]any{"path": ".", "format": "entries"})
	if err != nil {
		t.Fatalf("tree_dir error = %v", err)
	}
	if _, ok := result["tree"]; ok {
		t.Fatalf("entries format must not carry the tree text: %#v", result["tree"])
	}
	entries, ok := result["entries"].([]map[string]any)
	if !ok || len(entries) != 1 {
		t.Fatalf("entries = %#v", result["entries"])
	}
	if entries[0]["path"] != "a.txt" || entries[0]["size_bytes"] != int64(5) {
		t.Fatalf("entry = %#v", entries[0])
	}
}

func TestTreeDirRejectsUnknownFormat(t *testing.T) {
	service, _ := newFileTestService(t)
	if _, err := service.treeDirTest(context.Background(), map[string]any{"path": ".", "format": "yaml"}); err == nil {
		t.Fatal("tree_dir accepted an unknown format")
	}
}

// TestTreeDirTreeIsSmallerThanFlatEntries 固化「树比平铺省 token」这个前提：
// 同样的条目集合下，树文本必须明显短于结构化条目数组。
func TestTreeDirTreeIsSmallerThanFlatEntries(t *testing.T) {
	service, root := newFileTestService(t)
	for index := 0; index < 40; index++ {
		absolute := filepath.Join(root, "pkg", "sub", "file"+string(rune('a'+index%26))+".go")
		if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(absolute, []byte("package pkg\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entriesResult, err := service.treeDirTest(context.Background(), map[string]any{"path": ".", "max_depth": 3, "format": "entries"})
	if err != nil {
		t.Fatalf("tree_dir error = %v", err)
	}
	treeResult, err := service.treeDirTest(context.Background(), map[string]any{"path": ".", "max_depth": 3})
	if err != nil {
		t.Fatalf("tree_dir error = %v", err)
	}
	tree, _ := treeResult["tree"].(string)
	flatSize := 0
	for _, entry := range entriesResult["entries"].([]map[string]any) {
		flatSize += len(entry["path"].(string)) + 120
	}
	if len(tree) >= flatSize {
		t.Fatalf("tree (%d bytes) should be smaller than flat entries (~%d bytes)", len(tree), flatSize)
	}
	if !strings.Contains(tree, "pkg/") {
		t.Fatalf("tree = %q, want the shared directory prefix rendered once", tree)
	}
}

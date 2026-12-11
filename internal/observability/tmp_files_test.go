package observability

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTmpTestFile(t *testing.T, dir, name string, content []byte, modTime time.Time) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
	return path
}

func expectTmpFileCode(t *testing.T, err error, code string) {
	t.Helper()
	var domain *TmpFileError
	if !errors.As(err, &domain) {
		t.Fatalf("err = %v (%T), want TmpFileError %s", err, err, code)
	}
	if domain.Code != code {
		t.Fatalf("code = %s, want %s (message: %s)", domain.Code, code, domain.Message)
	}
}

func TestListTmpFilesClassifiesSortsAndTotals(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeTmpTestFile(t, dir, "command-output-a.txt", []byte(strings.Repeat("a", 300)), now.Add(-time.Hour))
	writeTmpTestFile(t, dir, "notes.txt", []byte(strings.Repeat("b", 100)), now)
	writeTmpTestFile(t, dir, "command-output-b.log", []byte(strings.Repeat("c", 200)), now)
	writeTmpTestFile(t, dir, "big.bin", []byte(strings.Repeat("d", 400)), now)
	// 子目录与符号链接不在列表内（只给直下普通文件）。
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTmpTestFile(t, dir, "subdir/inner.txt", []byte("inner"), now)
	if err := os.Symlink(filepath.Join(dir, "notes.txt"), filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}

	list, err := ListTmpFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if list.TotalCount != 4 || list.TotalBytes != 1000 || list.Truncated {
		t.Fatalf("list = %+v, want count=4 bytes=1000 truncated=false", list)
	}
	wantOrder := []struct {
		name string
		kind string
	}{
		{"big.bin", TmpFileKindOther},
		{"command-output-a.txt", TmpFileKindCommandOutput},
		{"command-output-b.log", TmpFileKindOther}, // 同前缀非 .txt：不属于外挂写入方
		{"notes.txt", TmpFileKindOther},
	}
	if len(list.Files) != len(wantOrder) {
		t.Fatalf("files = %d, want %d", len(list.Files), len(wantOrder))
	}
	for i, want := range wantOrder {
		if list.Files[i].Name != want.name || list.Files[i].Kind != want.kind {
			t.Fatalf("files[%d] = %s/%s, want %s/%s", i, list.Files[i].Name, list.Files[i].Kind, want.name, want.kind)
		}
	}
}

func TestListTmpFilesTruncatesAtLimit(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	total := TmpFileListLimit + 5
	for i := 0; i < total; i++ {
		// 大小递增：最大的 5 个必须留在返回里（按 size 倒序取前 N）。
		writeTmpTestFile(t, dir, fmt.Sprintf("f-%04d.txt", i), []byte(strings.Repeat("x", i+1)), now)
	}
	list, err := ListTmpFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !list.Truncated || list.TotalCount != total || len(list.Files) != TmpFileListLimit {
		t.Fatalf("list count=%d files=%d truncated=%v, want %d/%d/true",
			list.TotalCount, len(list.Files), list.Truncated, total, TmpFileListLimit)
	}
	if list.Files[0].Name != fmt.Sprintf("f-%04d.txt", total-1) {
		t.Fatalf("largest file first = %s, want f-%04d.txt", list.Files[0].Name, total-1)
	}
}

func TestListTmpFilesMissingDirReturnsEmpty(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-tmp-here")
	list, err := ListTmpFiles(missing)
	if err != nil {
		t.Fatal(err)
	}
	if list.TotalCount != 0 || list.TotalBytes != 0 || len(list.Files) != 0 || list.Truncated {
		t.Fatalf("missing dir list = %+v, want empty", list)
	}
}

func TestReadTmpFilePreviewTruncatesLongText(t *testing.T) {
	dir := t.TempDir()
	content := []byte(strings.Repeat("0123456789", TmpFilePreviewMaxBytes/10+100)) // >64KiB
	writeTmpTestFile(t, dir, "command-output-long.txt", content, time.Now())

	preview, err := ReadTmpFilePreview(dir, "command-output-long.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Truncated || len(preview.Content) != TmpFilePreviewMaxBytes {
		t.Fatalf("preview truncated=%v len=%d, want true/%d", preview.Truncated, len(preview.Content), TmpFilePreviewMaxBytes)
	}
	if preview.Kind != TmpFileKindCommandOutput {
		t.Fatalf("kind = %s, want %s", preview.Kind, TmpFileKindCommandOutput)
	}
}

func TestReadTmpFilePreviewRejectsBinaryAndTraversal(t *testing.T) {
	dir := t.TempDir()
	writeTmpTestFile(t, dir, "data.bin", []byte{0x7f, 0x00, 0x01, 0x02}, time.Now())

	_, err := ReadTmpFilePreview(dir, "data.bin")
	expectTmpFileCode(t, err, TmpFileErrBinary)

	for _, name := range []string{"../secret.txt", "a/b.txt", "/etc/passwd", "..", ".", "", "sub\\win.txt"} {
		_, err := ReadTmpFilePreview(dir, name)
		expectTmpFileCode(t, err, TmpFileErrInvalidName)
	}

	_, err = ReadTmpFilePreview(dir, "missing.txt")
	expectTmpFileCode(t, err, TmpFileErrNotFound)
}

func TestReadTmpFilePreviewRejectsDirAndSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "adir"), 0o700); err != nil {
		t.Fatal(err)
	}
	target := writeTmpTestFile(t, dir, "real.txt", []byte("hello"), time.Now())
	outside := filepath.Join(filepath.Dir(dir), "outside-secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "alias.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	_, err := ReadTmpFilePreview(dir, "adir")
	expectTmpFileCode(t, err, TmpFileErrNotRegular)
	// 哪怕符号链接指向 tmp 内普通文件也拒绝：Lstat 只认普通文件本身。
	_, err = ReadTmpFilePreview(dir, "alias.txt")
	expectTmpFileCode(t, err, TmpFileErrNotRegular)
	_, err = ReadTmpFilePreview(dir, "escape.txt")
	expectTmpFileCode(t, err, TmpFileErrNotRegular)
}

func TestDeleteTmpFileGuardsTraversalDirAndSymlink(t *testing.T) {
	dir := t.TempDir()
	other := writeTmpTestFile(t, dir, "notes.txt", []byte("keep"), time.Now())
	spill := writeTmpTestFile(t, dir, "command-output-x.txt", []byte("spilled"), time.Now())
	sub := filepath.Join(dir, "adir")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	target := writeTmpTestFile(t, dir, "real.txt", []byte("hello"), time.Now())
	link := filepath.Join(dir, "alias.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	// 越界 / 目录 / 符号链接：一律拒绝并明确报错。
	_, err := DeleteTmpFile(dir, "../notes.txt")
	expectTmpFileCode(t, err, TmpFileErrInvalidName)
	_, err = DeleteTmpFile(dir, "adir")
	expectTmpFileCode(t, err, TmpFileErrNotRegular)
	_, err = DeleteTmpFile(dir, "alias.txt")
	expectTmpFileCode(t, err, TmpFileErrNotRegular)
	_, err = DeleteTmpFile(dir, "missing.txt")
	expectTmpFileCode(t, err, TmpFileErrNotFound)
	for _, path := range []string{other, target, link, sub} {
		if _, statErr := os.Lstat(path); statErr != nil {
			t.Fatalf("拒绝删除时不应动 %s: %v", path, statErr)
		}
	}

	// 正常删普通文件：返回元信息，other 类同样可由人工逐个删。
	deleted, err := DeleteTmpFile(dir, "command-output-x.txt")
	if err != nil {
		t.Fatal(err)
	}
	if deleted.Kind != TmpFileKindCommandOutput || deleted.Size != int64(len("spilled")) {
		t.Fatalf("deleted = %+v, want command-output/7", deleted)
	}
	if _, err := os.Stat(spill); !os.IsNotExist(err) {
		t.Fatalf("spill file should be gone, stat err = %v", err)
	}
	if _, err := DeleteTmpFile(dir, "notes.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatalf("other file should be gone after manual delete, stat err = %v", err)
	}
}

func TestDeleteTmpFileMissingDirNotFound(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-tmp-here")
	_, err := DeleteTmpFile(missing, "x.txt")
	expectTmpFileCode(t, err, TmpFileErrNotFound)
}

package manualllm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPrivacyModelDirPrefersReusableCopy 覆盖目录查找顺序：Magpie 已经下过一份
// 时直接复用，不再下一份；设了 XDG_CACHE_HOME 时按它找；都没有时才落到
// AgentDock 自己的缓存。
func TestPrivacyModelDirPrefersReusableCopy(t *testing.T) {
	useTinyModelFiles(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("MAGPIE_PORTABLE", "")

	magpieDir := filepath.Join(home, ".cache", "magpie", "astrlink-guard", privacyModelRevision[:12])
	writeFakeModel(t, magpieDir)

	dir, err := privacyModelDir("")
	if err != nil {
		t.Fatalf("privacyModelDir: %v", err)
	}
	if dir != magpieDir {
		t.Fatalf("a reusable Magpie copy must be used, got %q want %q", dir, magpieDir)
	}

	// XDG_CACHE_HOME 指向别处且那里有模型时，按 Magpie 的规则用它。
	xdg := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", xdg)
	xdgDir := filepath.Join(xdg, "magpie", "astrlink-guard", privacyModelRevision[:12])
	writeFakeModel(t, xdgDir)
	if dir, err = privacyModelDir(""); err != nil || dir != xdgDir {
		t.Fatalf("XDG_CACHE_HOME must win: %q %v", dir, err)
	}

	// 控制台指定的目录优先级最高，即使那里还没文件。
	specified := filepath.Join(t.TempDir(), "models")
	if dir, err = privacyModelDir(specified); err != nil || dir != specified {
		t.Fatalf("the configured folder must win: %q %v", dir, err)
	}
}

// TestPrivacyModelDirFallsBackToOwnCache 覆盖一份都没有时下载落点：不写 Magpie
// 的缓存，落在 AgentDock 自己的目录里。
func TestPrivacyModelDirFallsBackToOwnCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("MAGPIE_PORTABLE", "")
	dir, err := privacyModelDir("")
	if err != nil {
		t.Fatalf("privacyModelDir: %v", err)
	}
	want := filepath.Join(home, ".cache", "magpie", "astrlink-guard", privacyModelRevision[:12])
	if dir != want {
		t.Fatalf("an empty install should point at Magpie's cache first (shared copy): %q want %q", dir, want)
	}
	target, err := (&privacyService{}).downloadTarget()
	if err != nil {
		t.Fatalf("downloadTarget: %v", err)
	}
	if !strings.Contains(target, filepath.Join(".cache", "agentdock")) {
		t.Fatalf("a fresh download belongs in AgentDock's own cache: %q", target)
	}
}

// TestDownloadVerifiesAndSkipsCompleteFiles 覆盖下载本身：源站给对的字节就落盘，
// 校验通过；已存在的完整文件不再重下；内容对不上时整次失败，且不留半份文件。
func TestDownloadVerifiesAndSkipsCompleteFiles(t *testing.T) {
	useTinyModelFiles(t)
	var fetched int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched++
		name := filepath.Base(r.URL.Path)
		for _, file := range privacyModelFiles {
			if file.name == name {
				_, _ = w.Write(modelBytes(file.name))
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	withTestModelSource(t, server.URL)

	dir := t.TempDir()
	p := newPrivacyService(PrivacyOptions{StateDir: t.TempDir(), Enabled: true})
	t.Cleanup(p.close)
	p.downloadFiles(context.Background(), dir)
	if err := p.download.state().Error; err != "" {
		t.Fatalf("download failed: %s", err)
	}
	if !privacyModelFilesPresent(dir) {
		t.Fatal("expected every file to land")
	}
	for _, file := range privacyModelFiles {
		if !privacyFileMatches(filepath.Join(dir, file.name), file.size, file.hash) {
			t.Fatalf("%s did not verify", file.name)
		}
	}

	// 完整的一份不再重下。
	fetched = 0
	p.downloadFiles(context.Background(), dir)
	if fetched != 0 {
		t.Fatalf("complete files must not be fetched again, got %d requests", fetched)
	}

	// 内容被改过：校验失败，原名文件不出现。
	server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tampered"))
	}))
	t.Cleanup(server2.Close)
	withTestModelSource(t, server2.URL)
	broken := t.TempDir()
	p.downloadFiles(context.Background(), broken)
	if err := p.download.state().Error; err == "" {
		t.Fatal("a tampered download must fail")
	}
	for _, file := range privacyModelFiles {
		if _, err := os.Stat(filepath.Join(broken, file.name)); err == nil {
			t.Fatalf("%s must not be left behind after a failed check", file.name)
		}
	}
}

// modelBytes 是测试用的假权重：内容由文件名决定，几 KB 就够了。
func modelBytes(name string) []byte {
	return []byte("fake-weights:" + name + ":" + strings.Repeat("x", 64))
}

// writeFakeModel 只写文件、大小对得上，不保证哈希：够目录探测用了。
func writeFakeModel(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, file := range privacyModelFiles {
		// 稀疏文件：大小对，内容不重要，这里不加载模型。
		f, err := os.Create(filepath.Join(dir, file.name))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(file.size); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
}

// withTestModelSource 把下载源临时指向测试服务器。
func withTestModelSource(t *testing.T, base string) {
	t.Helper()
	previous := privacyModelSource
	privacyModelSource = base
	t.Cleanup(func() { privacyModelSource = previous })
}

// useTinyModelFiles 把清单换成小文件，测试只跑流程，不搬 37 MB。
func useTinyModelFiles(t *testing.T) {
	t.Helper()
	previous := privacyModelFiles
	for i := range privacyModelFiles {
		body := modelBytes(privacyModelFiles[i].name)
		sum := sha256.Sum256(body)
		privacyModelFiles[i].size = int64(len(body))
		privacyModelFiles[i].hash = hex.EncodeToString(sum[:])
	}
	t.Cleanup(func() { privacyModelFiles = previous })
}

var _ = fmt.Sprint

// TestDownloadSkipsWhenMagpieAlreadyHasTheModel 覆盖「复用 Magpie 的模型」：Magpie
// 的缓存里已经有一份完整的，目录解析直接指向它，下载也不会再拉一遍；只有两份都
// 没有时才真的去下载。
func TestDownloadSkipsWhenMagpieAlreadyHasTheModel(t *testing.T) {
	useTinyModelFiles(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("MAGPIE_PORTABLE", "")

	magpieDir := filepath.Join(home, ".cache", "magpie", "astrlink-guard", privacyModelRevision[:12])
	writeCompleteModel(t, magpieDir)

	p := newPrivacyService(PrivacyOptions{StateDir: t.TempDir(), Enabled: true})
	t.Cleanup(p.close)
	status := p.modelStatus(p.currentSettings())
	if !status.Installed || status.Dir != magpieDir {
		t.Fatalf("Magpie's copy must be reused: %+v", status)
	}

	fetched := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched++
		_, _ = w.Write(modelBytes(filepath.Base(r.URL.Path)))
	}))
	t.Cleanup(server.Close)
	withTestModelSource(t, server.URL)
	p.downloadFiles(context.Background(), magpieDir)
	if fetched != 0 {
		t.Fatalf("a complete copy must not be downloaded again, got %d requests", fetched)
	}
}

// writeCompleteModel 写一份大小与哈希都对的模型。
func writeCompleteModel(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, file := range privacyModelFiles {
		if err := os.WriteFile(filepath.Join(dir, file.name), modelBytes(file.name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

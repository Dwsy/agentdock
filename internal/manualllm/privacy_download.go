package manualllm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// 模型的下载：文件清单、来源与进度。文件清单与校验值固定在上游发布的 revision
// 上，下载的每一份都按它核对；核对不过就当下载失败，绝不加载来源不明的权重。

const privacyDownloadIdle = 30 * time.Second

// privacyModelSource 是模型的下载源（上游 revision 下 int8/ 这一层）。它是变量
// 只为一件事：测试指向本地服务器，跑一遍真实的下载与校验流程。
var privacyModelSource = "https://huggingface.co/QuantumNous/astrlink-guard/resolve/" + privacyModelRevision

// privacyDownload 是一次下载的状态：进度按已落盘的字节数算，取消与失败都记在
// 这里，控制台据此渲染。
type privacyDownload struct {
	mu      sync.Mutex
	running bool
	done    int64
	total   int64
	err     error
	dir     string
	cancel  context.CancelFunc
}

// privacyDownloadState 是对外的一份快照。
type PrivacyDownloadState struct {
	Running bool   `json:"running"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Dir     string `json:"dir,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (d *privacyDownload) state() PrivacyDownloadState {
	d.mu.Lock()
	defer d.mu.Unlock()
	state := PrivacyDownloadState{Running: d.running, Done: d.done, Total: d.total, Dir: d.dir}
	if d.err != nil {
		state.Error = d.err.Error()
	}
	return state
}

func (d *privacyDownload) setRunning(dir string, total int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.running, d.done, d.err, d.dir = true, 0, nil, dir
	d.total = total
}

func (d *privacyDownload) add(n int64) {
	d.mu.Lock()
	d.done += n
	d.mu.Unlock()
}

func (d *privacyDownload) finish(err error) {
	d.mu.Lock()
	d.running = false
	d.err = err
	if err != nil {
		d.done = 0
	}
	d.mu.Unlock()
}

// StartDownload 在后台下载 AstrLink Guard。已有的文件按大小与 SHA-256 检验后
// 跳过，所以中途失败后再点一次会接着下。
//
// 下载落在 AgentDock 自己的缓存里，不写 Magpie 的目录；已经有一份能用的（比如
// Magpie 下过）就不重复下载。
func (c *PrivacyConsole) StartDownload(ctx context.Context) PrivacyDownloadState {
	if state := c.DownloadState(); state.Running {
		return state
	}
	target, err := c.service.downloadTarget()
	if err != nil {
		c.service.download.finish(err)
		return c.DownloadState()
	}
	runCtx, cancel := context.WithCancel(c.service.ctx)
	c.service.download.mu.Lock()
	c.service.download.cancel = cancel
	c.service.download.mu.Unlock()
	go func() {
		defer cancel()
		c.service.downloadFiles(runCtx, target)
	}()
	// 目录探测的那一瞬还没开始落盘，直接回一份"正在准备"。
	return c.DownloadState()
}

// CancelDownload 停掉正在进行的下载；已经落盘的文件保留，下次接着下。
func (c *PrivacyConsole) CancelDownload() PrivacyDownloadState {
	c.service.download.mu.Lock()
	cancel := c.service.download.cancel
	c.service.download.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return c.DownloadState()
}

// DownloadState 返回下载进度。
func (c *PrivacyConsole) DownloadState() PrivacyDownloadState {
	return c.service.download.state()
}

// downloadTarget 选一个可写的落点：优先 AgentDock 自己的缓存，若控制台设置了
// 模型目录则用它。
func (p *privacyService) downloadTarget() (string, error) {
	if configured := p.currentSettings().ModelDir; configured != "" {
		return filepath.Join(configured, "astrlink-guard", privacyModelRevision[:12]), nil
	}
	root, err := downloadRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "astrlink-guard", privacyModelRevision[:12]), nil
}

// downloadFiles 下载缺的文件，每一份都校验大小与 SHA-256。任何一份不对就整次
// 失败：半套权重没有意义，且会被加载时的校验挡下。
func (p *privacyService) downloadFiles(ctx context.Context, dir string) {
	var total int64
	for _, file := range privacyModelFiles {
		total += file.size
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		p.download.finish(err)
		return
	}
	p.download.setRunning(dir, total)
	client := &http.Client{Timeout: privacyDownloadIdle}
	for _, file := range privacyModelFiles {
		if err := ctx.Err(); err != nil {
			p.download.finish(err)
			return
		}
		path := filepath.Join(dir, file.name)
		if privacyFileMatches(path, file.size, file.hash) {
			p.download.add(file.size)
			continue
		}
		if err := fetchPrivacyFile(ctx, client, privacyModelFileURL(file.name), path, file, p.download.add); err != nil {
			p.download.finish(err)
			return
		}
	}
	p.download.finish(nil)
}

func privacyModelFileURL(name string) string {
	return privacyModelSource + "/int8/" + name
}

// privacyFileMatches 校验一份已存在的文件：大小对且 SHA-256 对才算数。
func privacyFileMatches(path string, size int64, hash string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, io.LimitReader(file, size+1)); err != nil {
		return false
	}
	return hex.EncodeToString(digest.Sum(nil)) == hash
}

// fetchPrivacyFile 下到临时文件再改名，校验通过才落到名字上：中途失败不会留下
// 一份看起来能用的权重。
func fetchPrivacyFile(ctx context.Context, client *http.Client, url, path string, file pinnedFile, progressed func(int64)) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("download %s: %w", file.name, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", file.name, response.Status)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), file.name+".part-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	digest := sha256.New()
	copied, copyErr := io.Copy(io.MultiWriter(temp, digest, progressWriter{progressed}), io.LimitReader(response.Body, file.size+1))
	closeErr := temp.Close()
	if copyErr != nil {
		return fmt.Errorf("download %s: %w", file.name, copyErr)
	}
	if closeErr != nil {
		return closeErr
	}
	if copied != file.size || hex.EncodeToString(digest.Sum(nil)) != file.hash {
		return fmt.Errorf("download %s: SHA-256 mismatch", file.name)
	}
	return os.Rename(tempPath, path)
}

// progressWriter 把写出去的字节数报给下载状态。
type progressWriter struct{ add func(int64) }

func (w progressWriter) Write(b []byte) (int, error) {
	if w.add != nil {
		w.add(int64(len(b)))
	}
	return len(b), nil
}

package manualllm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/uvwt/agentdock/internal/pii/guard"
)

const (
	privacyModelRevision = "7216b6a3b897ef903d4b1ba367ae6fb95b0fa5e4"
	privacyPieceBytes    = 12 << 10
	privacyPieceOverlap  = 1 << 10
)

type privacySpan struct {
	start, end int
	label      string
	score      float64
}

type privacyDetector interface {
	find(context.Context, []string) ([][]privacySpan, error)
}

type privacyModel struct {
	dir       string
	threshold float64
	turn      chan struct{}
	model     *guard.Model
}

func newPrivacyModel(dir string) *privacyModel {
	return &privacyModel{dir: dir, threshold: guard.MinScore, turn: make(chan struct{}, 1)}
}

// configure applies the console's model directory and threshold. Changing the
// directory drops the loaded model so the next find reloads from the new one.
func (m *privacyModel) configure(dir string, threshold float64) {
	m.turn <- struct{}{}
	defer func() { <-m.turn }()
	if dir != m.dir {
		m.dir, m.model = dir, nil
	}
	if threshold >= guard.Floor && threshold <= 1 {
		m.threshold = threshold
	}
}

// privacyModelDir 是模型文件应当在的目录，查找顺序与 Magpie 一致：
//
//  1. 控制台（或 AGENTDOCK_MANUAL_LLM_PRIVACY_MODEL_DIR）指定的目录；
//  2. Magpie 的缓存目录 —— 用户在 Magpie 里点过下载，AgentDock 直接复用，
//     不必再下一份；
//  3. AgentDock 自己的缓存目录 —— 用户在 AgentDock 控制台里下载时落在这里，
//     不去写 Magpie 的缓存。
//
// Magpie 的缓存根遵循它自己的规则：可移植安装用 <portable>/cache，设了绝对的
// XDG_CACHE_HOME 用它，否则 ~/.cache/magpie。
func privacyModelDir(override string) (string, error) {
	if override != "" {
		if !filepath.IsAbs(override) {
			return "", fmt.Errorf("AstrLink Guard model directory must be absolute")
		}
		return override, nil
	}
	for _, root := range privacyModelRoots() {
		dir := filepath.Join(root, "astrlink-guard", privacyModelRevision[:12])
		if privacyModelFilesPresent(dir) {
			return dir, nil
		}
	}
	roots := privacyModelRoots()
	if len(roots) == 0 {
		return "", fmt.Errorf("locate AstrLink Guard cache: no home directory")
	}
	// 还没有任何一份：优先落在 Magpie 的缓存里，与它共用一份。
	return filepath.Join(roots[0], "astrlink-guard", privacyModelRevision[:12]), nil
}

// privacyModelRoots 是依次查找模型的根目录，按优先级排列。第一项是 Magpie 的
// 缓存根（与 Magpie 共用），最后一项是 AgentDock 自己的。
func privacyModelRoots() []string {
	var roots []string
	if home, err := os.UserHomeDir(); err == nil {
		if portable := strings.TrimSpace(os.Getenv("MAGPIE_PORTABLE")); portable != "" && filepath.IsAbs(portable) {
			roots = append(roots, filepath.Join(portable, "cache"))
		} else if cache := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); filepath.IsAbs(cache) {
			roots = append(roots, filepath.Join(cache, "magpie"))
		} else {
			roots = append(roots, filepath.Join(home, ".cache", "magpie"))
		}
		roots = append(roots, filepath.Join(home, ".cache", "agentdock"))
	}
	return roots
}

// downloadRoot 是 AgentDock 自己下载模型时用的目录：不写 Magpie 的缓存，避免
// 两个程序的清理互相踩到。
func downloadRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate the download folder: %w", err)
	}
	return filepath.Join(home, ".cache", "agentdock"), nil
}

// privacyModelFilesPresent 报告目录里的三个文件是否都在、大小是否对得上。
// 只 stat，不读内容：加载时才做 SHA-256 校验。
func privacyModelFilesPresent(dir string) bool {
	for _, file := range privacyModelFiles {
		info, err := os.Stat(filepath.Join(dir, file.name))
		if err != nil || !info.Mode().IsRegular() || info.Size() != file.size {
			return false
		}
	}
	return true
}

// pinnedFile 是模型的一份文件，大小与 SHA-256 都固定在上游发布的 revision 上。
type pinnedFile struct {
	name string
	size int64
	hash string
}

// QuantumNous/astrlink-guard int8/ at privacyModelRevision, as pinned by Magpie.
var privacyModelFiles = [...]pinnedFile{
	{"model_int8.onnx", 330781, "0a070d3113615e33ba3b84d6bd486f663a377c04c4b056e7381732179f51832a"},
	{"model_int8.onnx_data", 37124608, "0ba34216ceead01e0ae2dfd8e46d52b67e7aee80b04f722d9b758613a91c0067"},
	{"tokenizer.json", 1502881, "0cf3b235ef125658015a6c8026a5fe6f28088bf825101a990ec18a10200feef4"},
}

// modelStatus 报告本地模型是否就位。它只做 stat 与大小核对，不加载模型：控制台
// 的一次刷新不该把 37 MB 的推理负载读进内存。
func (p *privacyService) modelStatus(settings PrivacySettings) PrivacyModelStatus {
	dir, err := privacyModelDir(p.modelDir(settings))
	status := PrivacyModelStatus{Dir: dir, Threshold: settings.Threshold, Revision: privacyModelRevision}
	if settings.Threshold < guard.Floor || settings.Threshold > 1 {
		status.Threshold = privacyDefaultScore
	}
	if err != nil {
		status.Error = errPrivacy.Error()
		return status
	}
	status.Installed = true
	for _, file := range privacyModelFiles {
		info, err := os.Stat(filepath.Join(dir, file.name))
		if err != nil || !info.Mode().IsRegular() || info.Size() != file.size {
			status.Installed = false
			status.Missing = append(status.Missing, file.name)
		}
	}
	return status
}

func loadPinnedPrivacyModel(dir string) (*guard.Model, error) {
	// Load from the verified copies so changing the source after hashing cannot
	// change the loaded model or introduce precompiled accelerator artifacts.
	verified, err := os.MkdirTemp("", "agentdock-astrlink-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(verified)
	for _, file := range privacyModelFiles {
		if err := copyPinnedPrivacyFile(filepath.Join(dir, file.name), filepath.Join(verified, file.name), file.size, file.hash); err != nil {
			return nil, fmt.Errorf("verify AstrLink Guard %s: %w", file.name, err)
		}
	}
	return guard.LoadCPU(verified)
}

func copyPinnedPrivacyFile(src, dst string, size int64, hash string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != size {
		return fmt.Errorf("pinned file size or type mismatch")
	}
	input, err := os.Open(src)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	digest := sha256.New()
	copied, copyErr := io.Copy(io.MultiWriter(output, digest), io.LimitReader(input, size+1))
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if copied != size || hex.EncodeToString(digest.Sum(nil)) != hash {
		return fmt.Errorf("pinned SHA-256 mismatch")
	}
	return nil
}

func (m *privacyModel) find(ctx context.Context, texts []string) (result [][]privacySpan, err error) {
	select {
	case m.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-m.turn }()
	// Guard propagates failures in its inference workers to the caller.
	defer func() {
		if recover() != nil {
			result, err = nil, errPrivacy
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.model == nil {
		dir, err := privacyModelDir(m.dir)
		if err != nil {
			return nil, err
		}
		model, err := loadPinnedPrivacyModel(dir)
		if err != nil {
			return nil, fmt.Errorf("load AstrLink Guard: %w", err)
		}
		m.model = model
	}
	result = make([][]privacySpan, len(texts))
	for i, text := range texts {
		if !utf8.ValidString(text) {
			return nil, fmt.Errorf("AstrLink Guard requires valid UTF-8")
		}
		// Overlapping pieces retain context around boundaries and let canceled
		// requests release the model between bounded inference calls.
		for start := 0; start < len(text); {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			end := min(start+privacyPieceBytes, len(text))
			for end < len(text) && !utf8.RuneStart(text[end]) {
				end--
			}
			for _, span := range m.model.Find(text[start:end]) {
				if span.Score >= m.threshold {
					result[i] = append(result[i], privacySpan{
						start: start + span.Start, end: start + span.End,
						label: strings.ToUpper(span.Label), score: span.Score,
					})
				}
			}
			if end == len(text) {
				break
			}
			start = end - privacyPieceOverlap
			for !utf8.RuneStart(text[start]) {
				start++
			}
		}
	}
	return result, ctx.Err()
}

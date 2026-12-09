package taskstate

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// pathIndexCompactBytes 是索引文件的压缩阈值：超过后下一次加载会就地重写成
// 去重版本。去重后的行数才是真实规模，所以压一次就能长期稳住。
const pathIndexCompactBytes = 64 << 20

// pathIndexEntry 是索引文件的一行。这里刻意只存关联本身，不存时间与工具名：
// 索引回答的是「任务和这个路径有没有关系」，附带字段在压缩时只会成为负担。
type pathIndexEntry struct {
	TaskID string `json:"task_id"`
	Path   string `json:"path"`
}

// PathIndex 记录「任务 → 它改动过的文件 / 执行过命令的目录」。
//
// 为什么不直接查 trace：trace 归档按天 zstd 压缩，检索要逐条解压，成本随历史
// 线性上升（本机 traces 目录已有 598MB）。索引是一份独立的追加文件，只存
// 任务 ID 与路径，按文件反查任务时只读它。
type PathIndex struct {
	path string

	mu     sync.Mutex
	loaded bool
	// byPath 是归一化路径到任务 ID 集合的内存投影，加载时一次建好。
	byPath map[string]map[string]struct{}
	// seen 是进程内去重：同一个任务反复改同一个文件只追加一行。
	seen map[string]struct{}
}

// OpenPathIndex 打开（必要时创建）索引文件。空路径返回错误：调用方要么给
// 真实路径，要么根本不该创建索引。
func OpenPathIndex(path string) (*PathIndex, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("task path index file is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create task path index directory: %w", err)
	}
	return &PathIndex{
		path:   path,
		byPath: make(map[string]map[string]struct{}),
		seen:   make(map[string]struct{}),
	}, nil
}

// Record 追加一批路径关联。空任务 ID 或空路径直接跳过；同一进程内重复的
// (任务, 路径) 只写一次。写入失败只记日志：索引缺失不应该让工具调用失败。
func (idx *PathIndex) Record(taskID string, paths []string) {
	taskID = strings.TrimSpace(taskID)
	if idx == nil || taskID == "" || len(paths) == 0 {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	lines := make([]string, 0, len(paths))
	for _, raw := range paths {
		path := normalizeProjectPath(raw)
		if path == "" {
			continue
		}
		key := taskID + "\x00" + path
		if _, exists := idx.seen[key]; exists {
			continue
		}
		idx.seen[key] = struct{}{}
		encoded, err := json.Marshal(pathIndexEntry{TaskID: taskID, Path: path})
		if err != nil {
			continue
		}
		lines = append(lines, string(encoded))
	}
	if len(lines) == 0 {
		return
	}
	file, err := os.OpenFile(idx.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		slog.Warn("task path index append failed", "error", err, "path", idx.path)
		return
	}
	if _, err := file.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		slog.Warn("task path index write failed", "error", err, "path", idx.path)
	}
	if err := file.Close(); err != nil {
		slog.Warn("task path index close failed", "error", err, "path", idx.path)
	}
	// 内存投影基于旧快照，下一次查询重新加载。
	idx.loaded = false
}

// TasksForPath 返回与给定路径（片段）关联的任务 ID 集合。匹配规则是归一化后
// 的子串匹配：给目录能找到目录下的文件，给文件名能找到改过它的任务。
func (idx *PathIndex) TasksForPath(needle string) (map[string]struct{}, error) {
	if idx == nil {
		return nil, nil
	}
	needle = normalizeProjectPath(needle)
	if needle == "" {
		return nil, nil
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if err := idx.loadLocked(); err != nil {
		return nil, err
	}
	tasks := make(map[string]struct{})
	for path, taskIDs := range idx.byPath {
		if !strings.Contains(path, needle) {
			continue
		}
		for taskID := range taskIDs {
			tasks[taskID] = struct{}{}
		}
	}
	return tasks, nil
}

// loadLocked 在文件变化后重建内存投影。超过压缩阈值时顺带把文件重写成去重版本：
// 索引允许多次追加同一对 (任务, 路径)——去重只在加载时做，热路径上没有额外开销。
func (idx *PathIndex) loadLocked() error {
	if idx.loaded {
		return nil
	}
	file, err := os.Open(idx.path)
	if errors.Is(err, os.ErrNotExist) {
		idx.byPath = make(map[string]map[string]struct{})
		idx.loaded = true
		return nil
	}
	if err != nil {
		return fmt.Errorf("open task path index: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat task path index: %w", err)
	}
	byPath := make(map[string]map[string]struct{})
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var entry pathIndexEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		taskID := strings.TrimSpace(entry.TaskID)
		path := normalizeProjectPath(entry.Path)
		if taskID == "" || path == "" {
			continue
		}
		if byPath[path] == nil {
			byPath[path] = make(map[string]struct{})
		}
		byPath[path][taskID] = struct{}{}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read task path index: %w", err)
	}
	idx.byPath = byPath
	idx.loaded = true
	if info.Size() > pathIndexCompactBytes {
		idx.compactLocked()
	}
	return nil
}

// compactLocked 把索引重写成一份路径去重后的版本。失败只记日志，内存投影仍然
// 可用——压缩是空间整理，不是正确性前提。
func (idx *PathIndex) compactLocked() {
	var builder strings.Builder
	for path, taskIDs := range idx.byPath {
		for taskID := range taskIDs {
			encoded, err := json.Marshal(pathIndexEntry{TaskID: taskID, Path: path})
			if err != nil {
				continue
			}
			builder.Write(encoded)
			builder.WriteByte('\n')
		}
	}
	tmp := idx.path + ".compact"
	if err := os.WriteFile(tmp, []byte(builder.String()), 0o600); err != nil {
		slog.Warn("task path index compact failed", "error", err, "path", idx.path)
		return
	}
	if err := os.Rename(tmp, idx.path); err != nil {
		slog.Warn("task path index compact rename failed", "error", err, "path", idx.path)
	}
}

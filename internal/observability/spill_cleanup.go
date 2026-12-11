package observability

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SpillCleanupInterval 是命令输出外挂文件清理的检查节奏，与 TraceStore
// 的过期清理同为 6 小时（见 TraceStore.flushLoop）。
const SpillCleanupInterval = 6 * time.Hour

// spillFilePatternPrefix 是命令外挂文件的命名前缀，写入方见
// tool/command 的 attachSpilledOutput（os.CreateTemp(dir, "command-output-*.txt")）。
const spillFilePatternPrefix = "command-output-"

// CleanupExpiredSpillOutputs 删除 dir 下 ModTime 超过 retention 天数的
// command-output-*.txt 外挂文件，返回实际删除的文件数与释放的字节数。
//
// retentionDays<=0 表示永久保留、直接跳过（不扫描、不删除、不打日志），
// 与 AGENTDOCK_TRACE_RETENTION_DAYS 的 0=永久保留语义一致。
// dir 不存在时静默返回 (0, 0)——外挂写入方自己建目录，这里不越界建目录。
// 单个文件删除失败只记 slog.Warn 并继续；扫描失败返回已删除的计数与错误。
// scanned 只统计文件名匹配的候选文件数量，不含非匹配文件与目录。
func CleanupExpiredSpillOutputs(dir string, retentionDays int) (deleted int, freedBytes int64, err error) {
	if retentionDays <= 0 || strings.TrimSpace(dir) == "" {
		return 0, 0, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, 0, nil
		}
		return 0, 0, err
	}

	cutoff := time.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour)
	scanned := 0
	for _, entry := range entries {
		if entry.IsDir() || !isSpilledOutputFile(entry.Name()) {
			continue
		}
		scanned++
		info, infoErr := entry.Info()
		if infoErr != nil {
			slog.Warn("stat spilled command output", "path", filepath.Join(dir, entry.Name()), "error", infoErr)
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if removeErr := os.Remove(path); removeErr != nil {
			slog.Warn("remove expired spilled command output", "path", path, "error", removeErr)
			continue
		}
		deleted++
		freedBytes += info.Size()
	}
	slog.Info("expired spilled command outputs cleanup",
		"dir", dir,
		"scanned", scanned,
		"deleted", deleted,
		"freed_bytes", freedBytes,
		"retention_days", retentionDays,
	)
	return deleted, freedBytes, nil
}

func isSpilledOutputFile(name string) bool {
	return strings.HasPrefix(name, spillFilePatternPrefix) && strings.HasSuffix(name, ".txt")
}

// RunSpillCleanupLoop 在 ctx 取消前每 interval 执行一次外挂文件清理。
// 启动时的那次由调用方在拉起本循环前同步执行（与 TraceStore 启动即
// cleanupExpired 的节奏一致），这里只负责后续的周期检查。
// interval<=0 时退化为不启动任何 goroutine，直接返回已关闭的 done 通道。
func RunSpillCleanupLoop(ctx context.Context, dir string, retentionDays int, interval time.Duration) (done <-chan struct{}) {
	if ctx == nil || interval <= 0 {
		closed := make(chan struct{})
		close(closed)
		return closed
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, _, err := CleanupExpiredSpillOutputs(dir, retentionDays); err != nil {
					slog.Warn("spilled command output cleanup failed", "dir", dir, "retention_days", retentionDays, "error", err)
				}
			}
		}
	}()
	return finished
}

package observability

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

// 归档只压「整天不再写入」的历史文件：今天的文件仍在追加，
// 压缩它会让 appendTraceArchive 的偏移语义失效。
const (
	// traceArchiveZstdExt 追加在完整日文件名之后：2020-01-01.jsonl.zst。
	traceArchiveZstdExt = ".zst"
	// traceArchiveZstdSuffix 是归档文件的完整扩展名，用于识别压缩日文件。
	traceArchiveZstdSuffix = ".jsonl" + traceArchiveZstdExt
	// traceArchiveBlobBytes 是单次查询里解压后日文件常驻内存的上限。
	// 查询按新到旧遍历，跨天时会来回切换文件，超限后丢弃旧 blob。
	traceArchiveBlobBytes = 96 << 20
	// traceArchiveMaxBlobBytes 是单个日文件解压后的硬上限。超过它说明
	// 落盘体积已经异常，宁可读不出这一天的记录也不要撑爆进程内存。
	traceArchiveMaxBlobBytes = 512 << 20
)

func isTraceArchiveName(name string) bool {
	return strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, traceArchiveZstdSuffix)
}

func isCompressedTraceName(name string) bool {
	return strings.HasSuffix(name, traceArchiveZstdSuffix)
}

// traceZstdReadCloser 把解码器和底层文件一起关闭，避免解压路径泄漏 fd。
type traceZstdReadCloser struct {
	decoder *zstd.Decoder
	file    *os.File
}

func (r *traceZstdReadCloser) Read(p []byte) (int, error) { return r.decoder.Read(p) }

func (r *traceZstdReadCloser) Close() error {
	r.decoder.Close()
	return r.file.Close()
}

// openTraceArchive 打开一个日文件，压缩文件返回解码流。调用方负责 Close。
func openTraceArchive(path string) (io.ReadCloser, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if !isCompressedTraceName(path) {
		return file, nil
	}
	decoder, err := zstd.NewReader(file)
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("open zstd trace file %s: %w", filepath.Base(path), err)
	}
	return &traceZstdReadCloser{decoder: decoder, file: file}, nil
}

// compressTraceArchive 把 path 压缩成 path+".zst" 并删除原文件。
// 先写同目录临时文件再 rename：中途被杀只会留下一个不被扫描命中的临时文件，
// 不会出现「原文件已删、压缩包不完整」的空洞。
func compressTraceArchive(path string) (returnErr error) {
	source, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, source.Close()) }()

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".trace-zstd-*")
	if err != nil {
		return fmt.Errorf("create trace archive temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		if err := os.Remove(tmpPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			returnErr = errors.Join(returnErr, fmt.Errorf("remove trace archive temp file: %w", err))
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set trace archive temp mode: %w", err)
	}

	// 归档是后台低频动作，用最高压缩率换磁盘：冷数据读少写更少。
	encoder, err := zstd.NewWriter(tmp, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
	if err != nil {
		_ = tmp.Close()
		return fmt.Errorf("create zstd encoder: %w", err)
	}
	if _, err := io.Copy(encoder, source); err != nil {
		_ = encoder.Close()
		_ = tmp.Close()
		return fmt.Errorf("compress trace file %s: %w", filepath.Base(path), err)
	}
	if err := encoder.Close(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("finish zstd frame: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync trace archive: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close trace archive temp file: %w", err)
	}
	target := path + traceArchiveZstdExt
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("rename trace archive: %w", err)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove uncompressed trace file %s: %w", filepath.Base(path), err)
	}
	return nil
}

// decompressTraceArchive 整文件解压到内存。limit 是解压后字节硬上限。
func decompressTraceArchive(path string, limit int64) ([]byte, error) {
	stream, err := openTraceArchive(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	data, err := io.ReadAll(io.LimitReader(stream, limit+1))
	if err != nil {
		return nil, fmt.Errorf("decompress trace file %s: %w", filepath.Base(path), err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("decompressed trace file %s exceeds %d bytes", filepath.Base(path), limit)
	}
	return data, nil
}

// archiveExpiredLocked 压缩早于归档阈值的日文件。调用方必须持有 s.mu 写锁：
// 改名要同步刷新内存索引，否则查询会指向已删除的明文文件。
func (s *TraceStore) archiveExpiredLocked() {
	if s.archiveAfter <= 0 || s.root == "" {
		return
	}
	cutoff := traceDay(time.Now().Add(-s.archiveAfter))
	compressed := false
	for _, dir := range []string{s.root, s.fullDir()} {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			slog.Warn("read trace archive for compression", "dir", dir, "error", err)
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".jsonl") || name >= cutoff {
				continue
			}
			if err := compressTraceArchive(filepath.Join(dir, name)); err != nil {
				slog.Warn("compress trace archive", "file", name, "error", err)
				continue
			}
			s.archive.rename(name, name+traceArchiveZstdExt)
			compressed = true
		}
	}
	if compressed {
		s.invalidateDiskBytes()
	}
}

package observability

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// JSONL remains the source of truth. The index stores only lookup offsets and
// fields used to skip unrelated lines during list and history queries.
type traceArchiveLocation struct {
	name   string
	offset int64
	length int
}

type traceArchiveRecord struct {
	traceArchiveLocation
	id             uint64
	tool           string
	taskID         string
	hasFileChanges bool
}

type traceArchive struct {
	// Replay order is by StartedAt, followed by new records in write order.
	// Cursors and detail use the independent ID order.
	legacy []*traceArchiveRecord
	byID   []*traceArchiveRecord
	full   map[uint64]traceArchiveLocation
}

func (a *traceArchive) add(record TraceRecord, location traceArchiveLocation) {
	entry := &traceArchiveRecord{
		traceArchiveLocation: location,
		id:                   record.ID,
		tool:                 record.Tool,
		taskID:               record.TaskID,
		hasFileChanges:       len(record.FileChanges) > 0,
	}
	a.legacy = append(a.legacy, entry)
	a.byID = append(a.byID, entry)
}

func (a *traceArchive) removeBefore(cutoff string) {
	keep := func(entries []*traceArchiveRecord) []*traceArchiveRecord {
		kept := entries[:0]
		for _, entry := range entries {
			if entry.name >= cutoff {
				kept = append(kept, entry)
			}
		}
		clear(entries[len(kept):])
		return kept
	}
	a.legacy = keep(a.legacy)
	a.byID = keep(a.byID)
	for id, location := range a.full {
		if location.name < cutoff {
			delete(a.full, id)
		}
	}
}

// rename 跟随文件改名。压缩归档只换扩展名，offset/length 仍是解压后的
// 字节坐标，因此索引条目只需改 name。
func (a *traceArchive) rename(oldName, newName string) {
	for _, entries := range [][]*traceArchiveRecord{a.legacy, a.byID} {
		for _, entry := range entries {
			if entry.name == oldName {
				entry.name = newName
			}
		}
	}
	for id, location := range a.full {
		if location.name == oldName {
			location.name = newName
			a.full[id] = location
		}
	}
}

func (s *TraceStore) loadArchive(cutoff string) error {
	// Keep timestamps only while rebuilding legacy order after a restart.
	startedAt := make(map[*traceArchiveRecord]time.Time)
	if err := scanTraceArchive(s.root, cutoff, func(location traceArchiveLocation, line []byte) {
		var record TraceRecord
		if json.Unmarshal(line, &record) == nil && record.ID != 0 {
			s.archive.add(record, location)
			startedAt[s.archive.legacy[len(s.archive.legacy)-1]] = record.StartedAt
			s.nextID = max(s.nextID, record.ID)
		}
	}); err != nil {
		return err
	}
	sort.SliceStable(s.archive.legacy, func(i, j int) bool {
		return startedAt[s.archive.legacy[i]].Before(startedAt[s.archive.legacy[j]])
	})
	sort.SliceStable(s.archive.byID, func(i, j int) bool {
		return s.archive.byID[i].id < s.archive.byID[j].id
	})
	return scanTraceArchive(s.fullDir(), cutoff, func(location traceArchiveLocation, line []byte) {
		var record struct {
			ID uint64 `json:"id"`
		}
		if json.Unmarshal(line, &record) == nil && record.ID != 0 {
			s.archive.full[record.ID] = location
			s.nextID = max(s.nextID, record.ID)
		}
	})
}

func scanTraceArchive(dir, cutoff string, visit func(traceArchiveLocation, []byte)) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read trace archive: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !isTraceArchiveName(name) || name < cutoff {
			continue
		}
		if err := scanTraceFile(dir, name, visit); err != nil {
			return fmt.Errorf("index trace file %s: %w", name, err)
		}
	}
	return nil
}

func scanTraceFile(dir, name string, visit func(traceArchiveLocation, []byte)) error {
	stream, err := openTraceArchive(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	reader := bufio.NewReaderSize(stream, 64<<10)
	var offset int64
	for {
		line, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			var rest []byte
			line = append([]byte(nil), line...)
			rest, err = reader.ReadBytes('\n')
			line = append(line, rest...)
		}
		if len(line) > 0 {
			visit(traceArchiveLocation{name: name, offset: offset, length: len(line)}, line)
			offset += int64(len(line))
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// Keep one reader and scratch line per query. Rotation can also happen within a
// query when StartedAt order differs from the order of the archive files.
// Compressed days are decompressed whole into memory: the index stores
// decompressed byte offsets, so random access needs the full blob.
type traceArchiveReader struct {
	file *os.File
	name string
	line []byte
	// blobs 缓存解压后的日文件；查询会跨天来回切换，重复解压同一份
	// 高压缩率数据代价远高于留几十 MB 内存。
	blobs     map[string][]byte
	blobBytes int
}

func (r *traceArchiveReader) close() {
	r.closeFile()
	r.blobs = nil
	r.blobBytes = 0
}

func (r *traceArchiveReader) closeFile() {
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}
}

func (r *traceArchiveReader) read(dir string, location traceArchiveLocation, record any) bool {
	line, ok := r.lineAt(dir, location)
	if !ok {
		return false
	}
	return json.Unmarshal(line, record) == nil
}

func (r *traceArchiveReader) lineAt(dir string, location traceArchiveLocation) ([]byte, bool) {
	if isCompressedTraceName(location.name) {
		blob, ok := r.blob(dir, location.name)
		if !ok {
			return nil, false
		}
		end := location.offset + int64(location.length)
		if location.offset < 0 || end > int64(len(blob)) {
			return nil, false
		}
		return blob[location.offset:end], true
	}
	if r.name != location.name {
		r.closeFile()
		r.file, _ = os.Open(filepath.Join(dir, location.name))
		r.name = location.name
	}
	if r.file == nil {
		return nil, false
	}
	if cap(r.line) < location.length {
		r.line = make([]byte, location.length)
	}
	line := r.line[:location.length]
	_, err := r.file.ReadAt(line, location.offset)
	return line, err == nil
}

func (r *traceArchiveReader) blob(dir, name string) ([]byte, bool) {
	if blob, ok := r.blobs[name]; ok {
		return blob, true
	}
	blob, err := decompressTraceArchive(filepath.Join(dir, name), traceArchiveMaxBlobBytes)
	if err != nil {
		slog.Warn("read compressed trace archive", "file", name, "error", err)
		return nil, false
	}
	if r.blobs == nil {
		r.blobs = make(map[string][]byte)
	}
	r.blobs[name] = blob
	r.blobBytes += len(blob)
	// 淘汰顺序不保证先进先出：这里只需要一个上界，防止单次查询把
	// 整个保留窗口的解压数据都留在内存里。
	for r.blobBytes > traceArchiveBlobBytes && len(r.blobs) > 1 {
		for other := range r.blobs {
			if other == name {
				continue
			}
			r.blobBytes -= len(r.blobs[other])
			delete(r.blobs, other)
			break
		}
	}
	return blob, true
}

func appendTraceArchive[T any](dir, name string, records []T, index func(T, traceArchiveLocation)) (written int, err error) {
	if len(records) == 0 {
		return written, nil
	}
	file, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return written, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	offset, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return written, err
	}
	if offset > 0 {
		var tail [1]byte
		if _, err := file.ReadAt(tail[:], offset-1); err != nil {
			return written, err
		}
		// A stopped writer may leave an unterminated line. Preserve its bytes
		// and isolate it so valid appends remain readable across restarts.
		if tail[0] != '\n' {
			if _, err := file.Write([]byte{'\n'}); err != nil {
				return written, err
			}
			offset++
		}
	}
	for _, record := range records {
		line, err := json.Marshal(record)
		if err != nil {
			return written, err
		}
		line = append(line, '\n')
		if _, err := file.Write(line); err != nil {
			return written, errors.Join(err, file.Truncate(offset))
		}
		index(record, traceArchiveLocation{name: name, offset: offset, length: len(line)})
		offset += int64(len(line))
		written++
	}
	return written, nil
}

func removeTraceArchiveFiles(dir, cutoff string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read trace archive: %w", err)
	}
	var errs []error
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !isTraceArchiveName(name) || (cutoff != "" && name >= cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove trace file %s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

func (a *traceArchive) recordByID(id uint64) *traceArchiveRecord {
	i := traceIDUpperBound(a.byID, id)
	if i < len(a.byID) && a.byID[i].id == id {
		return a.byID[i]
	}
	return nil
}

func (a *traceArchive) visit(dir string, cursor bool, before uint64, accept func(*traceArchiveRecord) bool, visit func(TraceRecord) bool) {
	entries := a.legacy
	end := len(entries)
	if cursor {
		entries = a.byID
		end = traceIDUpperBound(entries, before)
	}
	var reader traceArchiveReader
	defer reader.close()
	for i := end - 1; i >= 0; i-- {
		entry := entries[i]
		if accept != nil && !accept(entry) {
			continue
		}
		var record TraceRecord
		if reader.read(dir, entry.traceArchiveLocation, &record) && record.ID == entry.id && !visit(record) {
			return
		}
	}
}

func traceIDUpperBound(records []*traceArchiveRecord, before uint64) int {
	if before == 0 {
		return len(records)
	}
	return sort.Search(len(records), func(i int) bool { return records[i].id >= before })
}

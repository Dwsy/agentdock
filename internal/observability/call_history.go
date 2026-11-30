package observability

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/fs/atomicfile"
)

const historyBatchSize = 256

// The journal holds a header followed by completed calls in recorder ID order.
// The cumulative state checkpoints a synced byte offset so a restart can replay
// the tail without counting rows already included in the state.
type callHistory struct {
	path string
	callHistoryHeader
	first, end  int64
	incomplete  bool
	writeFailed bool
	pending     []windowStat
}

type callHistoryHeader struct {
	StartedAt  time.Time `json:"started_at"`
	PriorCalls uint64    `json:"prior_calls"`
}

func (r *Recorder) restoreHistory(state persistedStats) error {
	if r.statePath == "" {
		return nil
	}
	h := &r.history
	base := strings.TrimSuffix(r.statePath, filepath.Ext(r.statePath))
	h.path = strings.TrimSuffix(base, "-state") + "-calls.jsonl"
	h.incomplete = state.HistoryIncomplete
	f, err := os.OpenFile(h.path, os.O_RDWR, 0)
	if os.IsNotExist(err) {
		h.incomplete = h.incomplete || !state.HistoryStartedAt.IsZero() || state.HistoryPendingCalls != 0
		r.persistPending = h.incomplete != state.HistoryIncomplete
		return r.createHistoryLocked()
	}
	if err != nil {
		return err
	}
	defer f.Close()

	reader := bufio.NewReader(f)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("read header: %w", err)
	}
	if err := json.Unmarshal(line, &h.callHistoryHeader); err != nil {
		return fmt.Errorf("decode header: %w", err)
	}
	if h.StartedAt.IsZero() {
		return fmt.Errorf("missing history start time")
	}
	h.first = int64(len(line))
	h.end = h.first
	info, err := f.Stat()
	if err != nil {
		return err
	}
	lastJournalID := h.PriorCalls
	if state.HistoryStartedAt.Equal(h.StartedAt) && state.HistoryOffset >= h.first && state.HistoryOffset <= info.Size() && state.HistoryPendingCalls <= r.nextID {
		h.end = state.HistoryOffset
		lastJournalID = r.nextID - state.HistoryPendingCalls
	} else if !state.HistoryStartedAt.IsZero() || r.totalCalls > h.PriorCalls {
		h.incomplete = true
	}
	if h.PriorCalls > r.nextID {
		r.nextID = h.PriorCalls
		h.incomplete = true
	}
	reader.Reset(io.NewSectionReader(f, h.end, info.Size()-h.end))
	for {
		line, err := reader.ReadBytes('\n')
		if err == io.EOF {
			// A killed process may leave a partial final record. Keep the
			// complete prefix and make the possible gap visible to readers.
			if len(line) > 0 {
				h.incomplete = true
				if err := f.Truncate(h.end); err != nil {
					return err
				}
			}
			break
		}
		if err != nil {
			return err
		}
		h.end += int64(len(line))
		entry, err := decodeHistoryCall(line)
		if err != nil {
			h.incomplete = true
			continue
		}
		if entry.record.ID != lastJournalID+1 {
			h.incomplete = true
		}
		lastJournalID = max(lastJournalID, entry.record.ID)
		if entry.record.ID > r.nextID {
			r.nextID = entry.record.ID
			r.addCallTotalsLocked(entry)
			r.persistPending = true
		}
	}
	h.incomplete = h.incomplete || lastJournalID < r.nextID
	// Keep the legacy five-minute view available immediately after a restart.
	now := time.Now()
	if err := h.readNewest(now.Add(-windowDuration), func(entry windowStat) {
		r.window = append(r.window, entry)
	}); err != nil {
		h.incomplete = true
		slog.Warn("read recent analytics history", "path", h.path, "error", err)
	}
	for left, right := 0, len(r.window)-1; left < right; left, right = left+1, right-1 {
		r.window[left], r.window[right] = r.window[right], r.window[left]
	}
	if len(r.window) != 0 {
		r.lastCompletedAt = r.window[len(r.window)-1].completedAt
	}
	r.totalsRestored = r.totalsRestored || r.totalCalls != 0
	r.persistPending = r.persistPending || h.incomplete != state.HistoryIncomplete || state.HistoryPendingCalls != 0
	return nil
}

func (r *Recorder) createHistoryLocked() error {
	h := &r.history
	header := callHistoryHeader{StartedAt: r.startedAt.UTC(), PriorCalls: r.nextID - uint64(len(h.pending))}
	line, err := json.Marshal(header)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if err := atomicfile.Write(h.path, line, 0o600); err != nil {
		return err
	}
	h.callHistoryHeader = header
	h.first, h.end = int64(len(line)), int64(len(line))
	return nil
}

func (r *Recorder) appendHistoryLocked() error {
	h := &r.history
	if h.first == 0 {
		// Retry creation after a temporary filesystem error. Preserve any
		// existing journal whose header could not be read at startup.
		if _, err := os.Stat(h.path); !os.IsNotExist(err) {
			return fmt.Errorf("cannot initialize analytics history")
		}
		if err := r.createHistoryLocked(); err != nil {
			return err
		}
	}
	if len(h.pending) == 0 {
		return nil
	}
	var batch bytes.Buffer
	encoder := json.NewEncoder(&batch)
	for _, entry := range h.pending {
		if err := encoder.Encode(AnalyticsCall{ExecutionRecord: *entry.record, CompletedAt: entry.completedAt.UTC()}); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(h.path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() < h.end {
		return fmt.Errorf("analytics history is shorter than its committed prefix")
	}
	// Overwrite at the last committed offset on retry after a short write.
	if _, err := f.WriteAt(batch.Bytes(), h.end); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	h.end += int64(batch.Len())
	clear(h.pending)
	h.pending = h.pending[:0]
	return nil
}

func decodeHistoryCall(line []byte) (windowStat, error) {
	var call AnalyticsCall
	if err := json.Unmarshal(line, &call); err != nil {
		return windowStat{}, err
	}
	if call.ID == 0 || call.CompletedAt.IsZero() {
		return windowStat{}, fmt.Errorf("missing call ID or completion time")
	}
	return windowStat{record: &call.ExecutionRecord, completedAt: call.CompletedAt}, nil
}

// readNewest scans a fixed journal prefix backwards in blocks. Ordinary rolling
// queries stop at the first older timestamp and never allocate the entire log.
func (h callHistory) readNewest(from time.Time, visit func(windowStat)) error {
	if h.first == 0 || h.end == h.first {
		return nil
	}
	f, err := os.Open(h.path)
	if err != nil {
		return err
	}
	defer f.Close()

	const blockSize = 64 << 10
	buf := make([]byte, blockSize)
	var suffix []byte
	var readErr error
	consume := func(line []byte) bool {
		if len(line) == 0 {
			return true
		}
		entry, err := decodeHistoryCall(line)
		if err != nil {
			readErr = err
			return true
		}
		if entry.completedAt.Before(from) {
			return false
		}
		visit(entry)
		return true
	}
	for end := h.end; end > h.first; {
		start := max(h.first, end-blockSize)
		block := buf[:end-start]
		if _, err := f.ReadAt(block, start); err != nil {
			return err
		}
		last := bytes.LastIndexByte(block, '\n')
		if last < 0 {
			suffix = append(append([]byte(nil), block...), suffix...)
		} else {
			if !consume(append(block[last+1:len(block):len(block)], suffix...)) {
				return readErr
			}
			block = block[:last]
			for last = bytes.LastIndexByte(block, '\n'); last >= 0; last = bytes.LastIndexByte(block, '\n') {
				if !consume(block[last+1:]) {
					return readErr
				}
				block = block[:last]
			}
			suffix = append(suffix[:0], block...)
		}
		end = start
	}
	consume(suffix)
	return readErr
}

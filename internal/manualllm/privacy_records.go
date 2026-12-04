package manualllm

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/uvwt/agentdock/internal/fs/atomicfile"
	"github.com/uvwt/agentdock/internal/fs/processlock"
)

// The record ledger is what the console shows under "what was masked". It
// never holds a raw original: only kinds, counts and placeholder heads. It is
// bounded by both age and line count and can be cleared from the console.
const (
	privacyRecordsName     = "records.jsonl"
	privacyRecordsRetain   = 30 * 24 * time.Hour
	privacyRecordsMaxLines = 20000
)

type privacyRecordMeta struct {
	Agent   string
	Session string
	Server  string
	Tool    string
}

// privacyRecord is one masking event. Kinds maps a kind name to how many
// distinct values of it were newly masked; Placeholders are the leading hex of
// a few placeholders minted, never the values they stand in for.
type privacyRecord struct {
	At           time.Time      `json:"at"`
	Agent        string         `json:"agent"`
	Session      string         `json:"session,omitempty"`
	Server       string         `json:"server,omitempty"`
	Tool         string         `json:"tool,omitempty"`
	Kinds        map[string]int `json:"kinds"`
	Placeholders []string       `json:"placeholders,omitempty"`
	Total        int            `json:"total"`
}

type privacyPreviewSpan struct {
	Kind        string `json:"kind"`
	Placeholder string `json:"placeholder"`
	Original    string `json:"original"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
}

type privacyKeyView struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	RetiredAt time.Time `json:"retired_at,omitempty"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
	Current   bool      `json:"current"`
}

type privacyKeyStatus struct {
	CurrentID string           `json:"current_id"`
	CreatedAt time.Time        `json:"created_at"`
	ExpiresAt time.Time        `json:"expires_at"`
	Expired   bool             `json:"expired"`
	Retained  int              `json:"retained"`
	MaxKeys   int              `json:"max_keys"`
	Lifetime  string           `json:"lifetime"`
	Keys      []privacyKeyView `json:"keys"`
}

func (p *privacyService) recordsPath() string {
	return filepath.Join(p.dir, privacyRecordsName)
}

// appendRecord adds one ledger line, trimming the ledger to its bounds. A no-op
// event (nothing masked) is skipped so the console shows only real masking.
func (p *privacyService) appendRecord(record privacyRecord) error {
	total := 0
	for _, count := range record.Kinds {
		total += count
	}
	if total == 0 {
		return nil
	}
	record.Total = total
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	lock, err := processlock.Acquire(p.ctx, p.recordsPath()+".lock")
	if err != nil {
		return err
	}
	defer lock.Release()
	lines, err := p.readRecordLines()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines = append(lines, append(data, '\n'))
	lines = pruneRecordLines(lines, p.now().UTC())
	var out []byte
	for _, line := range lines {
		out = append(out, line...)
	}
	return atomicfile.Write(p.recordsPath(), out, 0o600)
}

func (p *privacyService) readRecordLines() ([][]byte, error) {
	file, err := os.Open(p.recordsPath())
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var lines [][]byte
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		if len(line) > 0 {
			lines = append(lines, line)
		}
	}
	return lines, scanner.Err()
}

// pruneRecordLines drops lines older than the retention window and, if still
// over the line cap, the oldest beyond it.
func pruneRecordLines(lines [][]byte, now time.Time) [][]byte {
	cutoff := now.Add(-privacyRecordsRetain)
	kept := make([][]byte, 0, len(lines))
	for _, line := range lines {
		var record privacyRecord
		if json.Unmarshal(line, &record) != nil || record.At.Before(cutoff) {
			continue
		}
		kept = append(kept, line)
	}
	if len(kept) > privacyRecordsMaxLines {
		kept = kept[len(kept)-privacyRecordsMaxLines:]
	}
	return kept
}

// privacyRecords returns the newest records first, up to limit.
func (p *privacyService) records(limit int) ([]privacyRecord, error) {
	lines, err := p.readRecordLines()
	if errors.Is(err, os.ErrNotExist) {
		return []privacyRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]privacyRecord, 0, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		var record privacyRecord
		if json.Unmarshal(lines[i], &record) != nil {
			continue
		}
		out = append(out, record)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out, nil
}

func (p *privacyService) clearRecords() error {
	err := os.Remove(p.recordsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// lookupOriginals builds a placeholder→original view across every stored
// session, for the console's unmask preview when the caller has no mapping.
func (p *privacyService) lookupOriginals(ctx context.Context) map[string]string {
	wrapping, err := p.sessionCipher(ctx)
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(p.dir, "sessions"))
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(p.dir, "sessions", entry.Name())
		session, _, err := p.loadSession(path, wrapping)
		if err != nil {
			continue
		}
		for token, original := range session.Originals {
			out[token] = original
		}
	}
	return out
}

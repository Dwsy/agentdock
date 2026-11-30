package observability

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCallHistoryKeepsOverTwentyThousandCalls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics-state.json")
	r := NewRecorder(2, path)
	const calls = 20_031
	for i := 0; i < calls; i++ {
		r.EndTool(CallMeta{Tool: "read_file", Source: SourceMCP, Success: true, InputBytes: 7, OutputBytes: 11, InputTokens: 2})
	}
	check := func(r *Recorder, to time.Time) time.Time {
		t.Helper()
		result := r.CallAnalytics(CallAnalyticsQuery{Range: "all", Page: 668, To: to})
		if result.Totals.Count != calls || result.Totals.InputBytes != calls*7 || result.Totals.OutputBytes != calls*11 || result.Totals.InputTokens != calls*2 {
			t.Fatalf("totals = %+v", result.Totals)
		}
		if len(result.Calls) != 21 || result.Calls[0].ID != 21 || result.Calls[20].ID != 1 || result.Calls[20].InputBytes != 7 {
			t.Fatalf("oldest page = %+v", result.Calls)
		}
		if len(result.Buckets) != 1 || result.Buckets[0].OutputBytes != calls*11 || result.ByTool[0].OutputBytes != calls*11 || result.BySource[0].InputBytes != calls*7 {
			t.Fatalf("buckets=%+v by_tool=%+v by_source=%+v", result.Buckets, result.ByTool, result.BySource)
		}
		short := r.CallAnalytics(CallAnalyticsQuery{Range: "5m", To: result.Window.To})
		if short.Totals.Count != calls {
			t.Fatalf("5-minute totals = %+v", short.Totals)
		}
		return result.Window.To
	}
	frozen := check(r, time.Time{})
	r.Flush()
	r = NewRecorder(2, path)
	check(r, frozen)
	if snapshot := r.Snapshot(); snapshot.TotalCalls != calls || snapshot.TotalInputBytes != calls*7 || snapshot.WindowCalls != calls {
		t.Fatalf("restored snapshot = %+v", snapshot)
	}
	if id := r.EndTool(CallMeta{Tool: "next", Success: true}); id != calls+1 {
		t.Fatalf("ID after restart = %d", id)
	}
	r.Flush()
	check(NewRecorder(2, path), frozen)
}

func TestCallHistoryReplaysBeyondLegacyCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics-state.json")
	legacy := `{"total_calls":40,"total_errors":3,"total_input_tokens":17,"total_output_tokens":19,"total_input_bytes":23,"total_output_bytes":29,"daily_tokens":{"2020-01-01":{"input_tokens":13}}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRecorder(2, path)
	meta := CallMeta{Tool: "exec_command", ErrorCode: "FAILED", ErrorCategory: "runtime", InputTokens: 2, OutputTokens: 3, InputBytes: 5, OutputBytes: 7}
	meta.Stages = []StageRecord{{Name: StageCommandStart, Success: true}, {Name: StageCommandStart}}
	r.EndTool(meta)
	// Commit another journal batch while leaving the cumulative checkpoint stale.
	r.mu.Lock()
	r.lastPersist = time.Now()
	r.mu.Unlock()
	r.EndTool(meta)
	r.mu.Lock()
	r.persistLocked(false)
	r.mu.Unlock()

	r = NewRecorder(2, path)
	snapshot := r.Snapshot()
	if snapshot.TotalCalls != 42 || snapshot.TotalErrors != 5 || snapshot.TotalInputTokens != 21 || snapshot.TotalOutputTokens != 25 || snapshot.TotalInputBytes != 33 || snapshot.TotalOutputBytes != 43 {
		t.Fatalf("replayed snapshot = %+v", snapshot)
	}
	if len(snapshot.DailyTokens) != 2 || snapshot.DailyTokens[1].Date != "2020-01-01" || snapshot.DailyTokens[1].InputTokens != 13 {
		t.Fatalf("legacy daily token history = %+v", snapshot.DailyTokens)
	}
	result := r.CallAnalytics(CallAnalyticsQuery{Range: "all", Status: "error"})
	if result.Totals.Count != 2 || result.Totals.InputBytes != 10 || result.Window.LimitedBy != "history_start" || !result.Window.From.Equal(result.Window.CoveredFrom) {
		t.Fatalf("detailed history coverage or totals = %+v", result)
	}
	if len(result.ByStage) != 1 || result.ByStage[0].Count != 4 || result.ByStage[0].InputBytes != 10 || result.ByStage[0].OutputBytes != 14 || result.ByError[0].OutputBytes != 14 {
		t.Fatalf("stage and error metrics = %+v / %+v", result.ByStage, result.ByError)
	}
	if result.Calls[0].ID != 42 || result.Calls[1].ID != 41 {
		t.Fatalf("archived call IDs = %+v", result.Calls)
	}
	r.Flush()
	if restored := NewRecorder(2, path).Snapshot(); restored.TotalCalls != 42 || restored.TotalOutputBytes != 43 {
		t.Fatalf("checkpoint replay double-counted = %+v", restored)
	}
}

func TestCallHistoryLongRangesAndPartialTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics-state.json")
	r := NewRecorder(1, path)
	to := time.Now().UTC().Truncate(time.Second)
	// Seed archived calls spanning the old retention limit and the new ranges.
	if err := os.Remove(r.history.path); err != nil {
		t.Fatal(err)
	}
	r.startedAt = to.AddDate(0, 0, -366)
	if err := r.createHistoryLocked(); err != nil {
		t.Fatal(err)
	}
	for i, age := range []int{365, 31, 29, 6, 1} {
		completed := to.Add(-time.Duration(age*24) * time.Hour)
		entry := windowStat{record: &ExecutionRecord{ID: uint64(i + 1), StartedAt: completed, Tool: "test", Success: true}, completedAt: completed}
		r.history.pending = append(r.history.pending, entry)
	}
	if err := r.appendHistoryLocked(); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(r.history.path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"id":6`); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	r = NewRecorder(1, path)
	for _, test := range []struct {
		name           string
		count, buckets int
		bucketHours    int64
	}{
		{"24h", 1, 24, 1}, {"7d", 2, 28, 6}, {"30d", 3, 30, 24}, {"all", 5, 74, 120},
	} {
		result := r.CallAnalytics(CallAnalyticsQuery{Range: test.name, To: to})
		if result.Totals.Count != test.count || len(result.Buckets) != test.buckets || result.Window.BucketSeconds != test.bucketHours*3600 || result.Window.LimitedBy != "storage" {
			t.Errorf("%s totals=%+v buckets=%d window=%+v", test.name, result.Totals, len(result.Buckets), result.Window)
		}
		if got := result.Buckets[len(result.Buckets)-1].End; !got.Equal(to) {
			t.Errorf("%s last bucket ends at %s, want %s", test.name, got, to)
		}
	}
	if id := r.EndTool(CallMeta{Tool: "next", Success: true}); id != 6 {
		t.Fatalf("ID after partial tail recovery = %d", id)
	}
	r.Flush()
	if next := NewRecorder(1, path).CallAnalytics(CallAnalyticsQuery{Range: "all"}); next.Totals.Count != 6 || next.Calls[0].ID != 6 || next.Window.LimitedBy != "storage" {
		t.Fatalf("new calls after partial tail recovery = %+v", next)
	}
}

func TestCallHistoryRetriesBatchWithoutDoubleCounting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics-state.json")
	r := NewRecorder(1, path)
	meta := CallMeta{Tool: "test", Success: true, InputBytes: 5}
	r.EndTool(meta)
	historyPath := r.history.path
	savedPath := historyPath + ".saved"
	if err := os.Rename(historyPath, savedPath); err != nil {
		t.Fatal(err)
	}
	r.EndTool(meta)
	r.Flush()
	if result := r.CallAnalytics(CallAnalyticsQuery{Range: "all"}); result.Window.LimitedBy != "storage" {
		t.Fatalf("missing journal coverage = %+v", result.Window)
	}
	if err := os.Rename(savedPath, historyPath); err != nil {
		t.Fatal(err)
	}
	// Restart after the journal retry and before a new cumulative checkpoint.
	// The previous checkpoint already counted the successfully retried call.
	if err := r.appendHistoryLocked(); err != nil {
		t.Fatal(err)
	}
	r = NewRecorder(1, path)
	if snapshot := r.Snapshot(); snapshot.TotalCalls != 2 || snapshot.TotalInputBytes != 10 {
		t.Fatalf("restored totals after retry = %+v", snapshot)
	}
	if result := r.CallAnalytics(CallAnalyticsQuery{Range: "all"}); result.Totals.Count != 2 || result.Totals.InputBytes != 10 || result.Calls[0].ID != 2 || result.Window.LimitedBy != "" {
		t.Fatalf("detailed history after retry = %+v", result)
	}
}

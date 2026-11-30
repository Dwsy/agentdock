package observability

import (
	"math"
	"sort"
	"time"
)

const callDetailLimit = 30

// CallAnalyticsQuery selects completed calls and filters on recorded metadata.
type CallAnalyticsQuery struct {
	Range         string
	Tool          string
	Source        Source
	Status        string
	UserAgent     string
	TaskID        string
	ErrorCode     string
	ErrorCategory string
	Stage         Stage
	Page          int
	To            time.Time
}

// CallAnalyticsPage describes the current page of matching calls.
type CallAnalyticsPage struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

// CallAnalyticsSnapshot contains aggregates and a bounded selection of matching calls.
type CallAnalyticsSnapshot struct {
	Window   CallAnalyticsWindow `json:"window"`
	Totals   CallMetrics         `json:"totals"`
	Buckets  []CallBucket        `json:"buckets"`
	ByTool   []CallGroup         `json:"by_tool"`
	BySource []CallGroup         `json:"by_source"`
	ByClient []CallGroup         `json:"by_client"`
	ByTask   []CallGroup         `json:"by_task"`
	ByError  []CallGroup         `json:"by_error"`
	ByStage  []CallGroup         `json:"by_stage"`
	Facets   CallFacets          `json:"facets"`
	Page     *CallAnalyticsPage  `json:"pagination,omitempty"`
	Calls    []AnalyticsCall     `json:"calls"`
}

// CallAnalyticsWindow describes the requested time range and the part that can be measured.
type CallAnalyticsWindow struct {
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
	CoveredFrom   time.Time `json:"covered_from"`
	LimitedBy     string    `json:"limited_by,omitempty"`
	BucketSeconds int64     `json:"bucket_seconds"`
}

// CallMetrics summarizes recorded calls or individual stage instances.
type CallMetrics struct {
	Count                          int     `json:"count"`
	ErrorCount                     int     `json:"error_count"`
	AvgDurationMS                  float64 `json:"avg_duration_ms"`
	P50DurationMS                  float64 `json:"p50_duration_ms"`
	P95DurationMS                  float64 `json:"p95_duration_ms"`
	P99DurationMS                  float64 `json:"p99_duration_ms"`
	MaxDurationMS                  float64 `json:"max_duration_ms"`
	InputTokens                    uint64  `json:"input_tokens"`
	OutputTokens                   uint64  `json:"output_tokens"`
	InputBytes                     uint64  `json:"input_bytes"`
	OutputBytes                    uint64  `json:"output_bytes"`
	DurationPercentilesApproximate bool    `json:"duration_percentiles_approximate,omitempty"`
	Insertions                     uint64  `json:"insertions"`
	Deletions                      uint64  `json:"deletions"`
}

// CallBucket holds metrics for a chronological interval inside the requested range.
type CallBucket struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	CallMetrics
}

// CallGroup holds metrics for one dimension value. Errors also carry a category.
type CallGroup struct {
	Key      string `json:"key"`
	Category string `json:"category,omitempty"`
	CallMetrics
}

// CallFacets lists choices from the full range before applying filters.
type CallFacets struct {
	Tools   []string `json:"tools"`
	Sources []string `json:"sources"`
}

// AnalyticsCall adds the recorder's completion time to the single-call metadata.
type AnalyticsCall struct {
	ExecutionRecord
	CompletedAt time.Time `json:"completed_at"`
}

// CallAnalytics measures completed calls for the requested range and filters.
func (r *Recorder) CallAnalytics(query CallAnalyticsQuery) CallAnalyticsSnapshot {
	var records []windowStat
	var history callHistory
	if r != nil {
		r.mu.RLock()
	}
	now := time.Now()
	startedAt := now
	if r != nil {
		if r.lastCompletedAt.After(now) {
			now = r.lastCompletedAt
		}
		startedAt = r.startedAt
		history = r.history
		if !history.StartedAt.IsZero() {
			startedAt = history.StartedAt
		}
		entries := history.pending
		if history.path == "" {
			entries = r.window
		}
		// Existing entries are immutable. Keep a slice header to the in-memory
		// history, or copy the bounded pending batch so a flush can reuse it.
		records = entries
		if history.path != "" {
			records = append([]windowStat(nil), entries...)
		}
		r.mu.RUnlock()
	}
	to := now
	if !query.To.IsZero() && query.To.Before(now) {
		to = query.To
	}
	span, bucketSpan := time.Hour, 2*time.Minute
	switch query.Range {
	case "5m":
		span, bucketSpan = windowDuration, 10*time.Second
	case "24h":
		span, bucketSpan = 24*time.Hour, time.Hour
	case "7d":
		span, bucketSpan = 7*24*time.Hour, 6*time.Hour
	case "30d":
		span, bucketSpan = 30*24*time.Hour, 24*time.Hour
	case "all":
		span = max(0, to.Sub(startedAt))
		const day = 24 * time.Hour
		bucketSpan = max(1, 1+(span-1)/(90*day)) * day
	}
	from := to.Add(-span)
	window := CallAnalyticsWindow{
		From: from.UTC(), To: to.UTC(), CoveredFrom: from.UTC(), BucketSeconds: int64(bucketSpan / time.Second),
	}
	if startedAt.After(from) || (query.Range == "all" && history.PriorCalls > 0) {
		window.CoveredFrom = startedAt.UTC()
		window.LimitedBy = "history_start"
	}
	if window.CoveredFrom.After(window.To) {
		window.CoveredFrom = window.To
	}
	if history.incomplete || history.writeFailed {
		window.LimitedBy = "storage"
	}
	bucketCount := int(max(1, 1+(span-1)/bucketSpan))
	return summarizeCalls(window, bucketSpan, bucketCount, records, history, query)
}

func summarizeCalls(window CallAnalyticsWindow, bucketSpan time.Duration, bucketCount int, records []windowStat, history callHistory, query CallAnalyticsQuery) CallAnalyticsSnapshot {
	result := CallAnalyticsSnapshot{
		Window:  window,
		Buckets: make([]CallBucket, bucketCount),
		Calls:   make([]AnalyticsCall, 0, callDetailLimit),
	}
	if query.Page > 0 {
		result.Page = &CallAnalyticsPage{Page: query.Page, PageSize: callDetailLimit}
	}
	pageIndex := max(0, query.Page-1)
	var totals callAccumulator
	buckets := make([]callAccumulator, bucketCount)
	tools, sources := make(map[string]struct{}), make(map[string]struct{})
	byTool, bySource, byClient := make(callGroups), make(callGroups), make(callGroups)
	byTask, byError, byStage := make(callGroups), make(callGroups), make(callGroups)
	visit := func(entry windowStat) {
		if entry.completedAt.After(window.To) {
			return
		}
		call := entry.record
		source := string(call.Source)
		tools[call.Tool] = struct{}{}
		sources[source] = struct{}{}
		if !query.matches(call) {
			return
		}

		totals.addCall(call)
		// The right endpoint belongs to the last bucket, so all samples are represented.
		bucket := min(int(entry.completedAt.Sub(window.From)/bucketSpan), bucketCount-1)
		buckets[bucket].addCall(call)
		byTool.group(call.Tool, "").addCall(call)
		bySource.group(source, "").addCall(call)
		byClient.group(call.UserAgent, "").addCall(call)
		byTask.group(call.TaskID, "").addCall(call)
		if !call.Success {
			byError.group(call.ErrorCode, call.ErrorCategory).addCall(call)
		}
		// Stage timings count each instance. Volume is measured on the parent
		// call and is attributed once to each distinct stage it reached.
		seenStages := make(map[Stage]struct{})
		for _, stage := range call.Stages {
			group := byStage.group(string(stage.Name), "")
			group.addDuration(stage.DurationMS, stage.Success)
			if _, seen := seenStages[stage.Name]; !seen {
				group.counts.InputBytes += call.InputBytes
				group.counts.OutputBytes += call.OutputBytes
				seenStages[stage.Name] = struct{}{}
			}
		}
		if (totals.counts.Count-1)/callDetailLimit == pageIndex {
			copy := *call
			copy.Stages = append([]StageRecord(nil), call.Stages...)
			result.Calls = append(result.Calls, AnalyticsCall{ExecutionRecord: copy, CompletedAt: entry.completedAt.UTC()})
		}
	}

	for i := len(records) - 1; i >= 0; i-- {
		if records[i].completedAt.Before(window.From) {
			break
		}
		visit(records[i])
	}
	if err := history.readNewest(window.From, visit); err != nil {
		result.Window.LimitedBy = "storage"
	}

	result.Totals = totals.metrics()
	for i := range buckets {
		start := window.From.Add(time.Duration(i) * bucketSpan)
		end := start.Add(bucketSpan)
		if i == bucketCount-1 {
			end = window.To
		}
		result.Buckets[i] = CallBucket{Start: start, End: end, CallMetrics: buckets[i].metrics()}
	}
	result.ByTool = byTool.ranked()
	result.BySource = bySource.ranked()
	result.ByClient = byClient.ranked()
	result.ByTask = byTask.ranked()
	result.ByError = byError.ranked()
	result.ByStage = byStage.ranked()
	result.Facets = CallFacets{Tools: sortedKeys(tools), Sources: sortedKeys(sources)}
	return result
}

func (query CallAnalyticsQuery) matches(call *ExecutionRecord) bool {
	if (query.Tool != "" && call.Tool != query.Tool) ||
		(query.Source != "" && call.Source != query.Source) ||
		(query.UserAgent != "" && call.UserAgent != query.UserAgent) ||
		(query.TaskID != "" && call.TaskID != query.TaskID) {
		return false
	}
	if (query.Status == "success" && !call.Success) || (query.Status == "error" && call.Success) {
		return false
	}
	if (query.ErrorCode != "" && (call.Success || call.ErrorCode != query.ErrorCode)) ||
		(query.ErrorCategory != "" && (call.Success || call.ErrorCategory != query.ErrorCategory)) {
		return false
	}
	if query.Stage == "" {
		return true
	}
	for _, stage := range call.Stages {
		if stage.Name == query.Stage {
			return true
		}
	}
	return false
}

type callAccumulator struct {
	counts       CallMetrics
	duration     float64
	durations    []float64
	durationBins map[uint64]int
}

func (a *callAccumulator) addDuration(duration float64, success bool) {
	a.counts.Count++
	if !success {
		a.counts.ErrorCount++
	}
	a.duration += duration
	a.counts.MaxDurationMS = max(a.counts.MaxDurationMS, duration)
	if a.durationBins != nil {
		a.durationBins[durationBin(duration)]++
		return
	}
	const exactDurationLimit = 1024
	if len(a.durations) < exactDurationLimit {
		a.durations = append(a.durations, duration)
		return
	}
	a.durationBins = make(map[uint64]int)
	for _, previous := range a.durations {
		a.durationBins[durationBin(previous)]++
	}
	a.durations = nil
	a.durationBins[durationBin(duration)]++
}

func (a *callAccumulator) addCall(call *ExecutionRecord) {
	a.addDuration(call.DurationMS, call.Success)
	a.counts.InputTokens += uint64(call.InputTokens)
	a.counts.OutputTokens += uint64(call.OutputTokens)
	a.counts.InputBytes += call.InputBytes
	a.counts.OutputBytes += call.OutputBytes
	a.counts.Insertions += uint64(call.Insertions)
	a.counts.Deletions += uint64(call.Deletions)
}

func (a *callAccumulator) metrics() CallMetrics {
	result := a.counts
	if result.Count == 0 {
		return result
	}
	result.AvgDurationMS = a.duration / float64(result.Count)
	if a.durationBins != nil {
		result.DurationPercentilesApproximate = true
		keys := make([]uint64, 0, len(a.durationBins))
		for key := range a.durationBins {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		result.P50DurationMS = a.binnedPercentile(keys, 0.50)
		result.P95DurationMS = a.binnedPercentile(keys, 0.95)
		result.P99DurationMS = a.binnedPercentile(keys, 0.99)
		return result
	}
	sort.Float64s(a.durations)
	result.P50DurationMS = percentile(a.durations, 0.50)
	result.P95DurationMS = percentile(a.durations, 0.95)
	result.P99DurationMS = percentile(a.durations, 0.99)
	return result
}

// Use eight mantissa bits for a fixed set of latency bins, with at most
// 1/256 relative error for positive durations. Counts and volume stay exact.
const durationBinShift = 52 - 8

func durationBin(duration float64) uint64 {
	return math.Float64bits(max(0, duration)) >> durationBinShift
}

func (a *callAccumulator) binnedPercentile(keys []uint64, quantile float64) float64 {
	rank := int(math.Ceil(quantile * float64(a.counts.Count)))
	for _, key := range keys {
		rank -= a.durationBins[key]
		if rank <= 0 {
			return math.Float64frombits(key << durationBinShift)
		}
	}
	return a.counts.MaxDurationMS
}

type callGroupKey struct {
	value    string
	category string
}

type callGroups map[callGroupKey]*callAccumulator

func (groups callGroups) group(value, category string) *callAccumulator {
	key := callGroupKey{value: value, category: category}
	if groups[key] == nil {
		groups[key] = &callAccumulator{}
	}
	return groups[key]
}

func (groups callGroups) ranked() []CallGroup {
	keys := make([]callGroupKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		left, right := keys[i], keys[j]
		if a, b := groups[left].counts.Count, groups[right].counts.Count; a != b {
			return a > b
		}
		if left.value != right.value {
			return left.value < right.value
		}
		return left.category < right.category
	})
	result := make([]CallGroup, 0, len(keys))
	for _, key := range keys {
		result = append(result, CallGroup{Key: key.value, Category: key.category, CallMetrics: groups[key].metrics()})
	}
	return result
}

func sortedKeys(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

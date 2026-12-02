package app

import (
	"context"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/observability"
	"go.opentelemetry.io/otel/trace"
)

func TestRunCodeChildUsesRuntimeContext(t *testing.T) {
	r := newTraceTestRuntime(t, config.TraceModeMemory)
	ctx := observability.WithSource(context.Background(), observability.SourceMCP)
	const taskID = "tsk_0123456789abcdef"
	ctx = observability.WithTaskID(ctx, taskID)
	traceID := trace.TraceID{1}
	ctx = trace.ContextWithRemoteSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID, SpanID: trace.SpanID{2}, Remote: true,
	}))

	if _, err := r.callCodeTool(ctx, "agentdock_context", nil); err != nil {
		t.Fatal(err)
	}
	result, err := r.RuntimeTraces(observability.TraceQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	records := result["records"].([]observability.TraceRecord)
	if len(records) != 1 {
		t.Fatalf("expected one child tool trace, got %d", len(records))
	}
	record := records[0]
	if record.Tool != "agentdock_context" || record.Source != string(observability.SourceMCP) || record.TaskID != taskID || record.TraceID != traceID.String() {
		t.Fatalf("child trace lost request context: %+v", record)
	}
}

func TestRunCodeRejectsInvalidDynamicErrorFlag(t *testing.T) {
	_, err := codeRemoteResult(map[string]any{"structuredContent": map[string]any{"ok": true}, "isError": "true"})
	if err == nil || !strings.Contains(err.Error(), "isError") {
		t.Fatalf("invalid upstream isError was not rejected: %v", err)
	}
}

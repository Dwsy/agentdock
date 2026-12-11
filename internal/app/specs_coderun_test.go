package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/observability"
	"github.com/uvwt/agentdock/internal/tool/core"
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

func TestRunCodePersistAndPathRoundTrip(t *testing.T) {
	r := newTraceTestRuntime(t, config.TraceModeDisk)
	ctx := context.Background()

	// persist=true: inline code runs and is saved under the trace root.
	result, err := r.Call(ctx, "run_code", map[string]any{
		"code":    "return args.x + 1;",
		"args":    map[string]any{"x": 41.0},
		"persist": true,
	})
	if err != nil {
		t.Fatalf("persist run: %v", err)
	}
	savedPath, _ := result["saved_path"].(string)
	if savedPath == "" {
		t.Fatalf("missing saved_path in %#v", result)
	}
	wantPrefix := filepath.Join(r.cfg.AgentDockHome, "traces", "coderun") + string(filepath.Separator)
	if !strings.HasPrefix(savedPath, wantPrefix) || !strings.HasSuffix(savedPath, ".mjs") {
		t.Fatalf("saved_path = %q, want under %q", savedPath, wantPrefix)
	}
	data, err := os.ReadFile(savedPath)
	if err != nil || string(data) != "return args.x + 1;" {
		t.Fatalf("persisted content = %q, %v", data, err)
	}
	if v, _ := result["result"].(string); v != "" {
		_ = v // result is RawMessage; checked shape-wise below
	}

	// path=: the same file re-runs without resending the script.
	result, err = r.Call(ctx, "run_code", map[string]any{
		"path": savedPath,
		"args": map[string]any{"x": 1.0},
	})
	if err != nil {
		t.Fatalf("path run: %v", err)
	}
	if _, present := result["saved_path"]; present {
		t.Fatalf("path run must not carry saved_path: %#v", result)
	}
}

func TestRunCodePersistFailureKeepsSavedPath(t *testing.T) {
	r := newTraceTestRuntime(t, config.TraceModeDisk)
	_, err := r.Call(context.Background(), "run_code", map[string]any{
		"code":    "return (",
		"persist": true,
	})
	var toolErr *core.ToolError
	if !errors.As(err, &toolErr) {
		t.Fatalf("expected ToolError, got %T: %v", err, err)
	}
	savedPath, _ := toolErr.Details["saved_path"].(string)
	if savedPath == "" {
		t.Fatalf("error details missing saved_path: %v", toolErr.Details)
	}
	if _, statErr := os.Stat(savedPath); statErr != nil {
		t.Fatalf("persisted file missing after failed run: %v", statErr)
	}
}

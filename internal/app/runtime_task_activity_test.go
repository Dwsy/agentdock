package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/observability"
)

func TestRuntimeTaskActivityDisabledReportsOff(t *testing.T) {
	rt := newTraceTestRuntime(t, config.TraceModeOff)
	result, err := rt.RuntimeTaskActivity("tsk_0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["mode"] != string(observability.TraceModeOff) || result["task_id"] != "tsk_0123456789abcdef" {
		t.Fatalf("activity result = %#v", result)
	}
	if calls, ok := result["calls"].([]taskActivityCall); !ok || len(calls) != 0 {
		t.Fatalf("calls = %#v", result["calls"])
	}
	if changes, ok := result["file_changes"].([]taskActivityChange); !ok || len(changes) != 0 {
		t.Fatalf("file_changes = %#v", result["file_changes"])
	}
	if result["call_count"] != 0 || result["change_count"] != 0 {
		t.Fatalf("counts = %v/%v", result["call_count"], result["change_count"])
	}
}

// TestRuntimeTaskActivityAggregatesCallsAndFileChanges 验证任务↔调用↔文件的关联：
// 同一 task_id 的调用与文件变更聚到一条活动线，其他任务与无任务调用不掺入。
func TestRuntimeTaskActivityAggregatesCallsAndFileChanges(t *testing.T) {
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	taskCtx := observability.WithTaskID(context.Background(), "tsk_0123456789abcdef")
	otherCtx := observability.WithTaskID(context.Background(), "tsk_fedcba9876543210")

	target := filepath.Join(t.TempDir(), "activity.txt")
	if err := os.WriteFile(target, []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Call(taskCtx, "file_edit", map[string]any{
		"action": "replace", "path": target, "old": "a", "new": "b",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Call(taskCtx, "agentdock_context", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Call(otherCtx, "agentdock_context", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Call(context.Background(), "agentdock_context", nil); err != nil {
		t.Fatal(err)
	}

	result, err := rt.RuntimeTaskActivity("tsk_0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["source"] != "agentdock-api" || result["task_id"] != "tsk_0123456789abcdef" {
		t.Fatalf("activity result = %#v", result)
	}
	if result["mode"] != string(observability.TraceModeMemory) {
		t.Fatalf("mode = %#v", result["mode"])
	}
	calls := result["calls"].([]taskActivityCall)
	if result["call_count"] != 2 || len(calls) != 2 {
		t.Fatalf("calls = %#v", result)
	}
	for _, call := range calls {
		if call.Tool == "" || call.StartedAt.IsZero() {
			t.Fatalf("call projection = %#v", call)
		}
	}
	if calls[0].Tool != "agentdock_context" {
		t.Fatalf("calls must be newest first: %#v", calls)
	}
	changes := result["file_changes"].([]taskActivityChange)
	if result["change_count"] != 1 || len(changes) != 1 {
		t.Fatalf("file_changes = %#v", result)
	}
	change := changes[0]
	if change.CallID == 0 || change.CallID != calls[1].ID {
		t.Fatalf("file change must link to the file_edit call: %#v, calls=%#v", change, calls)
	}
	if change.Tool != "file_edit" || change.Path == "" || change.Action != "edit" || change.Diff == "" {
		t.Fatalf("change projection = %#v", change)
	}

	summary, err := rt.RuntimeTaskActivitySummary("tsk_0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	summaryChanges := summary["file_changes"].([]taskActivityChange)
	if summary["call_count"] != 2 || summary["change_count"] != 1 || len(summaryChanges) != 1 {
		t.Fatalf("activity summary counts changed: %#v", summary)
	}
	change.Diff = ""
	if summaryChanges[0] != change {
		t.Fatalf("activity summary should omit only diff: %#v", summaryChanges[0])
	}

	// JSON 契约：Swift 端解码器依赖这些字段名，改名必须先改 UI。
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded)
	for _, field := range []string{
		`"task_id"`, `"mode"`, `"calls"`, `"file_changes"`, `"call_count"`, `"change_count"`,
		`"id"`, `"tool"`, `"source"`, `"started_at"`, `"duration_ms"`, `"success"`, `"trace_id"`,
		`"call_id"`, `"path"`, `"action"`, `"move_to"`, `"insertions"`, `"deletions"`, `"diff"`, `"truncated"`,
	} {
		if !strings.Contains(body, field) {
			t.Fatalf("activity JSON is missing %s: %s", field, body)
		}
	}
}

// TestRuntimeTaskActivityProjectsMoveTarget 验证 move 的目标路径随活动投影下发：
// UI 靠它把源分节和目标分节一起并入同一个文件的 diff 预览。
func TestRuntimeTaskActivityProjectsMoveTarget(t *testing.T) {
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	dir := t.TempDir()
	source := filepath.Join(dir, "before.txt")
	destination := filepath.Join(dir, "after.txt")
	if err := os.WriteFile(source, []byte("content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := observability.WithTaskID(context.Background(), "tsk_0123456789abcdef")
	if _, err := rt.Call(ctx, "file_edit", map[string]any{
		"action": "move", "path": source, "new_path": destination,
	}); err != nil {
		t.Fatal(err)
	}
	result, err := rt.RuntimeTaskActivity("tsk_0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	changes := result["file_changes"].([]taskActivityChange)
	// 工具返回的路径可能已解析掉 /var → /private/var 这类符号链接，只比对目标文件名。
	if len(changes) != 1 || changes[0].Action != "move" || filepath.Base(changes[0].MoveTo) != filepath.Base(destination) || changes[0].MoveTo == "" {
		t.Fatalf("move projection = %#v", changes)
	}
}

func TestRuntimeTaskActivityUnknownTaskReturnsEmptyWindow(t *testing.T) {
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	if _, err := rt.Call(observability.WithTaskID(context.Background(), "tsk_0123456789abcdef"), "agentdock_context", nil); err != nil {
		t.Fatal(err)
	}
	result, err := rt.RuntimeTaskActivity("tsk_aaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	if result["call_count"] != 0 || result["change_count"] != 0 {
		t.Fatalf("unknown task activity = %#v", result)
	}
}

func TestAllNonTaskToolsExposeOptionalTaskIDAndAssociateCalls(t *testing.T) {
	fullCfg := config.Config{
		NexusEndpoint: "http://127.0.0.1:18777",
	}
	for _, def := range toolDefinitionsForConfig(fullCfg) {
		props, _ := def.InputSchema["properties"].(map[string]any)
		required, _ := def.InputSchema["required"].([]string)
		if def.Name == "task_create" {
			if _, ok := props["task_id"]; ok {
				t.Fatalf("task_create should not expose task_id")
			}
			continue
		}
		if def.Name == "task_manage" {
			continue
		}
		prop, ok := props["task_id"].(map[string]any)
		if !ok || prop["type"] != "string" {
			t.Fatalf("%s missing optional string task_id property: %#v", def.Name, props["task_id"])
		}
		for _, req := range required {
			if req == "task_id" {
				t.Fatalf("%s task_id must be optional, got required=%#v", def.Name, required)
			}
		}
	}

	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	if _, err := rt.Call(context.Background(), "agentdock_context", map[string]any{"task_id": "tsk_arg_001"}); err != nil {
		t.Fatal(err)
	}
	ctxWithHeader := observability.WithTaskID(context.Background(), "tsk_header_000")
	if _, err := rt.Call(ctxWithHeader, "agentdock_context", map[string]any{"task_id": "tsk_arg_002"}); err != nil {
		t.Fatal(err)
	}

	act, err := rt.RuntimeTaskActivity("tsk_arg_001")
	if err != nil {
		t.Fatal(err)
	}
	if act["call_count"] != 1 {
		t.Fatalf("tsk_arg_001 call_count = %#v, want 1", act["call_count"])
	}
	traces, err := rt.RuntimeTraces(observability.TraceQuery{TaskID: "tsk_arg_002", Summary: true})
	if err != nil {
		t.Fatal(err)
	}
	records := traces["records"].([]observability.TraceRecord)
	if len(records) != 1 || records[0].TaskID != "tsk_arg_002" {
		t.Fatalf("filtered traces = %#v", records)
	}
}

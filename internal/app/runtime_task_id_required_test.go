package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/observability"
	toolcore "github.com/uvwt/agentdock/internal/tool/core"
)

func newTaskIDTestRuntime(t *testing.T, taskIDRequired bool) *Runtime {
	t.Helper()
	root := t.TempDir()
	cfg := config.Config{
		AgentDockDefaultDir: root,
		AgentDockHome:       filepath.Join(root, ".agentdock"),
		TraceMode:           config.TraceModeMemory,
		TraceMaxRecords:     100,
		TraceBufferSize:     1,
		TraceFlushMS:        100,
		TaskIDRequired:      taskIDRequired,
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	runtime, err := NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close runtime: %v", err)
		}
	})
	return runtime
}

func toolErrorCode(err error) string {
	var toolErr *toolcore.ToolError
	if errors.As(err, &toolErr) {
		return toolErr.Code
	}
	return ""
}

// 强制模式关闭时，task_id 仍是可选关联键：不影响既有调用方。
func TestTaskIDNotRequiredByDefault(t *testing.T) {
	rt := newTaskIDTestRuntime(t, false)
	if _, err := rt.Call(context.Background(), "agentdock_context", map[string]any{}); err != nil {
		t.Fatalf("call without task_id should succeed when enforcement is off: %v", err)
	}
}

// 强制模式打开后，schema 里 task_id 进入 required，模型从契约就能看出必须带。
func TestTaskIDRequiredMarksTaskIDRequiredInSchema(t *testing.T) {
	cfg := config.Config{
		NexusEndpoint:  "http://127.0.0.1:18777",
		TaskIDRequired: true,
	}
	for _, def := range toolDefinitionsForConfig(cfg) {
		props, _ := def.InputSchema["properties"].(map[string]any)
		required, _ := def.InputSchema["required"].([]string)
		switch def.Name {
		case "task_create":
			if _, ok := props["task_id"]; ok {
				t.Fatalf("task_create should not expose task_id")
			}
			continue
		case "task_manage":
			// task_manage 自带 task_id 作为生命周期动作参数，不是注入的关联键。
			continue
		}
		found := false
		for _, name := range required {
			if name == "task_id" {
				found = true
			}
		}
		if def.Name == "workspace_context" {
			if _, ok := props["task_id"]; !ok || found {
				t.Fatalf("workspace_context must retain optional task_id, properties=%#v required=%#v", props, required)
			}
			continue
		}
		if !found {
			t.Fatalf("%s should require task_id, got required=%#v", def.Name, required)
		}
	}
}

// 强制模式打开后，缺 task_id 的调用被拒绝，且错误要告诉模型下一步怎么做。
func TestTaskIDRequiredRejectsCallWithoutTaskID(t *testing.T) {
	rt := newTaskIDTestRuntime(t, true)
	_, err := rt.Call(context.Background(), "agentdock_context", map[string]any{})
	if err == nil {
		t.Fatal("call without task_id should be rejected when enforcement is on")
	}
	if code := toolErrorCode(err); code != "TASK_ID_REQUIRED" {
		t.Fatalf("error code = %q, want TASK_ID_REQUIRED (err=%v)", code, err)
	}
	if msg := err.Error(); !strings.Contains(msg, "task_create") {
		t.Fatalf("error message should point at task_create, got %q", msg)
	}
}

// 带 task_id 的调用正常通过。
func TestTaskIDRequiredAcceptsCallWithTaskID(t *testing.T) {
	rt := newTaskIDTestRuntime(t, true)
	if _, err := rt.Call(context.Background(), "agentdock_context", map[string]any{"task_id": "tsk_required_001"}); err != nil {
		t.Fatalf("call with task_id should succeed: %v", err)
	}
}

// X-AgentDock-Task 请求头带的任务 ID 同样算数：调用方不一定走工具参数。
func TestTaskIDRequiredAcceptsTaskIDFromContext(t *testing.T) {
	rt := newTaskIDTestRuntime(t, true)
	ctx := observability.WithTaskID(context.Background(), "tsk_header_001")
	if _, err := rt.Call(ctx, "agentdock_context", map[string]any{}); err != nil {
		t.Fatalf("call with header task id should succeed: %v", err)
	}
}

// 任务工具自己不要求 task_id：task_create 正是任务 ID 的来源。
func TestTaskIDRequiredExemptsTaskTools(t *testing.T) {
	rt := newTaskIDTestRuntime(t, true)
	_, err := rt.Call(context.Background(), "task_create", map[string]any{
		"title":                 "强制任务 ID 用例",
		"goal":                  "验证强制模式不拦 task_create",
		"completion_conditions": []any{"task_create 可用"},
	})
	if err != nil {
		t.Fatalf("task_create should not require task_id: %v", err)
	}
}

// 空白 task_id 等同缺失。
func TestTaskIDRequiredRejectsBlankTaskID(t *testing.T) {
	rt := newTaskIDTestRuntime(t, true)
	_, err := rt.Call(context.Background(), "agentdock_context", map[string]any{"task_id": "   "})
	if code := toolErrorCode(err); code != "TASK_ID_REQUIRED" {
		t.Fatalf("error code = %q, want TASK_ID_REQUIRED (err=%v)", code, err)
	}
}

package mcp

import (
	"path/filepath"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/uvwt/agentdock/internal/config"
)

// 强制任务 ID 在 MCP 线路上同样生效：契约里 task_id 必填，缺了就报错。
func TestTaskIDRequiredEnforcedOverMCP(t *testing.T) {
	root := t.TempDir()
	harness := newMCPAppTestHarness(t, config.Config{
		AgentDockDefaultDir: root,
		AgentDockHome:       filepath.Join(root, ".agentdock"),
		TaskIDRequired:      true,
	})

	tools := map[string]*mcpsdk.Tool{}
	for tool, err := range harness.session.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatalf("Tools() error = %v", err)
		}
		tools[tool.Name] = tool
	}
	for _, args := range []map[string]any{{}, {"task_id": "tsk_optional_001"}} {
		workspace, err := harness.session.CallTool(t.Context(), &mcpsdk.CallToolParams{
			Name: "workspace_context", Arguments: args,
		})
		if err != nil || workspace.IsError {
			t.Fatalf("workspace_context args=%#v result=%#v err=%v", args, workspace, err)
		}
	}
	schema, ok := tools["agentdock_context"].InputSchema.(map[string]any)
	if !ok {
		t.Fatalf("agentdock_context input schema = %#v", tools["agentdock_context"].InputSchema)
	}
	required, _ := schema["required"].([]any)
	found := false
	for _, name := range required {
		if text, ok := name.(string); ok && text == "task_id" {
			found = true
		}
	}
	if !found {
		t.Fatalf("agentdock_context should require task_id, got required=%#v", required)
	}

	failed, err := harness.session.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name:      "agentdock_context",
		Arguments: map[string]any{},
	})
	if err != nil || !failed.IsError {
		t.Fatalf("call without task_id should fail, result=%#v err=%v", failed, err)
	}
	structured, ok := failed.StructuredContent.(map[string]any)
	if !ok || structured["code"] != "TASK_ID_REQUIRED" {
		t.Fatalf("call without task_id structuredContent = %#v", failed.StructuredContent)
	}

	accepted, err := harness.session.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name:      "agentdock_context",
		Arguments: map[string]any{"task_id": "tsk_mcp_001"},
	})
	if err != nil || accepted.IsError {
		t.Fatalf("call with task_id should succeed, result=%#v err=%v", accepted, err)
	}
}

// 强制关闭时，缺 task_id 的调用照旧通过。
func TestTaskIDOptionalOverMCPWhenEnforcementOff(t *testing.T) {
	root := t.TempDir()
	harness := newMCPAppTestHarness(t, config.Config{
		AgentDockDefaultDir: root,
		AgentDockHome:       filepath.Join(root, ".agentdock"),
	})
	accepted, err := harness.session.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name:      "agentdock_context",
		Arguments: map[string]any{},
	})
	if err != nil || accepted.IsError {
		t.Fatalf("call without task_id should succeed when enforcement is off, result=%#v err=%v", accepted, err)
	}
}

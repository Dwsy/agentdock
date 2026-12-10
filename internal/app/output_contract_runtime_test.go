package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/uvwt/agentdock/internal/config"
)

func assertToolResultMatchestestOutputSchema(t *testing.T, name string, result Result) map[string]any {
	t.Helper()

	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal %s result: %v", name, err)
	}
	var normalized map[string]any
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		t.Fatalf("unmarshal %s result: %v", name, err)
	}

	schemaJSON, err := json.Marshal(testOutputSchema(name))
	if err != nil {
		t.Fatalf("marshal %s output schema: %v", name, err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(schemaJSON, &schema); err != nil {
		t.Fatalf("unmarshal %s output schema: %v", name, err)
	}

	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatalf("compile %s output schema: %v", name, err)
	}
	if err := resolved.Validate(normalized); err != nil {
		t.Fatalf("%s result violates output schema: %v\nresult: %s", name, err, encoded)
	}
	return normalized
}

func TestRuntimeOutputContractDefaultToolSuccessPaths(t *testing.T) {
	runtime := newRuntimeValidationTestRuntime(t)
	root := runtime.Config().AgentDockDefaultDir
	if err := os.WriteFile(filepath.Join(root, "contract.txt"), []byte("contract-marker\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	calls := []struct {
		name string
		args map[string]any
	}{
		{name: "agentdock_context", args: map[string]any{}},
		{name: "read_file", args: map[string]any{"path": "contract.txt"}},
		{name: "tree_dir", args: map[string]any{"path": "."}},
		{name: "search_text", args: map[string]any{"path": ".", "query": "contract-marker"}},
		{name: "file_edit", args: map[string]any{"action": "replace", "path": "contract.txt", "old": "contract-marker", "new": "updated-marker", "dry_run": true}},
		{name: "bash", args: map[string]any{"cmd": "printf contract-marker", "execution_mode": "sync"}},
		{name: "session_observe", args: map[string]any{"action": "list"}},
		{name: "session_act", args: map[string]any{"action": "kill_all"}},
		{name: "task_create", args: map[string]any{"title": "Contract task", "goal": "verify task_create output", "completion_conditions": []string{"created"}}},
		{name: "task_manage", args: map[string]any{"action": "list"}},
		{name: "mcp_manage", args: map[string]any{"action": "list"}},
		{name: "mcp_tool_search", args: map[string]any{"query": "*"}},
		{name: "file_publish", args: map[string]any{"path": "contract.txt", "retention_seconds": 60}},
	}
	for _, call := range calls {
		t.Run(call.name, func(t *testing.T) {
			result, err := runtime.Call(context.Background(), call.name, call.args)
			if err != nil {
				t.Fatal(err)
			}
			assertToolResultMatchestestOutputSchema(t, call.name, result)
		})
	}
}

func TestRuntimeOutputContractRecallReadMaintain(t *testing.T) {
	store := map[string]string{
		"devices/test.md": "---\ntype: test\n---\n\n# Contract\n",
	}
	runtime, closeServer := newMemoryTestRuntime(t, store)
	defer closeServer()
	defer runtime.Close()

	calls := []struct {
		name string
		args map[string]any
	}{
		{name: "recall_read", args: map[string]any{"path": "devices/test.md"}},
		{name: "recall_maintain", args: map[string]any{"action": "list"}},
	}
	for _, call := range calls {
		t.Run(call.name, func(t *testing.T) {
			result, err := runtime.Call(context.Background(), call.name, call.args)
			if err != nil {
				t.Fatal(err)
			}
			assertToolResultMatchestestOutputSchema(t, call.name, result)
		})
	}
}

func newMemoryTestRuntime(t *testing.T, store map[string]string) (*Runtime, func()) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/v1/recall/search" {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			query := strings.ToLower(strings.TrimSpace(fmt.Sprint(payload["query"])))
			prefix := ""
			if raw, ok := payload["prefix"]; ok {
				prefix = strings.TrimSpace(fmt.Sprint(raw))
			}
			excludePrefix := ""
			if raw, ok := payload["exclude_prefix"]; ok {
				excludePrefix = strings.TrimSpace(fmt.Sprint(raw))
			}
			results := make([]map[string]any, 0, len(store))
			for path, content := range store {
				if prefix != "" && !strings.HasPrefix(path, prefix) {
					continue
				}
				if excludePrefix != "" && (path == excludePrefix || strings.HasPrefix(path, excludePrefix+"/")) {
					continue
				}
				if query == "" || strings.Contains(strings.ToLower(path+"\n"+content), query) {
					results = append(results, map[string]any{"path": path, "score": 1, "snippet": content})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "query": query, "results": results, "count": len(results)})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/recall" {
			entries := make([]map[string]any, 0, len(store))
			for path := range store {
				entries = append(entries, map[string]any{"path": path, "type": "file"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "entries": entries, "count": len(entries)})
			return
		}
		path := r.URL.Path[len("/v1/recall/"):]
		content, ok := store[path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "recall": map[string]any{
			"path": path, "content": content, "body": content,
			"frontmatter": map[string]any{"type": "test"}, "size_bytes": len(content),
		}})
	}))
	root := t.TempDir()
	cfg := config.Config{
		AgentDockDefaultDir: root,
		AgentDockHome:       filepath.Join(root, ".agentdock"),
		NexusEndpoint:       server.URL,
		NexusDeviceToken:    "test-device-token",
	}
	if err := cfg.Normalize(); err != nil {
		server.Close()
		t.Fatal(err)
	}
	runtime, err := NewRuntime(cfg)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	return runtime, server.Close
}

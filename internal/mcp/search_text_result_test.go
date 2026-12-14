package mcp

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/uvwt/agentdock/internal/config"
)

func TestSearchTextMCPContextOmittedWhenEmpty(t *testing.T) {
	for _, engine := range []string{"rg", "go_fallback"} {
		t.Run(engine, func(t *testing.T) {
			if engine == "rg" {
				if _, err := exec.LookPath("rg"); err != nil {
					t.Skip("ripgrep is unavailable")
				}
			} else {
				t.Setenv("PATH", t.TempDir())
			}
			root := t.TempDir()
			for name, payload := range map[string]string{
				"first.txt": "needle\nmiddle",
				"last.txt":  "middle\nneedle",
				"blank.txt": "start\n\nneedle\nfinish\n",
			} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(payload), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			h := newMCPAppTestHarness(t, config.Config{
				AgentDockDefaultDir: root,
				AgentDockHome:       filepath.Join(root, ".agentdock"),
			})
			for _, tt := range []struct {
				name string
				args map[string]any
				want []map[string]any
			}{
				{"default", map[string]any{"path": "first.txt", "query": "needle"}, []map[string]any{{}}},
				{"first line", map[string]any{"path": "first.txt", "query": "needle", "context_lines": 1}, []map[string]any{{"after": []any{"middle"}}}},
				{"last line", map[string]any{"path": "last.txt", "query": "needle", "context_lines": 1}, []map[string]any{{"before": []any{"middle"}}}},
				{"blank context is not empty context", map[string]any{"path": "blank.txt", "query": "needle", "context_lines": 1}, []map[string]any{{"before": []any{""}, "after": []any{"finish"}}}},
				{"no matches", map[string]any{"path": "first.txt", "query": "absent"}, []map[string]any{}},
			} {
				t.Run(tt.name, func(t *testing.T) {
					result, err := h.session.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: "search_text", Arguments: tt.args})
					if err != nil || result.IsError {
						t.Fatalf("result=%#v err=%v", result, err)
					}
					checkMatches := func(raw any) {
						t.Helper()
						res, _ := raw.(map[string]any)
						matches, ok := res["matches"].([]any)
						if !ok || len(matches) != len(tt.want) || res["engine"] != engine {
							t.Fatalf("unexpected result: %#v", res)
						}
						for i, v := range matches {
							match := v.(map[string]any)
							got := map[string]any{}
							for _, key := range []string{"before", "after"} {
								if value, ok := match[key]; ok {
									got[key] = value
								}
							}
							if !reflect.DeepEqual(got, tt.want[i]) {
								t.Fatalf("match %d context = %#v, want %#v", i, got, tt.want[i])
							}
						}
					}
					checkMatches(result.StructuredContent)
					// Legacy/MCP text clients receive the same compact representation.
					if len(result.Content) != 1 {
						t.Fatalf("expected one text result, got %#v", result.Content)
					}
					content, ok := result.Content[0].(*mcpsdk.TextContent)
					if !ok {
						t.Fatalf("expected text result, got %T", result.Content[0])
					}
					var decoded any
					if err := json.Unmarshal([]byte(content.Text), &decoded); err != nil {
						t.Fatalf("invalid text result: %v", err)
					}
					checkMatches(decoded)
				})
			}
		})
	}
}

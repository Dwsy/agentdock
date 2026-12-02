package app

import (
	"context"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/observability"
)

// delete / move 本身不产生内容差异，历史层过去只能显示一行 summary。
// trace 开启时两者都应留下可渲染的 unified diff；disk/memory 两种模式都覆盖。
func TestRuntimePathEditsRecordPreviewDiff(t *testing.T) {
	for _, mode := range []config.TraceMode{config.TraceModeDisk, config.TraceModeMemory} {
		t.Run(string(mode), func(t *testing.T) {
			rt := newTraceTestRuntime(t, mode)
			ctx := context.Background()
			if _, err := rt.Call(ctx, "file_edit", map[string]any{
				"action": "add", "path": "notes.md", "content": "# Title\nhello\n",
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := rt.Call(ctx, "file_edit", map[string]any{
				"action": "move", "path": "notes.md", "new_path": "renamed.md",
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := rt.Call(ctx, "file_edit", map[string]any{
				"action": "delete", "path": "renamed.md",
			}); err != nil {
				t.Fatal(err)
			}

			records := rt.traces.Query(observability.TraceQuery{Tool: "file_edit"})
			if len(records) != 3 {
				t.Fatalf("trace records = %d, want 3", len(records))
			}
			byAction := map[string]observability.FileChange{}
			for _, record := range records {
				if len(record.FileChanges) != 1 {
					t.Fatalf("action %s file changes = %d", record.Arguments, len(record.FileChanges))
				}
				change := record.FileChanges[0]
				byAction[change.Action] = change
			}

			move := byAction["move"]
			if move.Diff == "" || !strings.Contains(move.Diff, "rename from notes.md") || !strings.Contains(move.Diff, "rename to renamed.md") {
				t.Fatalf("move diff = %q", move.Diff)
			}
			if !strings.Contains(move.Diff, "# Title") {
				t.Fatalf("move diff lost file body: %q", move.Diff)
			}

			deleted := byAction["delete"]
			if deleted.Diff == "" || !strings.Contains(deleted.Diff, "-# Title") || !strings.Contains(deleted.Diff, "-hello") {
				t.Fatalf("delete diff = %q", deleted.Diff)
			}
		})
	}
}

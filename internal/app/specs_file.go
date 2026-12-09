package app

import (
	"context"

	toolfile "github.com/uvwt/agentdock/internal/tool/file"
)

func fileToolSpecs() []ToolSpec {
	return []ToolSpec{
		{Name: "read_file", Contract: fileToolContract, Title: "Read file", Description: toolfile.ToolDescription("Read a UTF-8 text file slice. Output is truncated to 2000 lines or 50KB (whichever is hit first); use start_line/end_line or a larger max_bytes to continue. Supports normal Host paths and host-issued skill:// resources. For Skills, pass the exact file URI returned by agentdock_context or workspace_context; do not construct one from a bare Skill name. When RTK read compression is enabled the content is filtered (comments and blank noise may be dropped) while start_line/end_line still refer to the original file; the result reports rtk_filtered and rtk_level. Do not use filtered content as an exact patch source."), Annotations: readOnlyToolAnnotations(false), Handler: typedToolHandler("read_file", func(ctx context.Context, r *Runtime, request toolfile.ReadRequest) (Result, error) {
			return r.files.ReadFile(ctx, request)
		})},
		{Name: "tree_dir", Contract: fileToolContract, Title: "Show directory tree", Description: toolfile.ToolDescription("Show a directory tree with explicit depth, glob filters, and entry-type filtering. Output is a compact tree text block by default (one node per line, directories end with '/'), which costs far fewer tokens than a flat entry list; set format=entries when you need per-entry size and modification metadata. Glob patterns are relative to path: * stays within one path segment and ** crosses directories. Relative paths resolve from ~/AgentDock; absolute and ~/ paths use Host rules."), Annotations: readOnlyToolAnnotations(false), Handler: typedToolHandler("tree_dir", func(ctx context.Context, r *Runtime, request toolfile.TreeRequest) (Result, error) {
			return r.files.TreeDir(ctx, request)
		})},
		{Name: "search_text", Contract: fileToolContract, Title: "Search text", Description: toolfile.ToolDescription("Search UTF-8 files for text or regex matches. Returns up to 20 matches by default; set max_results to request a different limit. Relative paths search ~/AgentDock by default; absolute paths are allowed."), Annotations: readOnlyToolAnnotations(false), Handler: typedToolHandler("search_text", func(ctx context.Context, r *Runtime, request toolfile.SearchRequest) (Result, error) {
			return r.files.SearchText(ctx, request)
		})},
		{Name: "file_edit", Contract: fileToolContract, Title: "Edit file", Description: toolfile.EditDescription("Edit files through one action-based entrypoint: replace, patch, add, delete, or move. Relative paths resolve from ~/AgentDock; absolute and ~/ paths use Host rules. Returns success plus counts only; use read_file to inspect changes."), Annotations: mutatingToolAnnotations(true, false), Handler: typedToolHandler("file_edit", func(ctx context.Context, r *Runtime, request toolfile.EditRequest) (Result, error) {
			return r.files.Edit(ctx, request)
		})},
	}
}

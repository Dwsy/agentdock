package app

import (
	"strings"

	toolcommand "github.com/uvwt/agentdock/internal/tool/command"
	toolcore "github.com/uvwt/agentdock/internal/tool/core"
	toolfile "github.com/uvwt/agentdock/internal/tool/file"
)

// indexTaskPaths 把本次调用关联的路径写进任务路径索引。
//
// 只收两类：file_edit 真正改动过的文件（含 move 的目标），以及命令执行的工作
// 目录。读取类调用（read_file / search_text / tree_dir）不进索引——它们量大，
// 且不代表「任务动过这个文件」，写进去只会把真正的改动淹没。
//
// 路径统一解析成绝对路径后入库：工具结果里带的是展示路径（可能是相对的），
// 按绝对文件路径反查时相对路径匹配不上。
func (r *Runtime) indexTaskPaths(taskID, tool string, args map[string]any, result *Result, success bool) {
	if r == nil || r.taskPaths == nil || taskID == "" || !success || result == nil {
		return
	}
	var paths []string
	switch tool {
	case "file_edit":
		paths = append(paths, editedFilePaths(args, result)...)
	case toolcommand.ToolBash:
		paths = append(paths, commandWorkdir(args, result)...)
	}
	if len(paths) == 0 {
		return
	}
	r.taskPaths.Record(taskID, r.absoluteTaskPaths(paths))
}

// absoluteTaskPaths 把展示路径解析成绝对路径。解析失败（比如父目录已删除）
// 时保留原样：相对路径仍能按子串命中，总比丢一条关联好。
func (r *Runtime) absoluteTaskPaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		indexed := path
		if r.ws != nil {
			if resolved, err := r.ws.ResolveForWrite(path); err == nil && resolved.Abs != "" {
				indexed = resolved.Abs
			}
		}
		if _, exists := seen[indexed]; exists {
			continue
		}
		seen[indexed] = struct{}{}
		out = append(out, indexed)
	}
	return out
}

// editedFilePaths 只解出 file_edit 改动过的路径，不做 diff 统计：索引不需要
// 行数，也不该为它重算一遍差异。
func editedFilePaths(args map[string]any, result *Result) []string {
	payload := map[string]any(*result)
	if dryRun, _ := payload["dry_run"].(bool); dryRun {
		return nil
	}
	if changed, ok := payload["changed"].(bool); ok && !changed {
		return nil
	}
	// file_edit 把完整编辑结果放在进程内键里，模型侧只收到精简摘要。
	if history, ok := payload[toolfile.FileEditHistoryKey].(toolcore.Result); ok {
		payload = map[string]any(history)
	}
	action, _ := payload["action"].(string)
	if action == "" {
		action, _ = args["action"].(string)
	}
	files := traceAffectedFiles(payload["affected_files"], action)
	if len(files) == 0 {
		path, _ := payload["path"].(string)
		if path == "" {
			path, _ = args["path"].(string)
		}
		if path == "" {
			return nil
		}
		paths := []string{path}
		if movedTo, _ := payload["new_path"].(string); movedTo != "" {
			paths = append(paths, movedTo)
		}
		return paths
	}
	paths := make([]string, 0, len(files)*2)
	for _, file := range files {
		paths = append(paths, file.path)
		if file.moveTo != "" {
			paths = append(paths, file.moveTo)
		}
	}
	return paths
}

// commandWorkdir 取命令实际执行的工作目录：结果里的值是解析后的，优先用它。
func commandWorkdir(args map[string]any, result *Result) []string {
	if workdir, _ := (*result)["workdir"].(string); strings.TrimSpace(workdir) != "" {
		return []string{workdir}
	}
	if workdir, _ := args["workdir"].(string); strings.TrimSpace(workdir) != "" {
		return []string{workdir}
	}
	return nil
}

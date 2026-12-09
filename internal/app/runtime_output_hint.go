package app

import (
	"context"
	"slices"
	"strings"

	toolcoderun "github.com/uvwt/agentdock/internal/tool/coderun"
	toolcommand "github.com/uvwt/agentdock/internal/tool/command"
)

// codeRunHint 是 bash 输出被截断、且 run_code 可用时追加给模型的下一步建议。
//
// 截断后的 stdout/stderr 只是尾部片段，完整内容在 full_output_path 指向的外挂文件里。
// 把这个文件整份读回上下文会再次撑爆预算；run_code 能把「取数据 + 过滤」都留在沙箱里，
// 只把需要的字段带回来，所以这条提示优先推荐它，而不是让模型逐段读外挂文件。
const codeRunHint = "Prefer run_code next: fetch this output inside the sandbox with tools.bash(...), " +
	"filter or aggregate it there, and return only the fields you need instead of loading the full output into context."

type codeRunCallContextKey struct{}

// withCodeRunCall 标记「本次调用由 run_code 沙箱发起」。
func withCodeRunCall(ctx context.Context) context.Context {
	return context.WithValue(ctx, codeRunCallContextKey{}, true)
}

func isCodeRunCall(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	marked, _ := ctx.Value(codeRunCallContextKey{}).(bool)
	return marked
}

// attachCodeRunHint 在 bash 输出被截断后，把「用 run_code 处理大输出」写进截断提示。
//
// 只推荐当前工具档案里真正可调用的工具：run_code 被关掉时补一句调不动的建议，
// 模型只会白白浪费一轮调用。调用本身来自 run_code 沙箱时也跳过——沙箱内部再推荐
// 一次沙箱没有意义。
func (r *Runtime) attachCodeRunHint(ctx context.Context, name string, result *Result) {
	if name != toolcommand.ToolBash || result == nil || *result == nil {
		return
	}
	if isCodeRunCall(ctx) || !commandOutputTruncated(*result) {
		return
	}
	if !r.toolAvailable(toolcoderun.ToolName) {
		return
	}
	notice, _ := (*result)["output_notice"].(string)
	if notice = strings.TrimSpace(notice); notice == "" {
		(*result)["output_notice"] = codeRunHint
		return
	}
	(*result)["output_notice"] = notice + " " + codeRunHint
}

// commandOutputTruncated 读取命令结果里的截断标记。
// 截断与完整输出外挂共用 session 层的同一个 Spilled 判定，所以只认这两个字段。
func commandOutputTruncated(result Result) bool {
	for _, key := range []string{"stdout_truncated", "stderr_truncated"} {
		if truncated, ok := result[key].(bool); ok && truncated {
			return true
		}
	}
	return false
}

// toolAvailable 判断工具在当前配置与工具档案下是否真的可调用。
func (r *Runtime) toolAvailable(name string) bool {
	if !slices.Contains(r.toolNames, name) {
		return false
	}
	state, _ := r.toolProfiles.snapshot()
	return state.enabled(name)
}

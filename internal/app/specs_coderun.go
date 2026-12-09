package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/tool/coderun"
	toolmcp "github.com/uvwt/agentdock/internal/tool/mcp"
)

func codeRunToolSpecs() []ToolSpec {
	return []ToolSpec{{
		Name:  coderun.ToolName,
		Title: "Compose AgentDock tools with JavaScript",
		Description: "Run an async JavaScript function body with optional args. For example: " +
			"const results = await Promise.all([tools.agentdock_context({}), tools.tree_dir({path: args.path})]); return results[1].tree; " +
			"Run commands with tools.bash({cmd: args.cmd}). Use console.log for diagnostics and return only the fields you need. For dynamic MCP tools use " +
			"tools.mcp_tool_call({name: 'server:tool', arguments: {...}}). Limit: 32 calls, 8 concurrent, 15 seconds.",
		Contract: func(_ string, _ config.Config) (ToolContract, bool) {
			return ToolContract{InputSchema: coderun.InputSchema(), OutputSchema: coderun.OutputSchema()}, true
		},
		Annotations: mutatingToolAnnotations(true, true),
		Handler: typedToolHandler(coderun.ToolName, func(ctx context.Context, r *Runtime, req coderun.Request) (Result, error) {
			out, err := coderun.Run(ctx, req, r.callCodeTool)
			if err != nil {
				return nil, toolErrorCause("CODE_EXECUTION_FAILED", err.Error(), "runtime", nil, err)
			}
			return Result{"result": out.Result, "logs": out.Logs}, nil
		}),
	}}
}

func (r *Runtime) callCodeTool(ctx context.Context, name string, args map[string]any) (any, error) {
	// 标记调用来源：bash 截断时不再向沙箱内部重复推荐 run_code。
	ctx = withCodeRunCall(ctx)
	result, err := r.Call(ctx, name, args)
	if err != nil {
		var toolErr *ToolError
		if errors.As(err, &toolErr) {
			return nil, fmt.Errorf("%s: %w", toolErr.Code, err)
		}
		return nil, err
	}
	if name == toolmcp.ToolCall {
		remote, _ := result["result"].(map[string]any)
		return codeRemoteResult(remote)
	}
	return result, nil
}

func codeRemoteResult(remote map[string]any) (any, error) {
	if remote == nil {
		return nil, errors.New("invalid dynamic MCP tool response")
	}
	var isError bool
	if value, present := remote["isError"]; present {
		var ok bool
		isError, ok = value.(bool)
		if !ok {
			return nil, errors.New("invalid dynamic MCP isError flag")
		}
	}
	content, _ := remote["content"].([]any)
	var texts []string
	for _, item := range content {
		part, _ := item.(map[string]any)
		if part["type"] == "text" {
			if text, ok := part["text"].(string); ok {
				texts = append(texts, text)
			}
		}
	}
	text := strings.Join(texts, "\n")
	if isError {
		if text == "" {
			text = "dynamic MCP tool reported an error"
		}
		return nil, errors.New(text)
	}
	if structured := remote["structuredContent"]; structured != nil {
		return structured, nil
	}
	if len(texts) != len(content) {
		return content, nil
	}
	if json.Valid([]byte(text)) {
		return json.RawMessage(text), nil
	}
	return text, nil
}

package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/fs/atomicfile"
	"github.com/uvwt/agentdock/internal/observability"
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
			"tools.mcp_tool_call({name: 'server:tool', arguments: {...}}). Supply the body either inline as code, or as path to a script file (relative paths resolve from the default working directory, same as read_file) — exactly one of the two. Set persist=true with code to save it under the trace root first and get saved_path back, so you can file_edit and re-run by path instead of resending the whole script. Limit: 128 calls, 8 concurrent, 15 seconds.",
		Contract: func(_ string, _ config.Config) (ToolContract, bool) {
			return ToolContract{InputSchema: coderun.InputSchema(), OutputSchema: coderun.OutputSchema()}, true
		},
		Annotations: mutatingToolAnnotations(true, true),
		Handler: typedToolHandler(coderun.ToolName, func(ctx context.Context, r *Runtime, req coderun.Request) (Result, error) {
			out, err := coderun.Run(ctx, req, r.callCodeTool, r.resolveCodeScriptPath, persistCodeScript, r.codeRunPersistDir())
			if err != nil {
				details := map[string]any{}
				var persistErr *coderun.PersistError
				if errors.As(err, &persistErr) && persistErr.SavedPath != "" {
					// The saved file is how the model recovers: it edits
					// saved_path and re-runs by path. Dropping it on the
					// error path would force a full resend.
					details["saved_path"] = persistErr.SavedPath
				}
				return nil, toolErrorCause("CODE_EXECUTION_FAILED", err.Error(), "runtime", details, err)
			}
			result := Result{"result": out.Result, "logs": out.Logs}
			if out.SavedPath != "" {
				result["saved_path"] = out.SavedPath
			}
			return result, nil
		}),
	}}
}

// resolveCodeScriptPath resolves a script path the same way read_file does:
// relative to the default working directory, with symlink parents evaluated.
func (r *Runtime) resolveCodeScriptPath(raw string) (string, error) {
	resolved, err := r.ws.ResolveExisting(raw)
	if err != nil {
		return "", err
	}
	return resolved.Abs, nil
}

// codeRunPersistDir is the directory persisted scripts live in. trace mode
// off still gets a home under AgentDockHome/traces so saved_path stays
// absolute and stable; retention/cleanup of traces then owns these files.
func (r *Runtime) codeRunPersistDir() string {
	if r.traces != nil && r.traces.Mode() == observability.TraceModeDisk && r.traces.RootDir() != "" {
		return filepath.Join(r.traces.RootDir(), "coderun")
	}
	return filepath.Join(r.cfg.AgentDockHome, "traces", "coderun")
}

// persistCodeScript writes inline code to a fresh file under dir. The name
// carries a timestamp plus random suffix so concurrent runs never collide
// and never overwrite a script another run is about to edit.
func persistCodeScript(dir string, code []byte) (string, error) {
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return "", fmt.Errorf("generate script name: %w", err)
	}
	name := fmt.Sprintf("%s-%s.mjs", time.Now().UTC().Format("20060102-150405"), hex.EncodeToString(suffix))
	path := filepath.Join(dir, name)
	if err := atomicfile.Write(path, code, 0o600); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve persisted script path: %w", err)
	}
	return abs, nil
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

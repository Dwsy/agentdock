package coderun

import toolcontract "github.com/uvwt/agentdock/internal/tool/contract"

// ToolName is the public MCP tool name.
const ToolName = "run_code"

// Request provides an async JavaScript function body and its optional input.
// Code and Path are mutually exclusive ways to supply that body: inline Code
// travels with the call, while Path lets the model keep the script in a file
// and re-run it after small edits instead of resending the whole script.
//
// Persist only applies to inline Code. When true the server writes Code to a
// fresh file under the trace root before running it and reports the path as
// saved_path, so the model can switch to Path-based runs (and file_edit)
// without a separate write round-trip. Persist with Path is rejected because
// a file-backed script is already persisted.
type Request struct {
	Code    string         `json:"code,omitempty"`
	Path    string         `json:"path,omitempty"`
	Persist bool           `json:"persist,omitempty"`
	Args    map[string]any `json:"args,omitempty"`
	Intent  string         `json:"intent,omitempty"`
}

// InputSchema describes the run_code request.
func InputSchema() map[string]any {
	code := toolcontract.String("Async JavaScript function body. Use await tools.<name>(arguments) and return the fields you need. Mutually exclusive with path; exactly one of code/path is required.")
	code["minLength"] = 1
	code["maxLength"] = maxCodeBytes
	schema := toolcontract.InputObject(map[string]any{
		"code":    code,
		"path":    toolcontract.String("Path to a script file containing the same async function body as code (tools/args/console are injected; no module system, imports, or top-level return outside the body). Relative paths resolve from the default working directory, like read_file. Mutually exclusive with code; exactly one of code/path is required."),
		"persist": toolcontract.Boolean("Optional, default false. Only valid with code: writes the inline code to a server-generated file under the trace root before running and returns it as saved_path, so later runs can use path (or file_edit) instead of resending the whole script."),
		"args":    toolcontract.OpenObject("Optional JSON object exposed to JavaScript as args. Defaults to {}."),
		"intent":  toolcontract.BoundedString(toolcontract.IntentDescription, toolcontract.IntentMaxLength),
	})
	// code 与 path 是提供脚本体的两种互斥方式：必须且只能给一个。少了这个约束，
	// 空入参和「两个都给」都能通过 schema 校验，只能等运行期才报错。
	schema["oneOf"] = []map[string]any{
		{"type": "object", "required": []string{"code"}},
		{"type": "object", "required": []string{"path"}},
	}
	return schema
}

// OutputSchema describes the selected result and captured console output.
func OutputSchema() map[string]any {
	return toolcontract.OutputObject(map[string]any{
		"result":     map[string]any{"description": "The JSON value returned by the script, or null if it returned nothing."},
		"logs":       toolcontract.String("Captured console output, including a marker if truncated."),
		"saved_path": toolcontract.String("Absolute path of the persisted script file. Present only when persist=true was accepted, including when execution then failed; absent otherwise."),
	}, "result", "logs")
}

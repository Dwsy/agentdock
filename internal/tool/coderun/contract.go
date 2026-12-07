package coderun

import toolcontract "github.com/uvwt/agentdock/internal/tool/contract"

// ToolName is the public MCP tool name.
const ToolName = "run_code"

// Request provides an async JavaScript function body and its optional input.
type Request struct {
	Code   string         `json:"code"`
	Args   map[string]any `json:"args,omitempty"`
	Intent string         `json:"intent,omitempty"`
}

// InputSchema describes the run_code request.
func InputSchema() map[string]any {
	code := toolcontract.String("Async JavaScript function body. Use await tools.<name>(arguments) and return the fields you need.")
	code["minLength"] = 1
	code["maxLength"] = maxCodeBytes
	return toolcontract.InputObject(map[string]any{
		"code":   code,
		"args":   toolcontract.OpenObject("Optional JSON object exposed to JavaScript as args. Defaults to {}."),
		"intent": toolcontract.BoundedString("Optional one-sentence reason you are composing this script. Shown to humans in the AgentDock control panel trace list.", toolcontract.IntentMaxLength),
	}, "code")
}

// OutputSchema describes the selected result and captured console output.
func OutputSchema() map[string]any {
	return toolcontract.OutputObject(map[string]any{
		"result": map[string]any{"description": "The JSON value returned by the script, or null if it returned nothing."},
		"logs":   toolcontract.String("Captured console output, including a marker if truncated."),
	}, "result", "logs")
}

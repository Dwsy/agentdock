package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRunCodeMCPStdio(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the Core executable for the stdio test")
	}
	root := t.TempDir()
	exe := filepath.Join(root, "agentdock")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	build := exec.Command("go", "build", "-o", exe, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build Core: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("visible only if requested"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitStarted, waitStopped := make(chan struct{}), make(chan struct{})
	upstream := codeTestUpstream(waitStarted, waitStopped)
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server := exec.CommandContext(ctx, exe, "--stdio", "--browser-enabled=false", "--usage-count-mode=chars")
	server.Env = []string{
		"HOME=" + root, "USERPROFILE=" + root,
		"AGENTDOCK_HOME=" + filepath.Join(root, ".agentdock"),
		"AGENTDOCK_DEFAULT_DIR=" + root,
		"AGENTDOCK_TRACE_MODE=memory",
	}
	if runtime.GOOS == "windows" {
		server.Env = append(server.Env, "PATH="+os.Getenv("PATH"), "SystemRoot="+os.Getenv("SystemRoot"))
	}
	server.Stderr = os.Stderr
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcpsdk.CommandTransport{Command: server}, nil)
	if err != nil {
		t.Fatalf("connect to stdio: %v", err)
	}
	defer session.Close()
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(listed.Tools, func(tool *mcpsdk.Tool) bool { return tool.Name == "run_code" })
	if i < 0 {
		t.Fatal("run_code missing from tools/list")
	}
	tool := listed.Tools[i]
	if a := tool.Annotations; a == nil || a.ReadOnlyHint || a.IdempotentHint || a.OpenWorldHint == nil || !*a.OpenWorldHint || a.DestructiveHint == nil || !*a.DestructiveHint {
		t.Fatalf("unsafe annotation defaults: %+v", a)
	}
	input := resolveCodeTestSchema(t, tool.InputSchema)
	output := resolveCodeTestSchema(t, tool.OutputSchema)
	if err := input.Validate(map[string]any{"code": "return args.label", "args": map[string]any{"label": "x"}}); err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{{}, {"code": ""}, {"code": "return 1", "args": []any{}}, {"code": "return 1", "extra": true}} {
		if err := input.Validate(args); err == nil {
			t.Fatalf("schema accepted invalid arguments: %v", args)
		}
	}

	call := func(name string, args map[string]any, wantError bool) *mcpsdk.CallToolResult {
		t.Helper()
		res, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError != wantError {
			t.Fatalf("%s: expected isError=%v, got %+v, %v", name, wantError, res, err)
		}
		return res
	}
	run := func(code string, args map[string]any) map[string]any {
		t.Helper()
		input := map[string]any{"code": code}
		if args != nil {
			input["args"] = args
		}
		res := call("run_code", input, false)
		if err := output.Validate(res.StructuredContent); err != nil {
			t.Fatalf("run_code result violates listed output schema: %v", err)
		}
		if len(res.Content) != 1 || res.Content[0].(*mcpsdk.TextContent).Text == "" {
			t.Fatalf("missing MCP text content: %+v", res)
		}
		return res.StructuredContent.(map[string]any)
	}

	commandTools := 0
	for _, tool := range listed.Tools {
		switch tool.Name {
		case "exec_command":
			t.Error("legacy command name advertised in tools/list")
		case "bash":
			commandTools++
		}
	}
	if commandTools != 1 {
		t.Fatalf("tools/list contains %d bash descriptors, want 1", commandTools)
	}
	cmd := "printf bash-marker"
	if runtime.GOOS == "windows" {
		cmd = "echo bash-marker"
	}
	for _, name := range []string{"bash", "exec_command"} {
		res := call(name, map[string]any{"cmd": cmd, "execution_mode": "sync"}, false)
		payload := res.StructuredContent.(map[string]any)
		stdout, _ := payload["stdout"].(string)
		if strings.TrimSpace(stdout) != "bash-marker" || payload["command_ok"] != true {
			t.Fatalf("%s result = %#v", name, payload)
		}
	}
	command := run(`
const {stdout, command_ok} = await tools.bash({cmd: args.cmd, execution_mode: 'sync'});
return [stdout.trim(), command_ok];`, map[string]any{"cmd": cmd})
	commandJSON, _ := json.Marshal(command["result"])
	if string(commandJSON) != `["bash-marker",true]` {
		t.Fatalf("tools.bash result = %s", commandJSON)
	}

	got := run(`
const [file, dir] = await Promise.all([tools.read_file({path: args.path}), tools.list_dir({path: '.'})]);
console.info('files', dir.entries.some(e => e.name === args.path));
return {found: !!file.path, label: args.label, hostAPIs: [typeof require, typeof fetch, typeof process]};`,
		map[string]any{"path": "notes.txt", "label": "selected"})
	encoded, _ := json.Marshal(got)
	if string(encoded) != `{"logs":"files true\n","result":{"found":true,"hostAPIs":["undefined","undefined","undefined"],"label":"selected"}}` {
		t.Fatalf("unexpected selected result: %s", encoded)
	}
	for _, tc := range []struct{ code, text string }{
		{`console.log('before'); await tools.run_code({code: 'return 1'});`, "cannot call itself"},
		{`await tools.browser_session({});`, "UNKNOWN_TOOL"},
		{`await tools.read_file({});`, "INVALID_ARGUMENT"},
		{`throw new Error('script failure')`, "script failure"},
	} {
		res := call("run_code", map[string]any{"code": tc.code}, true)
		text := res.Content[0].(*mcpsdk.TextContent).Text
		if !strings.Contains(text, tc.text) || (strings.Contains(tc.code, "before") && !strings.Contains(text, "before")) {
			t.Fatalf("expected %q in %s", tc.text, text)
		}
	}

	call("mcp_manage", map[string]any{"action": "add", "name": "demo", "description": "Test upstream", "transport": "streamable_http", "url": upstream.URL}, false)
	dynamic := run(`
const invoke = text => tools.mcp_tool_call({name: 'demo:echo', arguments: {text}});
const structured = await invoke('structured');
const sameName = await tools.mcp_tool_call({name: 'demo:exec_command', arguments: {text: 'plain'}});
const json = await invoke('json');
const plain = await invoke('plain');
const image = await invoke('image');
let upstream, schema;
try { await invoke('fail'); } catch (e) { upstream = e.message.includes('upstream failure'); }
try { await invoke(42); } catch (e) { schema = e.message.includes('MCP_ARGUMENT_INVALID'); }
return [structured.keep, json.keep, plain, image[0].type, upstream, schema, sameName];`, nil)
	encoded, _ = json.Marshal(dynamic["result"])
	if string(encoded) != `["structured","json","plain","image",true,true,"plain"]` {
		t.Fatalf("dynamic MCP result = %s", encoded)
	}
	res := call("run_code", map[string]any{"code": `await tools.mcp_tool_call({name: 'demo:echo', arguments: {text: 'fail'}});`}, true)
	if !strings.Contains(res.Content[0].(*mcpsdk.TextContent).Text, "upstream failure") {
		t.Fatalf("missing upstream failure: %+v", res)
	}
	callCtx, cancelCall := context.WithCancel(ctx)
	defer cancelCall()
	callDone := make(chan error, 1)
	go func() {
		_, err := session.CallTool(callCtx, &mcpsdk.CallToolParams{Name: "run_code", Arguments: map[string]any{
			"code": `await tools.mcp_tool_call({name: 'demo:echo', arguments: {text: 'wait'}});`,
		}})
		callDone <- err
	}()
	select {
	case <-waitStarted:
	case err := <-callDone:
		t.Fatalf("script exited before reaching upstream: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("script did not reach upstream")
	}
	cancelCall()
	select {
	case <-waitStopped:
	case <-time.After(5 * time.Second):
		t.Fatal("MCP cancellation did not reach upstream")
	}
	call("mcp_manage", map[string]any{"action": "disable", "name": "demo"}, false)
	denied := run(`try { await tools.mcp_tool_call({name: 'demo:echo', arguments: {text: 'structured'}}); } catch (e) { return e.message; }`, nil)
	if msg, _ := denied["result"].(string); !strings.Contains(msg, "MCP_SERVER_DISABLED") {
		t.Fatalf("disabled dynamic MCP server was not rejected: %v", denied)
	}
}

func resolveCodeTestSchema(t *testing.T, value any) *jsonschema.Resolved {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func codeTestUpstream(waitStarted, waitStopped chan struct{}) *httptest.Server {
	upstream := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "demo", Version: "1"}, nil)
	mcpsdk.AddTool(upstream, &mcpsdk.Tool{Name: "exec_command"}, func(_ context.Context, _ *mcpsdk.CallToolRequest, args struct {
		Text string `json:"text"`
	}) (*mcpsdk.CallToolResult, any, error) {
		return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: args.Text}}}, nil, nil
	})
	upstream.AddTool(&mcpsdk.Tool{Name: "echo", InputSchema: map[string]any{
		"type": "object", "required": []string{"text"},
		"properties": map[string]any{"text": map[string]any{"type": "string"}},
	}}, func(ctx context.Context, req *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		var args struct{ Text string }
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		res := &mcpsdk.CallToolResult{}
		text := args.Text
		switch text {
		case "structured":
			res.StructuredContent = map[string]any{"keep": "structured", "ignored": "extra data"}
			text = "ignored text"
		case "json":
			text = `{"keep":"json"}`
		case "image":
			res.Content = []mcpsdk.Content{&mcpsdk.ImageContent{Data: []byte{0, 1}, MIMEType: "image/png"}}
			return res, nil
		case "fail":
			res.IsError = true
			text = "upstream failure"
		case "wait":
			close(waitStarted)
			select {
			case <-ctx.Done():
				close(waitStopped)
				return nil, ctx.Err()
			case <-time.After(10 * time.Second):
			}
		}
		res.Content = []mcpsdk.Content{&mcpsdk.TextContent{Text: text}}
		return res, nil
	})
	handler := mcpsdk.NewStreamableHTTPHandler(func(_ *http.Request) *mcpsdk.Server { return upstream }, &mcpsdk.StreamableHTTPOptions{Stateless: true, PropagateRequestCancellation: true})
	return httptest.NewServer(handler)
}

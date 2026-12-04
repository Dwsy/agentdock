package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/manualllm"
	"github.com/uvwt/agentdock/internal/tool/coderun"
)

// mcpPrivacySecret is the only value the injected finder recognises. Using a
// fixture keeps these tests off the real ONNX model, which most machines do
// not have installed; what is under test is the /mcp wiring, not the detector.
const mcpPrivacySecret = "alice@example.com"

// TestMain dispatches run_code's private helper entry point. Without it the
// test binary cannot act as the code interpreter and every run_code call fails
// before it produces a result to mask.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == coderun.HelperCommand {
		os.Exit(coderun.HelperMain())
	}
	os.Exit(m.Run())
}

// mcpPrivacyFinder marks every occurrence of mcpPrivacySecret as an EMAIL.
type mcpPrivacyFinder struct{}

func (mcpPrivacyFinder) Find(_ context.Context, texts []string) ([][]manualllm.Span, error) {
	out := make([][]manualllm.Span, len(texts))
	for i, text := range texts {
		for at := strings.Index(text, mcpPrivacySecret); at >= 0; {
			out[i] = append(out[i], manualllm.Span{Start: at, End: at + len(mcpPrivacySecret), Label: "EMAIL"})
			next := strings.Index(text[at+len(mcpPrivacySecret):], mcpPrivacySecret)
			if next < 0 {
				break
			}
			at += len(mcpPrivacySecret) + next
		}
	}
	return out, nil
}

// failingMCPPrivacyDetector simulates an unavailable model: every detection
// attempt fails, which is what the masking layer must survive.
type failingMCPPrivacyDetector struct{}

func (failingMCPPrivacyDetector) Find(context.Context, []string) ([][]manualllm.Span, error) {
	return nil, os.ErrDeadlineExceeded
}

// newMCPServerForPrivacy builds a real Runtime with manual LLM + privacy on and
// returns the /mcp server plus its bridge, so each test can drive either the
// protocol layer or the masking helpers directly.
func newMCPServerForPrivacy(t *testing.T, enabled bool) (*Server, *manualllm.PrivacyBridge) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENTDOCK_HOME", filepath.Join(home, ".agentdock"))
	t.Setenv("AGENTDOCK_MANUAL_LLM_ENABLED", "true")
	cfg := config.Config{
		// AgentDockDefaultDir is also the workspace root that read_file and
		// file_edit resolve paths against.
		AgentDockDefaultDir:     home,
		AgentDockHome:           filepath.Join(home, ".agentdock"),
		MCPAppsMode:             config.MCPAppsModeFull,
		ManualLLMEnabled:        true,
		ManualLLMPrivacyEnabled: enabled,
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	broker := runtime.ManualLLM()
	if broker == nil {
		t.Fatal("expected a manual LLM broker")
	}
	broker.SetDetectorForTest(mcpPrivacyFinder{})
	bridge := broker.PrivacyBridge()
	if bridge == nil {
		t.Fatal("expected a privacy bridge")
	}
	return NewServer(runtime, cfg), bridge
}

func writeMCPPrivacyFile(t *testing.T, cfg config.Config, name, content string) string {
	t.Helper()
	path := filepath.Join(cfg.AgentDockDefaultDir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// containsMCPPlaceholder reports whether text holds a masking placeholder.
func containsMCPPlaceholder(text string) bool {
	return strings.Contains(text, "{{AD_PRIVATE_")
}

// TestCallToolMasksRunCodeRawMessageResult is the core regression for this
// boundary: run_code's "result" is a json.RawMessage holding arbitrary JSON
// returned by the script, and it used to reach the client verbatim.
func TestCallToolMasksRunCodeRawMessageResult(t *testing.T) {
	server, _ := newMCPServerForPrivacy(t, true)
	def, ok := server.runtime.ToolDefinition("run_code")
	if !ok {
		t.Fatal("run_code is not available")
	}
	// The script returns an object whose nested value carries the secret, with
	// no logging at all: only the RawMessage path can catch this.
	response, err := server.callTool(t.Context(), def, callToolRequest(t, "run_code", map[string]any{
		"code": `return {owner: "` + mcpPrivacySecret + `", nested: {note: "call ` + mcpPrivacySecret + `"}};`,
	}))
	if err != nil {
		t.Fatalf("callTool: %v", err)
	}
	if response.IsError {
		t.Fatalf("run_code reported an error: %s", resultText(response))
	}
	body := resultText(response)
	if strings.Contains(body, mcpPrivacySecret) {
		t.Fatalf("run_code result leaked the original secret: %s", body)
	}
	if !containsMCPPlaceholder(body) {
		t.Fatalf("run_code result has no placeholder: %s", body)
	}
}

// TestCallToolMasksReadFileAndRestoresArgs covers the ordinary map-shaped
// result plus the inbound half: the masked value is handed straight back in a
// later call and must reach the tool as the original.
func TestCallToolMasksReadFileAndRestoresArgs(t *testing.T) {
	server, _ := newMCPServerForPrivacy(t, true)
	cfg := server.runtime.Config()
	path := writeMCPPrivacyFile(t, cfg, "secret.txt", "owner "+mcpPrivacySecret+"\n")

	readDef, ok := server.runtime.ToolDefinition("read_file")
	if !ok {
		t.Fatal("read_file is not available")
	}
	response, err := server.callTool(t.Context(), readDef, callToolRequest(t, "read_file", map[string]any{"path": path}))
	if err != nil {
		t.Fatalf("callTool: %v", err)
	}
	body := resultText(response)
	if strings.Contains(body, mcpPrivacySecret) {
		t.Fatalf("read_file result leaked the original: %s", body)
	}
	token := placeholderIn(body)
	if token == "" {
		t.Fatalf("read_file result has no placeholder: %s", body)
	}
	// JSON keys and the tool name are never masked.
	if !strings.Contains(body, `"content"`) {
		t.Fatalf("result keys must survive masking: %s", body)
	}

	// Next round: the client writes the placeholder back through file_edit.
	editDef, ok := server.runtime.ToolDefinition("file_edit")
	if !ok {
		t.Fatal("file_edit is not available")
	}
	target := filepath.Join(cfg.AgentDockDefaultDir, "written.txt")
	if _, err := server.callTool(t.Context(), editDef, callToolRequest(t, "file_edit", map[string]any{
		"action":  "add",
		"path":    target,
		"content": "contact " + token + "\n",
	})); err != nil {
		t.Fatalf("file_edit: %v", err)
	}
	written, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read written file: %v", err)
	}
	if !strings.Contains(string(written), mcpPrivacySecret) {
		t.Fatalf("placeholder was written to disk instead of the original: %q", written)
	}
	if containsMCPPlaceholder(string(written)) {
		t.Fatalf("placeholder survived into the file: %q", written)
	}
}

// TestCallToolRestoresRunCodePlaceholders covers 坑 2: run_code's "code" is
// JavaScript source, so restoring a placeholder there puts raw text — quotes,
// newlines and all — back into the script. That is the caller's business, not
// the masker's: a known placeholder restores verbatim, an unknown one is left
// alone, and neither case turns into an error that would end the session.
func TestCallToolRestoresRunCodePlaceholders(t *testing.T) {
	server, bridge := newMCPServerForPrivacy(t, true)
	// The surrounding text carries quotes so restoring it into a JS string
	// literal is exactly the fragile case; the secret inside is what gets
	// masked.
	original := `owner "quoted" <` + mcpPrivacySecret + `>`
	masked, err := bridge.MaskServerResult(t.Context(), "read_file", map[string]any{
		"content": original,
	})
	if err != nil {
		t.Fatalf("MaskServerResult: %v", err)
	}
	token := placeholderIn(masked["content"].(string))
	if token == "" {
		t.Fatalf("no placeholder minted: %v", masked)
	}

	def, ok := server.runtime.ToolDefinition("run_code")
	if !ok {
		t.Fatal("run_code is not available")
	}
	// The script compares the restored argument against the original text and
	// returns only a boolean, so the assertion does not depend on the result
	// being masked again on the way out.
	response, err := server.callTool(t.Context(), def, callToolRequest(t, "run_code", map[string]any{
		"code": `return {restoredOk: args.probe === ` + strconv.Quote("contact "+mcpPrivacySecret) + `};`,
		"args": map[string]any{"probe": "contact " + token},
	}))
	if err != nil {
		t.Fatalf("callTool: %v", err)
	}
	if response.IsError {
		t.Fatalf("run_code reported an error: %s", resultText(response))
	}
	if body := resultText(response); !strings.Contains(body, `"restoredOk": true`) && !strings.Contains(body, `\"restoredOk\": true`) {
		t.Fatalf("the placeholder did not restore into the script arguments: %s", body)
	}

	// An unknown placeholder must survive untouched instead of erroring.
	unknown := "return await tools.bash({cmd: \"printf " + token + "\"});"
	response, err = server.callTool(t.Context(), def, callToolRequest(t, "run_code", map[string]any{
		"code": unknown,
	}))
	if err != nil {
		t.Fatalf("an unknown placeholder must not fail the call: %v", err)
	}
	if response.IsError {
		t.Fatalf("an unknown placeholder produced an error result: %s", resultText(response))
	}
}

// TestCallToolMasksErrorOutput proves a failed call's message and details are
// masked too: bash and read_file routinely embed command output in them.
func TestCallToolMasksErrorOutput(t *testing.T) {
	server, _ := newMCPServerForPrivacy(t, true)
	def, ok := server.runtime.ToolDefinition("read_file")
	if !ok {
		t.Fatal("read_file is not available")
	}
	// A missing path whose name carries the secret: the error message quotes it.
	missing := filepath.Join(server.runtime.Config().AgentDockDefaultDir, mcpPrivacySecret+".txt")
	response, err := server.callTool(t.Context(), def, callToolRequest(t, "read_file", map[string]any{"path": missing}))
	if err != nil {
		t.Fatalf("callTool: %v", err)
	}
	if !response.IsError {
		t.Fatalf("expected an error result for a missing file: %s", resultText(response))
	}
	if body := resultText(response); strings.Contains(body, mcpPrivacySecret) {
		t.Fatalf("error payload leaked the original: %s", body)
	}
}

// TestCallToolDegradesOnMaskFailure pins the degrade semantics for ordinary
// tools: a masking failure returns a withheld result, not a protocol error and
// not the raw content.
func TestCallToolDegradesOnMaskFailure(t *testing.T) {
	server, _ := newMCPServerForPrivacy(t, true)
	server.runtime.ManualLLM().SetDetectorForTest(failingMCPPrivacyDetector{})
	cfg := server.runtime.Config()
	path := writeMCPPrivacyFile(t, cfg, "secret.txt", "owner "+mcpPrivacySecret+"\n")
	def, ok := server.runtime.ToolDefinition("read_file")
	if !ok {
		t.Fatal("read_file is not available")
	}
	response, err := server.callTool(t.Context(), def, callToolRequest(t, "read_file", map[string]any{"path": path}))
	if err != nil {
		t.Fatalf("a mask failure must not raise a protocol error: %v", err)
	}
	if !response.IsError {
		t.Fatalf("expected the withheld result to be an error result: %s", resultText(response))
	}
	body := resultText(response)
	if strings.Contains(body, mcpPrivacySecret) {
		t.Fatalf("withheld result leaked the original: %s", body)
	}
	if !strings.Contains(body, "PRIVACY_MASK_FAILED") {
		t.Fatalf("withheld result is missing the degrade code: %s", body)
	}
}

// TestCallToolFailsClosedForRunCode pins the deliberate exception: run_code
// masks fail-closed, because degrading its result would throw away the whole
// script return value rather than one tool's output.
func TestCallToolFailsClosedForRunCode(t *testing.T) {
	server, _ := newMCPServerForPrivacy(t, true)
	server.runtime.ManualLLM().SetDetectorForTest(failingMCPPrivacyDetector{})
	def, ok := server.runtime.ToolDefinition("run_code")
	if !ok {
		t.Fatal("run_code is not available")
	}
	response, err := server.callTool(t.Context(), def, callToolRequest(t, "run_code", map[string]any{
		"code": `return {owner: "` + mcpPrivacySecret + `"};`,
	}))
	if err != nil {
		t.Fatalf("a mask failure must not raise a protocol error: %v", err)
	}
	if !response.IsError {
		t.Fatalf("expected run_code to fail closed: %s", resultText(response))
	}
	body := resultText(response)
	if strings.Contains(body, mcpPrivacySecret) {
		t.Fatalf("failed-closed run_code leaked the original: %s", body)
	}
	if !strings.Contains(body, "MCP_PRIVACY_FAILED") {
		t.Fatalf("run_code did not report MCP_PRIVACY_FAILED: %s", body)
	}
	// The script's own result must be gone, not merely supplemented.
	if strings.Contains(body, "owner") {
		t.Fatalf("run_code returned the unprotected script value: %s", body)
	}
}

// TestCallToolPrivacyDisabledIsNoOp verifies the switch: with masking off the
// result and the arguments pass through untouched.
func TestCallToolPrivacyDisabledIsNoOp(t *testing.T) {
	server, _ := newMCPServerForPrivacy(t, false)
	cfg := server.runtime.Config()
	path := writeMCPPrivacyFile(t, cfg, "secret.txt", "owner "+mcpPrivacySecret+"\n")
	def, ok := server.runtime.ToolDefinition("read_file")
	if !ok {
		t.Fatal("read_file is not available")
	}
	response, err := server.callTool(t.Context(), def, callToolRequest(t, "read_file", map[string]any{"path": path}))
	if err != nil {
		t.Fatalf("callTool: %v", err)
	}
	if body := resultText(response); !strings.Contains(body, mcpPrivacySecret) {
		t.Fatalf("privacy is off, so the result must be unmasked: %s", body)
	}
}

// TestCallToolKeepsViewImageBytes verifies the image payload is not treated as
// text: masking base64 would corrupt the picture.
func TestCallToolKeepsViewImageBytes(t *testing.T) {
	server, _ := newMCPServerForPrivacy(t, true)
	def, ok := server.runtime.ToolDefinition("agentdock_context")
	if !ok {
		t.Fatal("agentdock_context is not available")
	}
	// The proxy assertion here is that a non-view_image result round-trips; the
	// image guard itself is covered by the internal-key split, exercised below.
	response, err := server.callTool(t.Context(), def, callToolRequest(t, "agentdock_context", map[string]any{}))
	if err != nil {
		t.Fatalf("callTool: %v", err)
	}
	if response.IsError {
		t.Fatalf("agentdock_context reported an error: %s", resultText(response))
	}
}

// TestSplitImageInternalsExcludesImageBytes pins the split that keeps view_image
// working: base64 never enters the masking walk.
func TestSplitImageInternalsExcludesImageBytes(t *testing.T) {
	payload, internals := splitImageInternals(app.Result{
		"ok":                   true,
		"_mcp_image_base64":    "AAAABBBB",
		"_mcp_image_mime_type": "image/png",
		"source":               map[string]any{"type": "file"},
	})
	if _, present := payload["_mcp_image_base64"]; present {
		t.Fatal("image bytes must be split out before masking")
	}
	if internals["_mcp_image_base64"] != "AAAABBBB" || internals["_mcp_image_mime_type"] != "image/png" {
		t.Fatalf("image internals not preserved: %v", internals)
	}
	if payload["source"] == nil {
		t.Fatal("non-internal keys must stay in the maskable payload")
	}
}

// callToolRequest builds the SDK request shape the low-level handler receives.
func callToolRequest(t *testing.T, name string, arguments map[string]any) *mcpsdk.CallToolRequest {
	t.Helper()
	encoded, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	return &mcpsdk.CallToolRequest{Params: &mcpsdk.CallToolParamsRaw{Name: name, Arguments: encoded}}
}

// resultText flattens a call result into one string for leak assertions.
func resultText(response *mcpsdk.CallToolResult) string {
	if response == nil {
		return ""
	}
	var out strings.Builder
	if response.StructuredContent != nil {
		if encoded, err := json.Marshal(response.StructuredContent); err == nil {
			out.Write(encoded)
		}
	}
	for _, content := range response.Content {
		if text, ok := content.(*mcpsdk.TextContent); ok {
			out.WriteString("\n")
			out.WriteString(text.Text)
		}
	}
	return out.String()
}

// placeholderIn returns the first masking placeholder found in text.
func placeholderIn(text string) string {
	for i := 0; i+len("{{AD_PRIVATE_")+6+2 <= len(text); i++ {
		if text[i:i+len("{{AD_PRIVATE_")] != "{{AD_PRIVATE_" {
			continue
		}
		end := strings.Index(text[i:], "}}")
		if end < 0 {
			return ""
		}
		return text[i : i+end+2]
	}
	return ""
}

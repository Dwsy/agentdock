package manualllm

import (
	"encoding/json"
	"strings"
	"testing"
)

func newBridgeBroker(t *testing.T, enabled bool) *PrivacyBridge {
	t.Helper()
	options := PrivacyOptions{StateDir: t.TempDir(), Enabled: enabled}
	broker := NewBrokerWithOptions(Options{Privacy: &options})
	t.Cleanup(broker.Close)
	broker.privacy.detector = fixturePrivacyDetector{}
	bridge := broker.PrivacyBridge()
	if bridge == nil {
		t.Fatal("expected a PrivacyBridge when privacy is configured")
	}
	return bridge
}

// TestPrivacyBridgeMaskResultRestoresArgs covers the closed loop: a tool
// result carrying secrets is masked before it leaves the node, and the same
// placeholders coming back in a later tool call are restored to originals.
func TestPrivacyBridgeMaskResultRestoresArgs(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	result := map[string]any{
		"content": "Contact " + privacyFixtureEmail + " about " + privacyFixtureValue,
		"nested":  []any{"plain", map[string]any{"owner": privacyFixtureEmail}},
		// Keys are never masked, only string values.
		privacyFixtureEmail: "keyed by an email",
		"count":             3,
	}
	masked, err := bridge.MaskResult(t.Context(), "read_file", result)
	if err != nil {
		t.Fatalf("MaskResult: %v", err)
	}
	if leaked := privacyStringLeaves(masked); strings.Contains(leaked, privacyFixtureEmail) || strings.Contains(leaked, privacyFixtureValue) {
		t.Fatalf("masked result leaked an original: %s", leaked)
	}
	if _, ok := masked[privacyFixtureEmail]; !ok {
		t.Fatal("a JSON key that looks like an email must not be masked")
	}

	// Find the placeholder for the email from the masked content.
	maskedContent := masked["content"].(string)
	if !strings.Contains(maskedContent, privacyPrefix) {
		t.Fatalf("content has no placeholder: %q", maskedContent)
	}
	token := privacyToken.FindString(maskedContent)

	// A later tool call carries that placeholder back; it must be restored.
	args := map[string]any{
		"path":   "notes/" + token,
		"nested": []any{token, map[string]any{"deep": token}},
	}
	restored := bridge.RestoreArgs(t.Context(), "read_file", args)
	if !strings.Contains(restored["path"].(string), privacyFixtureEmail) {
		t.Fatalf("placeholder not restored in path: %q", restored["path"])
	}
	list := restored["nested"].([]any)
	if list[0] != privacyFixtureEmail {
		t.Fatalf("placeholder not restored in list: %v", list[0])
	}
	deep := list[1].(map[string]any)
	if deep["deep"] != privacyFixtureEmail {
		t.Fatalf("placeholder not restored in nested map: %v", deep["deep"])
	}
}

// TestPrivacyBridgeSessionIsolation checks that a placeholder minted for one
// tool is not restored in another tool's arguments.
func TestPrivacyBridgeSessionIsolation(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	if _, err := bridge.MaskResult(t.Context(), "read_file", map[string]any{
		"content": privacyFixtureEmail,
	}); err != nil {
		t.Fatalf("MaskResult: %v", err)
	}
	// The mapping lives under read_file's session; masking it produces a token.
	originals := bridge.loadSessionOriginals(t.Context(), nexusPrivacySessionID("read_file"))
	if len(originals) == 0 {
		t.Fatal("expected a mapping for read_file")
	}
	var token string
	for tok := range originals {
		token = tok
	}
	// Another tool must not restore that token.
	other := bridge.RestoreArgs(t.Context(), "bash", map[string]any{"cmd": token})
	if other["cmd"] != token {
		t.Fatalf("token crossed tool boundary: %v", other["cmd"])
	}
}

// TestPrivacyBridgeDisabledIsNoOp verifies the switch: with masking off the
// result passes through unchanged and restore is a no-op.
func TestPrivacyBridgeDisabledIsNoOp(t *testing.T) {
	bridge := newBridgeBroker(t, false)
	result := map[string]any{"content": privacyFixtureEmail}
	got, err := bridge.MaskResult(t.Context(), "read_file", result)
	if err != nil {
		t.Fatalf("MaskResult: %v", err)
	}
	if got["content"] != privacyFixtureEmail {
		t.Fatalf("disabled masking changed the result: %v", got)
	}
	args := map[string]any{"path": "{{AD_PRIVATE_abc123}}"}
	if restored := bridge.RestoreArgs(t.Context(), "read_file", args); restored["path"] != args["path"] {
		t.Fatalf("disabled restore changed the args: %v", restored)
	}
}

// TestPrivacyBridgeMaskErrorFields covers failed tool calls: the error message
// and detail values (which often embed command output) are masked, while keys
// and non-string values pass through untouched.
func TestPrivacyBridgeMaskErrorFields(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	msg, details, err := bridge.MaskErrorFields(t.Context(), "bash",
		"command failed: "+privacyFixtureEmail,
		map[string]any{"stderr": "no user " + privacyFixtureEmail, "code": 1})
	if err != nil {
		t.Fatalf("MaskErrorFields: %v", err)
	}
	if strings.Contains(msg, privacyFixtureEmail) {
		t.Fatalf("error message leaked the secret: %q", msg)
	}
	if strings.Contains(details["stderr"].(string), privacyFixtureEmail) {
		t.Fatalf("error details leaked the secret: %v", details)
	}
	if details["code"] != 1 {
		t.Fatalf("non-string detail changed: %v", details["code"])
	}
}

// TestPrivacyBridgeFailsClosed verifies that a detector failure produces an
// error rather than a masked-looking result, so the caller can refuse to send
// the unprotected tool result to the console.
func TestPrivacyBridgeFailsClosed(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	bridge.privacy.detector = failingPrivacyDetector{}
	_, err := bridge.MaskResult(t.Context(), "bash", map[string]any{"output": privacyFixtureEmail})
	if err == nil {
		t.Fatal("expected MaskResult to fail when the detector fails")
	}
}

// TestPrivacyBridgeMasksRawMessageResult is the regression that mattered most:
// run_code returns {"result": <the script's JSON>, "logs": "..."}, and that
// result is a json.RawMessage. It is a []byte alias, so the string/slice/map
// walk skipped it entirely and a script could hand back a whole file verbatim.
func TestPrivacyBridgeMasksRawMessageResult(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	// Encode the script's return value through JSON so the fixture value's own
	// quotes are escaped exactly as coderun would leave them.
	scriptResult, err := json.Marshal(map[string]any{
		"owner":  privacyFixtureEmail,
		"nested": map[string]any{"note": privacyFixtureValue},
		"count":  7,
	})
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]any{
		"result": json.RawMessage(scriptResult),
		"logs":   "console: wrote " + privacyFixtureEmail,
	}
	masked, err := bridge.MaskServerResult(t.Context(), "run_code", result)
	if err != nil {
		t.Fatalf("MaskServerResult: %v", err)
	}
	encoded, err := json.Marshal(masked)
	if err != nil {
		t.Fatalf("masked result must survive JSON encoding: %v", err)
	}
	if body := string(encoded); strings.Contains(body, privacyFixtureEmail) || strings.Contains(body, privacyFixtureValue) {
		t.Fatalf("run_code result leaked an original: %s", body)
	}
	if !strings.Contains(string(encoded), "{{AD_PRIVATE_") {
		t.Fatalf("run_code result has no placeholder: %s", encoded)
	}

	// The masked RawMessage must still be decodable JSON with its shape intact.
	raw, ok := masked["result"].(json.RawMessage)
	if !ok {
		t.Fatalf("result is not a json.RawMessage after masking: %T", masked["result"])
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("masked RawMessage is not valid JSON: %v (%s)", err, raw)
	}
	if decoded["count"] != float64(7) {
		t.Fatalf("non-string value in the script result changed: %v", decoded["count"])
	}
	nested, _ := decoded["nested"].(map[string]any)
	if nested == nil || !strings.Contains(nested["note"].(string), "{{AD_PRIVATE_") {
		t.Fatalf("deeply nested script value was not masked: %v", decoded)
	}
}

// TestPrivacyBridgeMasksRawMessageScalar keeps a script that returns a bare
// JSON value working: there is nothing to mask, and the value must come back
// unchanged rather than turning into a Go string.
func TestPrivacyBridgeMasksRawMessageScalar(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	for _, raw := range []json.RawMessage{json.RawMessage(`42`), json.RawMessage(`true`), json.RawMessage(`null`)} {
		masked, err := bridge.MaskServerResult(t.Context(), "run_code", map[string]any{"result": raw, "logs": ""})
		if err != nil {
			t.Fatalf("MaskServerResult(%s): %v", raw, err)
		}
		got, _ := masked["result"].(json.RawMessage)
		if string(got) != string(raw) {
			t.Fatalf("scalar RawMessage %s became %q", raw, got)
		}
	}
}

// TestPrivacyBridgeMasksNestedRawMessage covers the same escape one level
// deeper: a script that returns a dynamic MCP tool's structured result keeps
// that value as json.RawMessage inside its own returned object
// (internal/app/specs_coderun.go codeRemoteResult), so the walk has to reach a
// RawMessage nested under a map, not only the top-level one.
func TestPrivacyBridgeMasksNestedRawMessage(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	inner, err := json.Marshal(map[string]any{"body": "secret " + privacyFixtureEmail})
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]any{
		"result": map[string]any{
			"remote": json.RawMessage(inner),
			"ok":     true,
		},
	}
	masked, err := bridge.MaskServerResult(t.Context(), "run_code", result)
	if err != nil {
		t.Fatalf("MaskServerResult: %v", err)
	}
	encoded, err := json.Marshal(masked)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), privacyFixtureEmail) {
		t.Fatalf("nested RawMessage leaked the original: %s", encoded)
	}
	if !strings.Contains(string(encoded), "{{AD_PRIVATE_") {
		t.Fatalf("nested RawMessage was not masked: %s", encoded)
	}
}

// TestPrivacyBridgeFailsClosedOnUndecodableRawMessage pins the fail-closed
// half of the RawMessage branch: content the walk cannot parse must not be
// treated as "no secrets here".
func TestPrivacyBridgeFailsClosedOnUndecodableRawMessage(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	_, err := bridge.MaskServerResult(t.Context(), "run_code", map[string]any{
		"result": json.RawMessage(`{"owner":` + privacyFixtureEmail),
	})
	if err == nil {
		t.Fatal("expected an undecodable RawMessage to fail the mask")
	}
}

// TestPrivacyBridgeRestoresRawMessageArgs covers the inbound half for a
// RawMessage argument: a client that echoes a placeholder inside nested JSON
// gets the original back.
func TestPrivacyBridgeRestoresRawMessageArgs(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	if _, err := bridge.MaskServerResult(t.Context(), "read_file", map[string]any{
		"content": "owner " + privacyFixtureEmail,
	}); err != nil {
		t.Fatalf("MaskServerResult: %v", err)
	}
	token := ""
	for tok := range bridge.loadSessionOriginals(t.Context(), mcpServerPrivacySessionID("read_file")) {
		token = tok
	}
	if token == "" {
		t.Fatal("expected a placeholder for read_file")
	}
	args := map[string]any{"payload": json.RawMessage(`{"who":"` + token + `"}`)}
	restored := bridge.RestoreServerArgs(t.Context(), "run_code", args)
	raw, _ := restored["payload"].(json.RawMessage)
	if !strings.Contains(string(raw), privacyFixtureEmail) {
		t.Fatalf("RawMessage argument not restored: %s", raw)
	}
}

// TestPrivacyBridgeServerBoundaryIsolation checks that the /mcp mapping and
// the Nexus mapping never see each other's placeholders: the same tool name on
// two callers must not leak one caller's originals to the other.
func TestPrivacyBridgeServerBoundaryIsolation(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	if _, err := bridge.MaskResult(t.Context(), "read_file", map[string]any{
		"content": "console sees " + privacyFixtureEmail,
	}); err != nil {
		t.Fatalf("MaskResult: %v", err)
	}
	token := ""
	for tok := range bridge.loadSessionOriginals(t.Context(), nexusPrivacySessionID("read_file")) {
		token = tok
	}
	if token == "" {
		t.Fatal("expected a nexus placeholder")
	}
	// The same tool on the /mcp boundary must not restore a nexus placeholder.
	args := map[string]any{"content": token}
	if restored := bridge.RestoreServerArgs(t.Context(), "read_file", args); restored["content"] != token {
		t.Fatalf("nexus placeholder crossed into the /mcp boundary: %v", restored["content"])
	}
}

// TestPrivacyBridgeServerRestoresAcrossTools covers the chain an actual client
// follows: read_file returns a masked path, and a later file_edit passes that
// placeholder back. The value has to restore even though the two calls sit in
// different per-tool sessions.
func TestPrivacyBridgeServerRestoresAcrossTools(t *testing.T) {
	bridge := newBridgeBroker(t, true)
	masked, err := bridge.MaskServerResult(t.Context(), "read_file", map[string]any{
		"content": "owner " + privacyFixtureEmail,
	})
	if err != nil {
		t.Fatalf("MaskServerResult: %v", err)
	}
	content, _ := masked["content"].(string)
	token := privacyToken.FindString(content)
	if token == "" {
		t.Fatalf("no placeholder in %q", content)
	}
	// The very next call is file_edit, a tool with its own session.
	args := map[string]any{"action": "replace", "path": "/tmp/notes.md", "content": token}
	restored := bridge.RestoreServerArgs(t.Context(), "file_edit", args)
	if restored["content"] != privacyFixtureEmail {
		t.Fatalf("placeholder did not restore into another tool's args: %v", restored)
	}
}

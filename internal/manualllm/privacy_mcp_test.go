package manualllm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// failingPrivacyDetector 模拟本地模型不可用：任何一次识别都失败。
type failingPrivacyDetector struct{}

func (failingPrivacyDetector) find(context.Context, []string) ([][]privacySpan, error) {
	return nil, errors.New("model unavailable")
}

// newProtectorBroker 构造一个开着隐私、用夹具检测器的 broker，并把它自己的
// 保护器返回给测试。
func newProtectorBroker(t *testing.T, enabled bool) *PrivacyProtector {
	t.Helper()
	options := PrivacyOptions{StateDir: t.TempDir(), Enabled: enabled}
	broker := NewBrokerWithOptions(Options{Privacy: &options})
	t.Cleanup(broker.Close)
	broker.privacy.detector = fixturePrivacyDetector{}
	protector := broker.PrivacyProtector()
	if protector == nil {
		t.Fatal("expected a protector when privacy is configured")
	}
	return protector
}

// TestPrivacyProtectorMaskRestoreNestedArgs 覆盖嵌套参数与结构化返回：遮罩后
// 参数里不能有原文，占位符要能经 JSON 往返存活，返回里包括 structuredContent
// 的字符串叶子全部还原，键永远不变。
func TestPrivacyProtectorMaskRestoreNestedArgs(t *testing.T) {
	protector := newProtectorBroker(t, true)
	args := map[string]any{
		"email": privacyFixtureEmail,
		// 带引号与反斜杠的值必须能经 JSON 重新编码存活。
		"note":    privacyFixtureValue,
		"nested":  map[string]any{"list": []any{privacyFixtureEmail, map[string]any{"deep": privacyFixtureValue}}},
		"count":   3,
		"flag":    true,
		"nothing": nil,
		// 键本身是邮箱：键不参与脱敏。
		privacyFixtureEmail: "value keyed by an email",
	}
	masked, restore, err := protector.MaskArgs(t.Context(), "github", "create_issue", args)
	if err != nil {
		t.Fatalf("MaskArgs: %v", err)
	}
	encoded, err := json.Marshal(masked)
	if err != nil {
		t.Fatalf("masked args must survive JSON encoding: %v", err)
	}
	// 只看值：键原本就是邮箱，且按契约永不被脱敏。
	if leaked := privacyStringLeaves(masked); strings.Contains(leaked, privacyFixtureEmail) || strings.Contains(leaked, "private") {
		t.Fatalf("masked args leaked an original value: %s", leaked)
	}
	if strings.Count(string(encoded), "{{AD_PRIVATE_") < 4 {
		t.Fatalf("expected several placeholders: %s", encoded)
	}
	// 键必须原样保留。
	if _, ok := masked[privacyFixtureEmail]; !ok {
		t.Fatalf("keys must never be masked: %s", encoded)
	}

	// 远端回显遮罩后的参数，还原后应与原始叶子一致。
	var echoed map[string]any
	if err := json.Unmarshal(encoded, &echoed); err != nil {
		t.Fatal(err)
	}
	restored := restore(echoed)
	if restored["email"] != privacyFixtureEmail || restored["note"] != privacyFixtureValue {
		t.Fatalf("flat values not restored: %+v", restored)
	}
	nested, _ := restored["nested"].(map[string]any)
	list, _ := nested["list"].([]any)
	if len(list) != 2 || list[0] != privacyFixtureEmail {
		t.Fatalf("nested slice not restored: %+v", nested)
	}
	deep, _ := list[1].(map[string]any)
	if deep["deep"] != privacyFixtureValue {
		t.Fatalf("deeply nested value not restored: %+v", deep)
	}
	if restored["count"] != float64(3) || restored["flag"] != true || restored["nothing"] != nil {
		t.Fatalf("non-string values must pass through untouched: %+v", restored)
	}
}

// TestPrivacyProtectorRestoresStructuredContent 覆盖 MCP 结果里的
// structuredContent：还原必须走进嵌套对象，而不是只看顶层 content。
func TestPrivacyProtectorRestoresStructuredContent(t *testing.T) {
	protector := newProtectorBroker(t, true)
	_, restore, err := protector.MaskArgs(t.Context(), "github", "get_issue", map[string]any{"id": privacyFixtureEmail})
	if err != nil {
		t.Fatalf("MaskArgs: %v", err)
	}
	// 远端把占位符原样回显到 content 与 structuredContent 两处。
	placeholder := privacyTokenByOriginal(t, protector, privacyFixtureEmail)
	result := map[string]any{
		"content": []any{
			map[string]any{"type": "text", "text": "owner is " + placeholder},
		},
		"structuredContent": map[string]any{
			"owner": placeholder,
			"tags":  []any{placeholder, "plain"},
		},
	}
	restored := restore(result)
	encoded, err := json.Marshal(restored)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "{{AD_PRIVATE_") {
		t.Fatalf("structuredContent placeholder left unrestored: %s", encoded)
	}
	if !strings.Contains(string(encoded), privacyFixtureEmail) {
		t.Fatalf("structuredContent original missing: %s", encoded)
	}
	structured, _ := restored["structuredContent"].(map[string]any)
	if structured["owner"] != privacyFixtureEmail {
		t.Fatalf("structuredContent owner not restored: %+v", structured)
	}
}

// privacyStringLeaves 把一处参数树里的字符串值拼起来，供断言「值里没有原文」
// 使用；键不参与，因为键按契约永不脱敏。
func privacyStringLeaves(value any) string {
	var out strings.Builder
	var walk func(any)
	walk = func(value any) {
		switch v := value.(type) {
		case string:
			out.WriteString(v)
			out.WriteByte('\n')
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			for _, item := range v {
				walk(item)
			}
		}
	}
	walk(value)
	return out.String()
}

// privacyTokenByOriginal 反查某个原文在这次会话里用的占位符。
func privacyTokenByOriginal(t *testing.T, protector *PrivacyProtector, original string) string {
	t.Helper()
	originals := protector.privacy.lookupOriginals(t.Context())
	for token, value := range originals {
		if value == original {
			return token
		}
	}
	t.Fatalf("no placeholder recorded for %q", original)
	return ""
}

// TestPrivacyProtectorDisabledIsNoOp 覆盖总开关关闭：参数原样返回，还原是空操作，
// 也不该产生记录。
func TestPrivacyProtectorDisabledIsNoOp(t *testing.T) {
	protector := newProtectorBroker(t, false)
	args := map[string]any{"email": privacyFixtureEmail}
	masked, restore, err := protector.MaskArgs(t.Context(), "github", "create_issue", args)
	if err != nil {
		t.Fatalf("disabled masking must not fail: %v", err)
	}
	if masked["email"] != privacyFixtureEmail {
		t.Fatalf("disabled masking must not touch args: %+v", masked)
	}
	result := map[string]any{"text": "{{AD_PRIVATE_00000000_0123456789abcdef0123456789abcdef}}"}
	restored := restore(result)
	if restored["text"] != result["text"] {
		t.Fatalf("disabled restore must be a no-op: %+v", restored)
	}
	if records, err := protector.privacy.records(0); err != nil || len(records) != 0 {
		t.Fatalf("disabled masking must not write records: %v %+v", err, records)
	}
}

// TestPrivacyProtectorServerOptOut 覆盖按服务器「从不脱敏」：该服务器的参数原样
// 发出，其他服务器仍照常遮罩。
func TestPrivacyProtectorServerOptOut(t *testing.T) {
	protector := newProtectorBroker(t, true)
	if _, err := protector.privacy.updateSettings(func(settings *PrivacySettings) error {
		settings.ServerOptOut["trusted-local"] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	masked, restore, err := protector.MaskArgs(t.Context(), "trusted-local", "chat", map[string]any{"email": privacyFixtureEmail})
	if err != nil {
		t.Fatalf("opt-out server must not fail: %v", err)
	}
	if masked["email"] != privacyFixtureEmail {
		t.Fatalf("opt-out server args must pass through: %+v", masked)
	}
	if restore(map[string]any{"x": "y"})["x"] != "y" {
		t.Fatal("opt-out restore must be a no-op")
	}

	// 另一台服务器没有被豁免。
	other, _, err := protector.MaskArgs(t.Context(), "remote-cloud", "chat", map[string]any{"email": privacyFixtureEmail})
	if err != nil {
		t.Fatalf("non-opted-out server failed: %v", err)
	}
	if other["email"] == privacyFixtureEmail || !privacyToken.MatchString(other["email"].(string)) {
		t.Fatalf("expected masking for a non-opted-out server: %+v", other)
	}
}

// TestPrivacyProtectorFailsClosed 覆盖检测器不可用：MaskArgs 必须返回错误，让
// Manager.Call 在触达远端之前中止。
func TestPrivacyProtectorFailsClosed(t *testing.T) {
	options := PrivacyOptions{StateDir: t.TempDir(), Enabled: true}
	broker := NewBrokerWithOptions(Options{Privacy: &options})
	t.Cleanup(broker.Close)
	broker.privacy.detector = failingPrivacyDetector{}
	protector := broker.PrivacyProtector()
	if protector == nil {
		t.Fatal("expected a protector")
	}
	masked, restore, err := protector.MaskArgs(t.Context(), "github", "create_issue", map[string]any{"email": privacyFixtureEmail})
	if err == nil {
		t.Fatalf("expected a fail-closed error, got masked=%+v restore=%v", masked, restore != nil)
	}
	if masked != nil || restore != nil {
		t.Fatal("a failed mask must not return sendable args or a restore function")
	}
}

// TestPrivacyProtectorStableSessionID 覆盖合成会话 ID：同 server+tool 稳定（重启
// 后仍指向同一份映射），不同 server/tool 之间隔离。
func TestPrivacyProtectorStableSessionID(t *testing.T) {
	if mcpPrivacySessionID("a", "b") != mcpPrivacySessionID("a", "b") {
		t.Fatal("session id must be stable for one server+tool")
	}
	if mcpPrivacySessionID("a", "b") == mcpPrivacySessionID("a", "c") || mcpPrivacySessionID("a", "b") == mcpPrivacySessionID("b", "b") {
		t.Fatal("session ids must be isolated per server+tool")
	}
	id := mcpPrivacySessionID("github", "create_issue")
	if !strings.HasPrefix(id, "mcp-") || len(id) != len("mcp-")+16 {
		t.Fatalf("unexpected session id shape: %q", id)
	}

	// 同一个工具在两次调用里用同一个占位符，换一个工具则换一个。
	protector := newProtectorBroker(t, true)
	first, _, err := protector.MaskArgs(t.Context(), "github", "create_issue", map[string]any{"email": privacyFixtureEmail})
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := protector.MaskArgs(t.Context(), "github", "create_issue", map[string]any{"email": privacyFixtureEmail})
	if err != nil {
		t.Fatal(err)
	}
	if first["email"] != second["email"] {
		t.Fatalf("placeholder must be stable across calls: %v vs %v", first["email"], second["email"])
	}
}

// TestPrivacyProtectorKeepsArgsImmutable 断言遮罩不会就地改写调用方持有的参数。
func TestPrivacyProtectorKeepsArgsImmutable(t *testing.T) {
	protector := newProtectorBroker(t, true)
	args := map[string]any{"nested": map[string]any{"email": privacyFixtureEmail}}
	if _, _, err := protector.MaskArgs(t.Context(), "github", "create_issue", args); err != nil {
		t.Fatal(err)
	}
	if nested, _ := args["nested"].(map[string]any); nested["email"] != privacyFixtureEmail {
		t.Fatalf("MaskArgs mutated the caller's arguments: %+v", args)
	}
}

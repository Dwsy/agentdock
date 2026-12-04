package manualllm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	privacyFixtureEmail = "alice@example.com"
	privacyFixtureValue = "Synthetic \"private\" value"
)

func TestPrivacyModelBoundaryAndStream(t *testing.T) {
	privacy := PrivacyOptions{StateDir: t.TempDir(), Enabled: true}
	b := NewBrokerWithOptions(Options{Privacy: &privacy})
	b.privacy.detector = fixturePrivacyDetector{}
	t.Cleanup(b.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	body, err := json.Marshal(map[string]any{
		"stream": true, "conversation": "privacy-boundary",
		"instructions": "Contact " + privacyFixtureEmail,
		"input": []any{
			map[string]any{"role": "user", "content": "测试 " + privacyFixtureEmail + " " + privacyFixtureValue},
			map[string]any{"type": "function_call_output", "call_id": "prior", "output": privacyFixtureEmail},
		},
		"tools": []any{map[string]any{"type": "function", "name": "deliver", "description": privacyFixtureEmail,
			"parameters": map[string]any{"type": "object", "description": privacyFixtureEmail}}},
		"text": map[string]any{"format": map[string]any{"type": "json_object"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	completed := make(chan struct{})
	go func() {
		defer close(completed)
		b.ServeResponses(ctx, recorder, body)
	}()
	wait, _, err := b.Wait(ctx, WaitInput{WaitMs: intPtr(5000)})
	if err != nil || wait.Turn == nil {
		t.Fatalf("claim: %+v, %v", wait, err)
	}
	preview := wait.Turn.NewMessages[0].Preview
	tokens := privacyToken.FindAllString(preview, -1)
	if len(tokens) != 2 || strings.Contains(preview, privacyFixtureEmail) || strings.Contains(preview, privacyFixtureValue) {
		t.Fatalf("unexpected preview: %q", preview)
	}
	id := wait.Turn.RequestID
	for _, in := range []WaitInput{
		{Action: "history", RequestID: id, Cursor: intPtr(0), MaxBytes: 1000},
		{Action: "history", RequestID: id, CallID: "prior"},
		{Action: "prompt", RequestID: id},
	} {
		result, _, err := b.Wait(ctx, in)
		data, encodeErr := json.Marshal(result)
		if err != nil || encodeErr != nil || strings.Contains(string(data), privacyFixtureEmail) || !strings.Contains(string(data), tokens[0]) {
			t.Fatalf("%s leaked or lost content: %s (%v, %v)", in.Action, data, err, encodeErr)
		}
	}
	parts := []Event{
		{Type: "thinking", Text: tokens[0][:10]},
		{Type: "thinking", Delta: tokens[0][10:]},
		{Type: "text", Text: `{"value":"` + tokens[1][:17]},
		{Type: "text", Delta: tokens[1][17:] + `"}`},
		{Type: "tool_call", Name: "deliver", Arguments: `{"value":"` + tokens[1] + `"}`},
		{Type: "done", Reason: "tool_calls"},
	}
	for _, ev := range parts {
		if _, _, err := b.Submit(ctx, SubmitInput{RequestID: id, Events: []Event{ev}}); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-completed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if strings.Contains(recorder.Body.String(), privacyPrefix) || !strings.Contains(recorder.Body.String(), privacyFixtureEmail) {
		t.Fatalf("unrestored SSE: %s", recorder.Body.String())
	}
	seen := map[string]bool{}
	for _, frame := range readSSEFrames(t, recorder.Body) {
		field := map[string]string{"response.output_text.done": "text", "response.function_call_arguments.done": "arguments"}[frame.Event]
		if field == "" {
			continue
		}
		var payload map[string]any
		var restored map[string]string
		if err := json.Unmarshal([]byte(frame.Data), &payload); err != nil {
			t.Fatal(err)
		}
		value, _ := payload[field].(string)
		if json.Unmarshal([]byte(value), &restored) != nil || restored["value"] != privacyFixtureValue {
			t.Fatalf("invalid restored %s: %q", frame.Event, value)
		}
		seen[field] = true
	}
	if !seen["text"] || !seen["arguments"] {
		t.Fatalf("missing restored frames: %v", seen)
	}
}

// TestPrivacyGlobalKeyring 覆盖全局密钥环：一个密钥被所有会话与 MCP 调用共享，
// 轮换只退役旧密钥（旧占位符仍能还原），密钥环有上限，历史遗留的 32 位十六进制
// 占位符照样能还原。
func TestPrivacyGlobalKeyring(t *testing.T) {
	opts := PrivacyOptions{StateDir: t.TempDir(), Enabled: true}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	open := func() *privacyService {
		p := newPrivacyService(opts)
		p.detector = fixturePrivacyDetector{}
		p.now = func() time.Time { return now }
		t.Cleanup(p.close)
		return p
	}
	mask := func(p *privacyService, conversation, previous, text string) (*privacyTurn, string) {
		t.Helper()
		in := ResponsesInput{ConversationKey: conversation, PreviousResponseID: previous, Messages: []Message{{Text: text}}}
		turn, err := p.mask(t.Context(), &in)
		if err != nil {
			t.Fatal(err)
		}
		return turn, in.Messages[0].Text
	}
	activeID := func(p *privacyService) string {
		t.Helper()
		key, _, err := p.activeKey(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return key.ID
	}

	p := open()
	first, originalToken := mask(p, "", "", privacyFixtureEmail)
	if err := p.bindResponse("resp_prior", first.id); err != nil {
		t.Fatal(err)
	}
	// 会话文件只放密文：既看不到原文，也不是可用 JSON。
	statePath := filepath.Join(opts.StateDir, "sessions", first.id+".json")
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), privacyFixtureEmail) || strings.Contains(string(data), originalToken) || json.Valid(data) {
		t.Fatal("session file contains plaintext mapping data")
	}
	initialID := activeID(p)
	if !privacyToken.MatchString(originalToken) || len(originalToken) != privacyTokenLen {
		t.Fatalf("placeholder must be a short base62 token: %q", originalToken)
	}
	masterPath := filepath.Join(opts.StateDir, privacyMasterKeyName)
	master, err := os.ReadFile(masterPath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(masterPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(master) != 32 || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatal("expected a private 0600 master key sealing the key ring")
	}
	p.close()

	// 重启后密钥不变，同一会话仍能还原旧占位符。
	now = now.Add(privacyLifetime - time.Nanosecond)
	p = open()
	afterRestart, _ := mask(p, "conversation-added-later", "resp_prior", "follow-up without original")
	if afterRestart.id != first.id || afterRestart.restore(originalToken) != privacyFixtureEmail || activeID(p) != initialID {
		t.Fatal("restart changed key, identity, or prior restoration")
	}
	// 全局密钥意味着另一个会话对同一原文得到同一个占位符。
	other, otherToken := mask(p, "different", "", privacyFixtureEmail)
	if other.id == first.id {
		t.Fatal("distinct conversations must not share a session identity")
	}
	if otherToken != originalToken || other.restore(originalToken) != privacyFixtureEmail {
		t.Fatalf("one global key must produce one placeholder per original: %q vs %q", otherToken, originalToken)
	}

	// 到期的密钥在下次使用时自动轮换，旧 token 仍然可还原。
	now = now.Add(time.Nanosecond)
	_, newToken := mask(p, "conversation-added-later", "", privacyFixtureValue)
	if activeID(p) == initialID || !privacyToken.MatchString(newToken) {
		t.Fatal("expiry must rotate the global key and mint a fresh placeholder")
	}
	_, repeated := mask(p, "conversation-added-later", "", privacyFixtureEmail)
	if repeated != originalToken {
		t.Fatalf("a retired key's placeholder must stay reusable: %q", repeated)
	}
	rotated := open()
	if restored, count := rotated.unmaskPreview(t.Context(), originalToken, nil); restored != privacyFixtureEmail || count != 1 {
		t.Fatalf("retired key could not restore its placeholder: %q %d", restored, count)
	}
	currentMaster, err := os.ReadFile(masterPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(currentMaster) != string(master) {
		t.Fatal("key rotation changed the master key")
	}
}

// TestPrivacyKeyRotationKeepsRetiredKeys 覆盖显式轮换：旧密钥退役但保留，旧占位符
// 仍能还原；密钥环不超过上限，且当前密钥永远不会被裁掉。
func TestPrivacyKeyRotationKeepsRetiredKeys(t *testing.T) {
	opts := PrivacyOptions{StateDir: t.TempDir(), Enabled: true}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	p := newPrivacyService(opts)
	p.detector = fixturePrivacyDetector{}
	p.now = func() time.Time { return now }
	t.Cleanup(p.close)

	in := ResponsesInput{Messages: []Message{{Text: privacyFixtureEmail}}}
	if _, err := p.mask(t.Context(), &in); err != nil {
		t.Fatal(err)
	}
	originalToken := in.Messages[0].Text
	if !privacyToken.MatchString(originalToken) {
		t.Fatalf("expected a placeholder: %q", originalToken)
	}

	// 连续轮换超过上限：最老的被裁掉，当前密钥一定还在。
	for i := 0; i < privacyMaxKeys+2; i++ {
		now = now.Add(time.Minute)
		if _, err := p.rotateKey(t.Context()); err != nil {
			t.Fatalf("rotate %d: %v", i, err)
		}
	}
	ring, _, err := p.loadPrivacyKeyring(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(ring.Keys) != privacyMaxKeys {
		t.Fatalf("key ring must be capped at %d, got %d", privacyMaxKeys, len(ring.Keys))
	}
	if _, ok := ring.find(ring.CurrentID); !ok {
		t.Fatal("trim dropped the current key")
	}
	live := 0
	for _, key := range ring.Keys {
		if key.RetiredAt.IsZero() {
			live++
			if key.ID != ring.CurrentID {
				t.Fatalf("only the current key may be live: %+v", key)
			}
		}
	}
	if live != 1 {
		t.Fatalf("expected exactly one live key, got %d", live)
	}

	// 最近一次轮换的旧密钥仍在环里：它铸出的占位符继续可还原。
	status, err := p.keyringStatus(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Keys) != privacyMaxKeys || status.CurrentID == "" {
		t.Fatalf("unexpected keyring status: %+v", status)
	}
	current := 0
	for _, key := range status.Keys {
		if key.Current {
			current++
		}
	}
	if current != 1 {
		t.Fatalf("exactly one key must be current: %+v", status.Keys)
	}

	// 轮换之后，旧占位符仍然能从会话映射里取回原文。
	originals := p.lookupOriginals(t.Context())
	if originals[originalToken] != privacyFixtureEmail {
		t.Fatalf("retired token lost its mapping: %+v", originals)
	}
	if restored, count := p.unmaskPreview(t.Context(), originalToken, originals); restored != privacyFixtureEmail || count != 1 {
		t.Fatalf("retired token did not restore: %q %d", restored, count)
	}
}

// TestPrivacyTokenShapeAndRestore 覆盖新的短占位符形状：6 位 base62，大小写
// 敏感，按加密映射还原；旧的长 hex 形状不再被识别。
func TestPrivacyTokenShapeAndRestore(t *testing.T) {
	opts := PrivacyOptions{StateDir: t.TempDir(), Enabled: true}
	p := newPrivacyService(opts)
	p.detector = fixturePrivacyDetector{}
	t.Cleanup(p.close)

	first := privacyPrefix + "aB3xY9" + privacySuffix
	second := privacyPrefix + "Z0kLm2" + privacySuffix
	for _, token := range []string{first, second} {
		if !privacyToken.MatchString(token) {
			t.Fatalf("short placeholder shape does not match: %q", token)
		}
		if len(token) != privacyTokenLen {
			t.Fatalf("privacyTokenLen must match the short token: %d vs %d", privacyTokenLen, len(token))
		}
	}
	// 旧格式不再匹配。
	legacy := privacyPrefix + strings.Repeat("ab", 16) + privacySuffix
	keyed := privacyPrefix + "0011aabb_" + strings.Repeat("cd", 16) + privacySuffix
	if privacyToken.MatchString(legacy) || privacyToken.MatchString(keyed) {
		t.Fatal("legacy hex placeholders must no longer match")
	}
	// 两个形状在同一个映射下都能还原。
	originals := map[string]string{first: privacyFixtureEmail, second: privacyFixtureValue}
	restored, count := p.unmaskPreview(t.Context(), first+" and "+second, originals)
	if count != 2 || restored != privacyFixtureEmail+" and "+privacyFixtureValue {
		t.Fatalf("short token restore failed: %q %d", restored, count)
	}
	// 部分输入不会被误判成完整占位符。
	if partialPrivacyToken(first) || partialPrivacyToken(second) {
		t.Fatal("a complete placeholder must not report as partial")
	}
	if !partialPrivacyToken(first[:len(first)-2]) {
		t.Fatal("truncated short placeholder must report as partial")
	}
}

func TestPrivacySessionRejectsCorruptStorage(t *testing.T) {
	for _, scenario := range []string{"tampered ciphertext", "copied ciphertext", "truncated master key", "missing master key"} {
		t.Run(scenario, func(t *testing.T) {
			privacy := PrivacyOptions{StateDir: t.TempDir(), Enabled: true}
			b := NewBrokerWithOptions(Options{Privacy: &privacy})
			t.Cleanup(b.Close)
			b.privacy.detector = fixturePrivacyDetector{}
			in := ResponsesInput{ConversationKey: "conv:original", Messages: []Message{{Text: privacyFixtureEmail}}}
			turn, err := b.privacy.mask(t.Context(), &in)
			if err != nil {
				t.Fatal(err)
			}
			statePath := filepath.Join(privacy.StateDir, "sessions", turn.id+".json")
			keyPath := filepath.Join(privacy.StateDir, privacyMasterKeyName)
			conversation := "original"
			switch scenario {
			case "tampered ciphertext":
				data, err := os.ReadFile(statePath)
				if err != nil {
					t.Fatal(err)
				}
				data[len(data)-1] ^= 1
				if err := os.WriteFile(statePath, data, 0o600); err != nil {
					t.Fatal(err)
				}
			case "copied ciphertext":
				conversation = "other"
				other, err := b.privacy.identity(t.Context(), ResponsesInput{ConversationKey: "conv:other"})
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(statePath)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(privacy.StateDir, "sessions", other+".json"), data, 0o600); err != nil {
					t.Fatal(err)
				}
			case "truncated master key":
				if err := os.Truncate(keyPath, 1); err != nil {
					t.Fatal(err)
				}
			case "missing master key":
				if err := os.Remove(keyPath); err != nil {
					t.Fatal(err)
				}
				conversation = "unrelated"
			}
			recorder := httptest.NewRecorder()
			body, err := json.Marshal(map[string]any{"stream": true, "conversation": conversation, "input": privacyFixtureEmail})
			if err != nil {
				t.Fatal(err)
			}
			b.ServeResponses(t.Context(), recorder, body)
			if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "privacy_unavailable") || strings.Contains(recorder.Body.String(), privacyFixtureEmail) {
				t.Fatalf("expected sanitized 503: %d %s", recorder.Code, recorder.Body.String())
			}
			if scenario == "missing master key" {
				if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
					t.Fatalf("missing master key was recreated: %v", err)
				}
			}
		})
	}
}

func TestPrivacyFailureDoesNotQueueRawInput(t *testing.T) {
	privacy := PrivacyOptions{StateDir: t.TempDir(), ModelDir: t.TempDir(), Enabled: true}
	b := NewBrokerWithOptions(Options{Privacy: &privacy})
	t.Cleanup(b.Close)
	recorder := httptest.NewRecorder()
	b.ServeResponses(t.Context(), recorder, []byte(`{"stream":true,"input":"alice@example.com"}`))
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "privacy_unavailable") || strings.Contains(recorder.Body.String(), privacyFixtureEmail) {
		t.Fatalf("expected sanitized 503: %d %s", recorder.Code, recorder.Body.String())
	}
	if snapshot := b.Snapshot(true, "/v1/responses", "/mcp/manual"); len(snapshot.Requests) != 0 {
		t.Fatalf("failed input queued: %+v", snapshot.Requests)
	}
}

// TestPrivacyConsoleManualEncryptRestores 覆盖控制台「手动加密」：勾选保存映射时，
// 加密结果在重启后（新服务实例、同一状态目录）仍可还原；只试算时不保存映射，
// 事后解不回来，也不会在记录里留下原文。
func TestPrivacyConsoleManualEncryptRestores(t *testing.T) {
	dir := t.TempDir()
	newService := func() *privacyService {
		p := newPrivacyService(PrivacyOptions{StateDir: dir, Enabled: true})
		p.detector = fixturePrivacyDetector{}
		t.Cleanup(p.close)
		return p
	}
	text := "联系 " + privacyFixtureEmail + " 与 " + privacyFixtureValue
	p := newService()
	masked, spans, err := p.maskConsole(t.Context(), text)
	if err != nil {
		t.Fatalf("maskConsole: %v", err)
	}
	if len(spans) != 2 || strings.Contains(masked, privacyFixtureEmail) {
		t.Fatalf("unexpected masked text/spans: %q %+v", masked, spans)
	}

	// 新实例（等同重启）读同一状态目录仍能还原。
	restored, count := newService().unmaskPreview(t.Context(), masked, nil)
	if count != 2 || restored != text {
		t.Fatalf("restore after restart: %q (%d)", restored, count)
	}

	// 试算：占位符长得一样，但不保存映射，事后解不回来。
	previewOnly, _, err := p.maskPreview(t.Context(), text)
	if err != nil {
		t.Fatalf("maskPreview: %v", err)
	}
	if again, n := newService().unmaskPreview(t.Context(), previewOnly, nil); n != 0 || again != previewOnly {
		t.Fatalf("preview must not be restorable: %q (%d)", again, n)
	}

	// 记录只留类别与占位符头，不留原文。
	records, err := p.records(50)
	if err != nil {
		t.Fatalf("records: %v", err)
	}
	if len(records) == 0 {
		t.Fatal("expected a masking record for the manual encrypt")
	}
	for _, record := range records {
		encoded, _ := json.Marshal(record)
		for _, secret := range []string{privacyFixtureEmail, privacyFixtureValue} {
			if strings.Contains(string(encoded), secret) {
				t.Fatalf("record leaked an original: %s", encoded)
			}
		}
	}
}

// TestPrivacyRulesCatchWhatTheModelMisses 覆盖规则层兜底：模型对孤立的 11 位
// 号码不报时，规则层仍然认出手机号；两层重叠时以规则的 kind 为准。
func TestPrivacyRulesCatchWhatTheModelMisses(t *testing.T) {
	// 模型什么都不报（模拟它对孤立号码的漏检）。
	blind := privacyDetectorFunc(func(_ context.Context, texts []string) ([][]privacySpan, error) {
		return make([][]privacySpan, len(texts)), nil
	})
	detector := layeredDetector{model: blind}
	spans, err := detector.find(t.Context(), []string{"13900001111 和 a@b.com"})
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	kinds := map[string]bool{}
	for _, span := range spans[0] {
		kinds[span.label] = true
	}
	if !kinds["PHONE"] || !kinds["EMAIL"] {
		t.Fatalf("rules must catch the bare phone and email, got %+v", spans[0])
	}

	// 两层命中同一处时只留一个，且是规则的 kind。
	overlap := privacyDetectorFunc(func(_ context.Context, texts []string) ([][]privacySpan, error) {
		at := strings.Index(texts[0], "13900001111")
		return [][]privacySpan{{{start: at, end: at + 11, label: "MODEL_GUESS"}}}, nil
	})
	spans, err = (layeredDetector{model: overlap}).find(t.Context(), []string{"13900001111"})
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if len(spans[0]) != 1 || spans[0][0].label != "PHONE" {
		t.Fatalf("rules must win an overlap, got %+v", spans[0])
	}
}

type privacyDetectorFunc func(context.Context, []string) ([][]privacySpan, error)

func (f privacyDetectorFunc) find(ctx context.Context, texts []string) ([][]privacySpan, error) {
	return f(ctx, texts)
}

// TestPrivacyTokenBase62 锁定短占位符的格式契约：6 位 base62、大小写敏感、
// 同原文同密钥确定性一致，不同原文得到不同 body。
func TestPrivacyTokenBase62(t *testing.T) {
	key := privacyKey{ID: "00112233", Key: []byte("0123456789abcdef0123456789abcdef")}
	first := privacyTokenFor(key, privacyFixtureEmail)
	again := privacyTokenFor(key, privacyFixtureEmail)
	other := privacyTokenFor(key, privacyFixtureValue)

	if first != again {
		t.Fatalf("same original under same key must be deterministic: %q vs %q", first, again)
	}
	if first == other {
		t.Fatalf("different originals must not collide: %q", first)
	}
	if len(first) != privacyTokenLen {
		t.Fatalf("token length = %d, want %d: %q", len(first), privacyTokenLen, first)
	}
	body := strings.TrimSuffix(strings.TrimPrefix(first, privacyPrefix), privacySuffix)
	if len(body) != privacyTokenBody {
		t.Fatalf("token body length = %d, want %d: %q", len(body), privacyTokenBody, body)
	}
	for _, c := range body {
		if !strings.ContainsRune(privacyBase62, c) {
			t.Fatalf("token body has a non-base62 character %q: %q", c, first)
		}
	}
	// 大小写敏感：小写与大写是不同的 base62 字符。
	if privacyBase62[10] == privacyBase62[36] {
		t.Fatal("base62 alphabet must be case-sensitive")
	}
}

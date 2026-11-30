package manualllm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fixturePrivacyDetector struct{}

func (fixturePrivacyDetector) find(_ context.Context, texts []string) ([][]privacySpan, error) {
	spans := make([][]privacySpan, len(texts))
	for i, text := range texts {
		for _, value := range []string{privacyFixtureEmail, privacyFixtureValue} {
			if at := strings.Index(text, value); at >= 0 {
				spans[i] = append(spans[i], privacySpan{start: at, end: at + len(value)})
			}
		}
	}
	return spans, nil
}

func TestPrivacyModelRejectsHashMismatch(t *testing.T) {
	dir := t.TempDir()
	file := privacyModelFiles[0]
	if err := os.WriteFile(filepath.Join(dir, file.name), make([]byte, file.size), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := newPrivacyModel(dir).find(t.Context(), []string{privacyFixtureEmail}); err == nil || !strings.Contains(err.Error(), "pinned SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 rejection before model parsing: %v", err)
	}
	options := PrivacyOptions{StateDir: t.TempDir(), ModelDir: dir, Enabled: true}
	broker := NewBrokerWithOptions(Options{Privacy: &options})
	t.Cleanup(broker.Close)
	recorder := httptest.NewRecorder()
	broker.ServeResponses(t.Context(), recorder, []byte(`{"stream":true,"input":"alice@example.com"}`))
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "privacy_unavailable") || strings.Contains(recorder.Body.String(), privacyFixtureEmail) {
		t.Fatalf("expected sanitized 503: %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestPrivacyModelPinnedReal(t *testing.T) {
	dir := os.Getenv("MAGPIE_GUARD_DIR")
	if dir == "" {
		t.Skip("MAGPIE_GUARD_DIR is not set")
	}
	p := newPrivacyService(PrivacyOptions{StateDir: t.TempDir(), ModelDir: dir, Enabled: true})
	t.Cleanup(p.close)
	const original = "zhangsan@example.com"
	const text = "联系人：张三，电话 13800138000，邮箱 " + original + "。"
	in := ResponsesInput{Messages: []Message{{Text: text}}}
	turn, err := p.mask(t.Context(), &in)
	if err != nil {
		t.Fatal(err)
	}
	masked := in.Messages[0].Text
	if strings.Contains(masked, original) || !privacyToken.MatchString(masked) || turn.restore(masked) != text {
		t.Fatal("pinned model did not mask and restore the email fixture")
	}
}

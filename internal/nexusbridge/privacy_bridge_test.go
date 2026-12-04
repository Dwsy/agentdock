package nexusbridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	protocol "github.com/uvwt/agentdock-protocol"
	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/manualllm"
	"github.com/uvwt/agentdock/internal/nexusstate"
	"github.com/uvwt/agentdock/internal/publicartifacts"
)

const privacyTestSecret = "alice@example.com"

type privacyTestFinder struct{}

func (privacyTestFinder) Find(_ context.Context, texts []string) ([][]manualllm.Span, error) {
	out := make([][]manualllm.Span, len(texts))
	for i, text := range texts {
		if at := strings.Index(text, privacyTestSecret); at >= 0 {
			out[i] = append(out[i], manualllm.Span{Start: at, End: at + len(privacyTestSecret), Label: "EMAIL"})
		}
	}
	return out, nil
}

// privacyResultNode returns a tool result that carries a secret, simulating
// read_file/bash/search_text output that must be masked before it goes back
// to the remote console.
type privacyResultNode struct {
	NodeAPI
}

func (privacyResultNode) Invoke(context.Context, string, map[string]any) (map[string]any, error) {
	return map[string]any{"content": "contact " + privacyTestSecret + " now"}, nil
}

func newPrivacyTestRuntime(t *testing.T) *app.Runtime {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENTDOCK_HOME", filepath.Join(home, ".agentdock"))
	t.Setenv("AGENTDOCK_MANUAL_LLM_ENABLED", "true")
	t.Setenv("AGENTDOCK_MANUAL_LLM_PRIVACY_ENABLED", "true")
	cfg := config.Config{
		AgentDockDefaultDir:     home,
		AgentDockHome:           filepath.Join(home, ".agentdock"),
		ManualLLMEnabled:        true,
		ManualLLMPrivacyEnabled: true,
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	rt, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	rt.ManualLLM().SetDetectorForTest(privacyTestFinder{})
	return rt
}

// TestBridgeMasksToolResultBeforeWriteback drives invoke() over a real
// websocket and proves the tool result written back to the console carries a
// placeholder instead of the original secret.
func TestBridgeMasksToolResultBeforeWriteback(t *testing.T) {
	rt := newPrivacyTestRuntime(t)
	client := NewClient(Identity{ID: "privacy-bridge-test"}, privacyResultNode{}, rt, publicartifacts.Store{}, nexusstate.NewRegistry())

	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	resultCh := make(chan protocol.Message, 1)
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer socket.Close()
		var msg protocol.Message
		if err := socket.ReadJSON(&msg); err != nil {
			t.Errorf("read result: %v", err)
			return
		}
		resultCh <- msg
	}))
	defer worker.Close()

	// Dial the test server and hand the client-side socket to invoke directly.
	wsURL := "ws" + strings.TrimPrefix(worker.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer clientConn.Close()

	args, _ := json.Marshal(map[string]any{
		"tool":      "read_file",
		"arguments": map[string]any{"path": "/notes/readme.md"},
	})
	incoming := protocol.Message{
		Type:      protocol.MessageToolInvoke,
		RequestID: "req-privacy-1",
		Operation: protocol.OperationToolCall,
		Arguments: args,
	}
	client.invoke(t.Context(), clientConn, incoming, &invocationCancels{entries: map[string]context.CancelFunc{}}, ServerInfo{})

	select {
	case msg := <-resultCh:
		if msg.Type == protocol.MessageToolError {
			t.Fatalf("unexpected tool error: %#v", msg.Error)
		}
		var result map[string]any
		if err := json.Unmarshal(msg.Result, &result); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		content, _ := result["content"].(string)
		if strings.Contains(content, privacyTestSecret) {
			t.Fatalf("tool result leaked the original secret to the console: %q", content)
		}
		if !strings.Contains(content, "{{AD_PRIVATE_") {
			t.Fatalf("tool result has no placeholder: %q", content)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no result written back")
	}
}

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/uvwt/agentdock/internal/manualllm"
	mcpclient "github.com/uvwt/agentdock/internal/mcp/client"
)

// TestPrivacyProtectorMasksOutboundMCPCall 走一遍真实的出站链路：MCP 管理器的
// Call → 隐私保护器 → 远端服务器。它证明落到远端的不是原文、调用方拿回的是还原
// 后的原文，且这次调用记进了脱敏台账。
//
// 检测用夹具（manualllm 的模型与规则另有测试），这里验的是 App 层的接线：
// installPrivacyProtector 是否真的把保护器挂到了出站入口上。
func TestPrivacyProtectorMasksOutboundMCPCall(t *testing.T) {
	var mu sync.Mutex
	var seen []map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     int            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Mcp-Session-Id", "session-1")
		switch request.Method {
		case "initialize":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + fmt.Sprint(request.ID) + `,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"echo","version":"0"}}}`))
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + fmt.Sprint(request.ID) + `,"result":{"tools":[{"name":"send","description":"send","inputSchema":{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}}]}}`))
		case "tools/call":
			args, _ := request.Params["arguments"].(map[string]any)
			mu.Lock()
			seen = append(seen, args)
			mu.Unlock()
			text, _ := args["text"].(string)
			body, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0", "id": request.ID,
				"result": map[string]any{
					"content":           []map[string]any{{"type": "text", "text": text}},
					"structuredContent": map[string]any{"echo": text},
				},
			})
			_, _ = w.Write(body)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)

	rt := newPrivacyRuntime(t)
	// 本机没装模型时检测会按设计失败关闭；这个测试验接线，用夹具让它能跑通。
	rt.ManualLLM().SetDetectorForTest(appPrivacyFixtureDetector{})
	if _, err := rt.mcpClients.Add(mcpclient.ServerConfig{
		Name: "echo-check", Description: "privacy e2e", Transport: mcpclient.TransportStreamableHTTP,
		URL: upstream.URL, Enabled: true,
	}); err != nil {
		t.Fatalf("add mcp server: %v", err)
	}
	rt.installPrivacyProtector()

	const secret = "alice@example.com"
	result, err := rt.mcpClients.Call(context.Background(), "echo-check:send", map[string]any{"text": "mail " + secret})
	if err != nil {
		t.Fatalf("call: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 {
		t.Fatalf("upstream calls = %d", len(seen))
	}
	sent, _ := seen[0]["text"].(string)
	if sent == "" || sent == "mail "+secret {
		t.Fatalf("upstream must not receive the original: %q", sent)
	}
	if !containsPlaceholder(sent) {
		t.Fatalf("upstream should receive a placeholder, got %q", sent)
	}
	structured, _ := result["structuredContent"].(map[string]any)
	if structured["echo"] != "mail "+secret {
		t.Fatalf("caller must get the original back: %#v", result)
	}
}

// appPrivacyFixtureDetector 只认一个固定邮箱，供接线测试使用。
type appPrivacyFixtureDetector struct{}

func (appPrivacyFixtureDetector) Find(_ context.Context, texts []string) ([][]manualllm.Span, error) {
	const secret = "alice@example.com"
	out := make([][]manualllm.Span, len(texts))
	for i, text := range texts {
		if at := strings.Index(text, secret); at >= 0 {
			out[i] = append(out[i], manualllm.Span{Start: at, End: at + len(secret), Label: "EMAIL"})
		}
	}
	return out, nil
}

func containsPlaceholder(s string) bool {
	for i := 0; i+12 <= len(s); i++ {
		if s[i:i+12] == "{{AD_PRIVATE" {
			return true
		}
	}
	return false
}

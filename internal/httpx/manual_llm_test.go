package httpx

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/auth"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/envstore"
	"github.com/uvwt/agentdock/internal/manualllm"
	"github.com/uvwt/agentdock/internal/mcp"
)

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (b *bearerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	rt := b.base
	if rt == nil {
		rt = http.DefaultTransport
	}
	return rt.RoundTrip(clone)
}

func TestManualLLMEndpointsDisabledByDefault(t *testing.T) {
	cfg := testConfig(t)
	cfg.ManualLLMEnabled = false
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	defer runtime.Close()

	mux := http.NewServeMux()
	oauthStore := auth.NewOAuthStore()
	registerRuntimeAPI(mux, runtime, cfg, oauthStore)
	registerManualLLM(mux, runtime, cfg, oauthStore)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when disabled, got %d", rec.Code)
	}

	mcpRec := httptest.NewRecorder()
	mux.ServeHTTP(mcpRec, httptest.NewRequest(http.MethodPost, "/mcp/manual", strings.NewReader(`{}`)))
	if mcpRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on /mcp/manual when disabled, got %d", mcpRec.Code)
	}

	qRec := httptest.NewRecorder()
	mux.ServeHTTP(qRec, newLocalRuntimeRequest(http.MethodGet, "/internal/runtime/manual-llm", nil))
	if qRec.Code != http.StatusOK || !strings.Contains(qRec.Body.String(), `"enabled":false`) {
		t.Fatalf("unexpected runtime manual-llm response: status=%d body=%s", qRec.Code, qRec.Body.String())
	}

	// Verify live toggle activates /v1/responses and /mcp/manual immediately without restart.
	tRec := httptest.NewRecorder()
	mux.ServeHTTP(tRec, newLocalJSONRuntimeRequest(http.MethodPost, "/internal/runtime/manual-llm/toggle", strings.NewReader(`{"enabled":true,"persist":false}`)))
	if tRec.Code != http.StatusOK || !strings.Contains(tRec.Body.String(), `"enabled":true`) {
		t.Fatalf("live toggle failed: status=%d body=%s", tRec.Code, tRec.Body.String())
	}
	liveRec := httptest.NewRecorder()
	liveReq := newLocalRuntimeRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"stream":false}`))
	mux.ServeHTTP(liveRec, liveReq)
	if liveRec.Code != http.StatusBadRequest || !strings.Contains(liveRec.Body.String(), "stream_required") {
		t.Fatalf("expected active /v1/responses handler after toggle, got %d (%s)", liveRec.Code, liveRec.Body.String())
	}

	// Verify toggling back false closes routes to 404 again.
	offRec := httptest.NewRecorder()
	mux.ServeHTTP(offRec, newLocalJSONRuntimeRequest(http.MethodPost, "/internal/runtime/manual-llm/toggle", strings.NewReader(`{"enabled":false,"persist":false}`)))
	if offRec.Code != http.StatusOK || !strings.Contains(offRec.Body.String(), `"enabled":false`) {
		t.Fatalf("live toggle off failed: status=%d body=%s", offRec.Code, offRec.Body.String())
	}
	afterOffRec := httptest.NewRecorder()
	mux.ServeHTTP(afterOffRec, newLocalRuntimeRequest(http.MethodPost, "/mcp/manual", strings.NewReader(`{}`)))
	if afterOffRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on /mcp/manual after toggle off, got %d", afterOffRec.Code)
	}

	// Verify omitting persist defaults to persisting AGENTDOCK_MANUAL_LLM_ENABLED into agentdock.env.
	runtimeRoot := t.TempDir()
	t.Setenv("AGENTDOCK_RUNTIME_ROOT", runtimeRoot)
	persistRec := httptest.NewRecorder()
	mux.ServeHTTP(persistRec, newLocalJSONRuntimeRequest(http.MethodPost, "/internal/runtime/manual-llm/toggle", strings.NewReader(`{"enabled":true}`)))
	if persistRec.Code != http.StatusOK || !strings.Contains(persistRec.Body.String(), `"persisted":true`) {
		t.Fatalf("expected default persisted toggle, got status=%d body=%s", persistRec.Code, persistRec.Body.String())
	}
	envVals, envErr := envstore.ParseFile(filepath.Join(runtimeRoot, "agentdock.env"))
	if envErr != nil || envVals["AGENTDOCK_MANUAL_LLM_ENABLED"] != "true" {
		t.Fatalf("expected AGENTDOCK_MANUAL_LLM_ENABLED=true persisted in agentdock.env, got %+v err=%v", envVals, envErr)
	}
	_ = os.Remove(filepath.Join(runtimeRoot, "agentdock.env"))
}

func TestManualLLMAuthLoopbackAndEndToEndSSEBridge(t *testing.T) {
	// Verify unauthenticated mode enforces direct loopback strictly on /v1/responses and /mcp/manual.
	cfgNoAuth := testConfig(t)
	cfgNoAuth.ManualLLMEnabled = true
	cfgNoAuth.AuthToken = ""
	rtNoAuth, err := app.NewRuntime(cfgNoAuth)
	if err != nil {
		t.Fatalf("new runtime no-auth: %v", err)
	}
	defer rtNoAuth.Close()

	noAuthMux := http.NewServeMux()
	registerManualLLM(noAuthMux, rtNoAuth, cfgNoAuth, auth.NewOAuthStore())
	evilReq := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"stream":true,"input":"hi"}`))
	evilReq.RemoteAddr = "127.0.0.1:43210"
	evilReq.Host = "127.0.0.1:8765"
	evilReq.Header.Set("Origin", "https://evil.example")
	evilRec := httptest.NewRecorder()
	noAuthMux.ServeHTTP(evilRec, evilReq)
	if evilRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin loopback request, got %d", evilRec.Code)
	}

	// Full authenticated HTTP test server with /mcp, /mcp/manual, /v1/responses, and /internal/runtime/*.
	cfg := testConfig(t)
	cfg.ManualLLMEnabled = true
	cfg.AuthToken = "manual-secret-token"
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	defer runtime.Close()

	oauthStore := auth.NewOAuthStore()
	mux := http.NewServeMux()
	registerRuntimeAPI(mux, runtime, cfg, oauthStore)
	mux.HandleFunc("/mcp", mcpEndpointHandler(mcp.NewServer(runtime, cfg), cfg, oauthStore))
	registerManualLLM(mux, runtime, cfg, oauthStore)

	srv := httptest.NewServer(mux)
	defer srv.Close()

	// 1. Unauthorized calls rejected with 401.
	respUnauth, err := http.Post(srv.URL+"/v1/responses", "application/json", strings.NewReader(`{"stream":true,"input":"hi"}`))
	if err != nil {
		t.Fatalf("unauth post failed: %v", err)
	}
	respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /v1/responses without bearer, got %d", respUnauth.StatusCode)
	}

	// 2. Connect official MCP SDK client to /mcp/manual with Bearer auth.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	authedClient := &http.Client{
		Transport: &bearerRoundTripper{token: cfg.AuthToken},
	}
	mcpClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "manual-bridge-test", Version: "1.0.0"}, nil)
	session, err := mcpClient.Connect(ctx, &mcpsdk.StreamableClientTransport{
		Endpoint:   srv.URL + "/mcp/manual",
		HTTPClient: authedClient,
	}, nil)
	if err != nil {
		t.Fatalf("connect /mcp/manual: %v", err)
	}
	defer session.Close()

	toolsList, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list /mcp/manual tools: %v", err)
	}
	if len(toolsList.Tools) != 2 {
		t.Fatalf("expected 2 tools on /mcp/manual, got %d", len(toolsList.Tools))
	}

	// 3. Verify standard /mcp still exposes full AgentDock tool catalog untouched.
	mainClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "main-test", Version: "1.0.0"}, nil)
	mainSession, err := mainClient.Connect(ctx, &mcpsdk.StreamableClientTransport{
		Endpoint:   srv.URL + "/mcp",
		HTTPClient: authedClient,
	}, nil)
	if err != nil {
		t.Fatalf("connect /mcp: %v", err)
	}
	defer mainSession.Close()
	mainTools, err := mainSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list /mcp tools: %v", err)
	}
	if len(mainTools.Tools) < 10 {
		t.Fatalf("expected intact full /mcp catalog, got %d tools", len(mainTools.Tools))
	}

	// 4. Send streaming POST /v1/responses request and bridge it via /mcp/manual!
	sseDone := make(chan string, 1)
	sseErr := make(chan error, 1)
	go func() {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/responses", bytes.NewReader([]byte(`{"model":"manual","stream":true,"input":"Hello via HTTP"}`)))
		if reqErr != nil {
			sseErr <- reqErr
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, doErr := authedClient.Do(req)
		if doErr != nil {
			sseErr <- doErr
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(resp.Body)
			sseErr <- http.ErrAbortHandler
			t.Errorf("unexpected status %d: %s", resp.StatusCode, string(raw))
			return
		}
		var out strings.Builder
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			out.WriteString(sc.Text())
			out.WriteByte('\n')
		}
		sseDone <- out.String()
	}()

	waitRes, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "llm_wait",
		Arguments: map[string]any{"wait_ms": 5000},
	})
	if err != nil || waitRes.IsError {
		t.Fatalf("llm_wait failed: err=%v res=%+v", err, waitRes)
	}
	var claimed manualllm.WaitOutput
	if err := json.Unmarshal([]byte(waitRes.Content[0].(*mcpsdk.TextContent).Text), &claimed); err != nil {
		t.Fatalf("decode wait output: %v", err)
	}
	reqID := claimed.Turn.RequestID

	// Check runtime API queue endpoint reports the claimed request.
	qReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/internal/runtime/manual-llm", nil)
	qReq.Header.Set("Authorization", "Bearer "+cfg.AuthToken)
	qResp, err := http.DefaultClient.Do(qReq)
	if err != nil {
		t.Fatalf("GET /internal/runtime/manual-llm failed: %v", err)
	}
	qBody, _ := io.ReadAll(qResp.Body)
	qResp.Body.Close()
	if qResp.StatusCode != http.StatusOK || !strings.Contains(string(qBody), reqID) || !strings.Contains(string(qBody), "llm_wait") {
		t.Fatalf("unexpected queue API response: status=%d body=%s", qResp.StatusCode, string(qBody))
	}

	subRes, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "llm_submit",
		Arguments: map[string]any{
			"request_id": reqID,
			"events": []any{
				map[string]any{"type": "text", "text": "HTTP SSE bridged!"},
				map[string]any{"type": "done", "reason": "stop"},
			},
		},
	})
	if err != nil || subRes.IsError {
		t.Fatalf("llm_submit failed: err=%v res=%+v", err, subRes)
	}

	select {
	case err := <-sseErr:
		t.Fatalf("SSE client failed: %v", err)
	case body := <-sseDone:
		if !strings.Contains(body, "HTTP SSE bridged!") || !strings.Contains(body, "event: response.completed") || !strings.Contains(body, "data: [DONE]") {
			t.Fatalf("unexpected SSE stream body:\n%s", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SSE completion")
	}

	// Verify POST /internal/runtime/manual-llm/cancel aborts a queued request.
	sse2Done := make(chan string, 1)
	go func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/responses", bytes.NewReader([]byte(`{"model":"manual","stream":true,"input":"Cancel me"}`)))
		req.Header.Set("Content-Type", "application/json")
		resp, doErr := authedClient.Do(req)
		if doErr != nil {
			return
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		sse2Done <- string(raw)
	}()

	// Poll queue until request appears, then cancel via runtime API.
	var cancelTarget string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		qReq2, _ := http.NewRequest(http.MethodGet, srv.URL+"/internal/runtime/manual-llm", nil)
		qReq2.Header.Set("Authorization", "Bearer "+cfg.AuthToken)
		resp, err := http.DefaultClient.Do(qReq2)
		if err == nil {
			var snap struct {
				Requests []manualllm.QueueEntryView `json:"requests"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&snap)
			resp.Body.Close()
			for _, entry := range snap.Requests {
				if entry.Status == "queued" {
					cancelTarget = entry.RequestID
					break
				}
			}
			if cancelTarget != "" {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if cancelTarget == "" {
		t.Fatal("queued request did not appear in /internal/runtime/manual-llm")
	}

	cReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/internal/runtime/manual-llm/cancel", strings.NewReader(`{"request_id":"`+cancelTarget+`","reason":"dashboard cancel test"}`))
	cReq.Header.Set("Authorization", "Bearer "+cfg.AuthToken)
	cReq.Header.Set("Content-Type", "application/json")
	cResp, err := http.DefaultClient.Do(cReq)
	if err != nil {
		t.Fatalf("POST cancel failed: %v", err)
	}
	cResp.Body.Close()
	if cResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on cancel, got %d", cResp.StatusCode)
	}
	body2 := <-sse2Done
	if !strings.Contains(body2, "event: response.failed") || !strings.Contains(body2, "dashboard cancel test") {
		t.Fatalf("expected response.failed on cancelled SSE, got:\n%s", body2)
	}
}

func TestManualV1ModelsEndpoint(t *testing.T) {
	cfg := testConfig(t)
	cfg.ManualLLMEnabled = true
	cfg.AuthToken = "models-test-token"
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	defer runtime.Close()

	oauthStore := auth.NewOAuthStore()
	mux := http.NewServeMux()
	registerManualLLM(mux, runtime, cfg, oauthStore)

	broker := runtime.ManualLLM()
	if broker == nil {
		t.Fatal("expected manual LLM broker when enabled")
	}

	fetchModels := func(t *testing.T) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer "+cfg.AuthToken)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on GET /v1/models, got %d (%s)", rec.Code, rec.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode /v1/models body: %v (%s)", err, rec.Body.String())
		}
		return body
	}

	// 1. 无任何请求时返回 200 与空 data 数组，不塞假数据。
	body := fetchModels(t)
	if body["object"] != "list" {
		t.Fatalf(`expected object="list", got %+v`, body["object"])
	}
	data, ok := body["data"].([]any)
	if !ok || len(data) != 0 {
		t.Fatalf("expected empty data array with no observations, got %#v", body["data"])
	}

	// 2. 实际观测到 /v1/responses 流量后按真实模型名回显。
	sendStreamingRequest := func(model string) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"model": model, "stream": true, "input": "hi"})
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+cfg.AuthToken)
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() { defer close(done); mux.ServeHTTP(rec, req) }()
		// 队列已登记模型后立刻取消，避免测试等待人工输入。
		deadline := time.Now().Add(3 * time.Second)
		var requestID string
		for time.Now().Before(deadline) {
			snap := broker.Snapshot(true, "/v1/responses", "/mcp/manual")
			for _, entry := range snap.Requests {
				if entry.Status == string(manualllm.StatusQueued) {
					requestID = entry.RequestID
					break
				}
			}
			if requestID != "" {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if requestID == "" {
			t.Fatalf("queued request for %q never appeared", model)
		}
		if _, err := broker.CancelRequest(requestID, "models endpoint test"); err != nil {
			t.Fatalf("cancel %q: %v", model, err)
		}
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("streaming request for %q did not finish after cancel", model)
		}
	}

	sendStreamingRequest("gpt-5.4-codex")
	sendStreamingRequest("gpt-5.4-codex")

	body = fetchModels(t)
	data, ok = body["data"].([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("expected exactly 1 observed model, got %#v", body["data"])
	}
	entry, _ := data[0].(map[string]any)
	if entry["id"] != "gpt-5.4-codex" || entry["object"] != "model" || entry["owned_by"] != "manual-bridge" {
		t.Fatalf("unexpected model entry shape: %#v", entry)
	}
	if requests, _ := entry["requests"].(float64); requests != 2 {
		t.Fatalf("expected requests=2 for repeated model, got %#v", entry["requests"])
	}
	if created, _ := entry["created"].(float64); created <= 0 {
		t.Fatalf("expected positive created unix, got %#v", entry["created"])
	}
	if lastSeen, _ := entry["last_seen"].(string); lastSeen == "" {
		t.Fatalf("expected last_seen timestamp, got %#v", entry["last_seen"])
	}
}

func TestManualV1ModelsPersistedAliases(t *testing.T) {
	const key = "AGENTDOCK_MANUAL_LLM_MODELS"
	const token = "models-test-token"
	cfg := testConfig(t)
	cfg.ManualLLMEnabled = true
	cfg.AuthToken = token
	envPath := filepath.Join(t.TempDir(), "agentdock.env")
	t.Setenv("AGENTDOCK_ENV_FILE", envPath)

	newMux := func(cfg config.Config) *http.ServeMux {
		t.Helper()
		rt, err := app.NewRuntime(cfg)
		if err != nil {
			t.Fatalf("new runtime: %v", err)
		}
		t.Cleanup(func() { _ = rt.Close() })
		mux := http.NewServeMux()
		oauthStore := auth.NewOAuthStore()
		registerManualLLM(mux, rt, cfg, oauthStore)
		registerRuntimeAPI(mux, rt, cfg, oauthStore)
		registerDashboard(mux, cfg, nil, mux)
		return mux
	}

	serve := func(mux *http.ServeMux, req *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d, want %d (%s)", req.Method, req.URL.Path, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	fetchModels := func(mux *http.ServeMux, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := newLocalRuntimeRequest(http.MethodGet, "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		return serve(mux, req, want)
	}

	before := newMux(cfg)
	serve(before, newLocalJSONRuntimeRequest(http.MethodPost, "/dashboard/api/config",
		strings.NewReader(`{"AGENTDOCK_MANUAL_LLM_MODELS":"bad\u0000alias"}`)), http.StatusBadRequest)
	serve(before, newLocalJSONRuntimeRequest(http.MethodPost, "/dashboard/api/config",
		strings.NewReader(`{"AGENTDOCK_MANUAL_LLM_MODELS":" gemini4neon, , gemini4neon, another-model "}`)), http.StatusOK)
	if body := fetchModels(before, http.StatusOK).Body.String(); !strings.Contains(body, `"data":[]`) {
		t.Fatalf("save should take effect after restart, got %s", body)
	}
	persisted, err := envstore.ParseFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := persisted[key]; got != " gemini4neon, , gemini4neon, another-model " {
		t.Fatalf("saved aliases = %q", got)
	}

	// Start a fresh runtime from the saved value without sending a Responses request.
	t.Setenv(key, persisted[key])
	t.Setenv("AGENTDOCK_MANUAL_LLM_ENABLED", "true")
	t.Setenv("AGENTDOCK_AUTH_TOKEN", token)
	t.Setenv("AGENTDOCK_HOME", cfg.AgentDockHome)
	t.Setenv("AGENTDOCK_DEFAULT_DIR", cfg.AgentDockDefaultDir)
	loaded, err := config.FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	after := newMux(loaded)
	configResp := serve(after, newLocalRuntimeRequest(http.MethodGet, "/dashboard/api/config", nil), http.StatusOK)
	var activeConfig struct{ Values map[string]string }
	if err := json.Unmarshal(configResp.Body.Bytes(), &activeConfig); err != nil {
		t.Fatal(err)
	}
	if got := activeConfig.Values[key]; got != "gemini4neon,gemini4neon,another-model" {
		t.Fatalf("active config aliases = %q", got)
	}
	serve(after, newLocalRuntimeRequest(http.MethodGet, "/v1/models", nil), http.StatusUnauthorized)
	assertAliases := func() {
		t.Helper()
		rec := fetchModels(after, http.StatusOK)
		var body struct {
			Object string
			Data   []struct {
				manualllm.ModelUsage
				Object string
				Owner  string `json:"owned_by"`
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Object != "list" || len(body.Data) != 2 || body.Data[0].ID != "gemini4neon" || body.Data[1].ID != "another-model" {
			t.Fatalf("unexpected model list: %s", rec.Body.String())
		}
		for _, model := range body.Data {
			if model.Object != "model" || model.Owner != "manual-bridge" || model.Requests != 0 || model.LastSeen != "" || model.Created <= 0 {
				t.Fatalf("unexpected unused alias: %+v", model)
			}
		}
	}
	assertAliases()

	toggle := func(payload string) {
		t.Helper()
		req := newLocalJSONRuntimeRequest(http.MethodPost, "/internal/runtime/manual-llm/toggle", strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+token)
		serve(after, req, http.StatusOK)
	}
	toggle(`{"enabled":false,"persist":false}`)
	fetchModels(after, http.StatusNotFound)
	toggle(`{"enabled":true,"persist":false}`)
	assertAliases()
}

func TestManualV1ModelsDisabledAndMethodMismatch(t *testing.T) {
	// manual LLM 关闭时 /v1/models 与 /v1/responses 一样返回 404。
	cfgOff := testConfig(t)
	cfgOff.ManualLLMEnabled = false
	runtimeOff, err := app.NewRuntime(cfgOff)
	if err != nil {
		t.Fatalf("new runtime off: %v", err)
	}
	defer runtimeOff.Close()

	offMux := http.NewServeMux()
	registerManualLLM(offMux, runtimeOff, cfgOff, auth.NewOAuthStore())
	offRec := httptest.NewRecorder()
	offMux.ServeHTTP(offRec, newLocalRuntimeRequest(http.MethodGet, "/v1/models", nil))
	if offRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on /v1/models when manual LLM disabled, got %d", offRec.Code)
	}

	// 开启后非 GET/HEAD 请求按本仓库惯例返回 405 + Allow。
	cfgOn := testConfig(t)
	cfgOn.ManualLLMEnabled = true
	runtimeOn, err := app.NewRuntime(cfgOn)
	if err != nil {
		t.Fatalf("new runtime on: %v", err)
	}
	defer runtimeOn.Close()

	onMux := http.NewServeMux()
	registerManualLLM(onMux, runtimeOn, cfgOn, auth.NewOAuthStore())
	badRec := httptest.NewRecorder()
	onMux.ServeHTTP(badRec, newLocalRuntimeRequest(http.MethodPost, "/v1/models", strings.NewReader(`{}`)))
	if badRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on POST /v1/models, got %d", badRec.Code)
	}
	if allow := badRec.Header().Get("Allow"); !strings.Contains(allow, http.MethodGet) {
		t.Fatalf("expected Allow header to include GET, got %q", allow)
	}

	headRec := httptest.NewRecorder()
	onMux.ServeHTTP(headRec, newLocalRuntimeRequest(http.MethodHead, "/v1/models", nil))
	if headRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on HEAD /v1/models, got %d", headRec.Code)
	}
}

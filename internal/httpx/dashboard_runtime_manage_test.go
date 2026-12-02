package httpx

import (
	"archive/zip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/auth"
	"github.com/uvwt/agentdock/internal/observability"
	"github.com/uvwt/agentdock/internal/plugin"
	"github.com/uvwt/agentdock/internal/runtimeapi"
)

func TestDashboardSessionManagesPluginsWithReview(t *testing.T) {
	cfg := remoteAuthConfig(t)
	mux := newDashboardTestMux(t, cfg, newTestConsoleSession(t))
	cookie := requireSessionCookie(t, loginThroughDashboard(t, mux, testConsolePassword, ""))
	const target = "/dashboard/api/plugins"
	const manifest = `{"$schema":"https://agent-plugins.org/schemas/1.0.0/plugin.schema.json","name":"web-demo","version":"1.0.0","description":"Dashboard Plugin fixture"}`
	source := filepath.Join(cfg.AgentDockDefaultDir, "web-plugin")
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	writeManifest := func(content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, "plugin.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest(manifest)
	validate := `{"action":"validate","source":"web-plugin"}`

	for _, tc := range []struct {
		name, body, contentType, origin string
		cookie                          *http.Cookie
		status                          int
	}{
		{"anonymous", validate, "application/json", testConsolePublicURL, nil, http.StatusUnauthorized},
		{"foreign origin", validate, "application/json", "https://foreign.example", cookie, http.StatusUnauthorized},
		{"non JSON", validate, "text/plain", testConsolePublicURL, cookie, http.StatusUnsupportedMediaType},
		{"unknown field", `{"action":"validate","source":"web-plugin","url":"https://example.test"}`, "application/json", testConsolePublicURL, cookie, http.StatusBadRequest},
		{"trailing value", validate + `{}`, "application/json", testConsolePublicURL, cookie, http.StatusBadRequest},
		{"null", `null`, "application/json", testConsolePublicURL, cookie, http.StatusBadRequest},
		{"over limit", validate + strings.Repeat(" ", (64<<10)-len(validate)+1), "application/json", testConsolePublicURL, cookie, http.StatusBadRequest},
		{"URL source", `{"action":"validate","source":"https://example.test/plugin.zip"}`, "application/json", testConsolePublicURL, cookie, http.StatusBadRequest},
		{"outside workspace", `{"action":"validate","source":` + jsonString(t, t.TempDir()) + `}`, "application/json", testConsolePublicURL, cookie, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := newRemoteDashboardRequest(http.MethodPost, target, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			req.Header.Set("Origin", tc.origin)
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			res := serveDashboardRequest(mux, req)
			if res.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", res.Code, tc.status, res.Body)
			}
		})
	}

	post := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		req := newRemoteDashboardRequest(http.MethodPost, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", testConsolePublicURL)
		req.AddCookie(cookie)
		return serveDashboardRequest(mux, req)
	}
	getReview := func(body string) plugin.Review {
		t.Helper()
		res := post(body)
		var result struct{ Review plugin.Review }
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || res.Code != http.StatusOK || !result.Review.Valid || result.Review.ReviewToken == "" {
			t.Fatalf("validate status=%d body=%s err=%v", res.Code, res.Body, err)
		}
		return result.Review
	}
	first := getReview(validate + strings.Repeat(" ", (64<<10)-len(validate)))
	install := `{"action":"install","source":"web-plugin","enabled":false,"review_token":` + jsonString(t, first.ReviewToken) + `}`
	writeManifest(strings.Replace(manifest, "1.0.0\",\"description", "1.1.0\",\"description", 1))
	if res := post(install); res.Code == http.StatusOK || !strings.Contains(res.Body.String(), "PLUGIN_REVIEW_CHANGED") {
		t.Fatalf("stale review status=%d body=%s", res.Code, res.Body)
	}
	second := getReview(validate)
	install = strings.Replace(install, first.ReviewToken, second.ReviewToken, 1)
	if res := post(install); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"enabled":false`) {
		t.Fatalf("install status=%d body=%s", res.Code, res.Body)
	}
	archive, err := os.Create(filepath.Join(cfg.AgentDockDefaultDir, "web-plugin.zip"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = archive.Close() })
	zipWriter := zip.NewWriter(archive)
	entry, err := zipWriter.Create("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(strings.Replace(manifest, "1.0.0\",\"description", "1.2.0\",\"description", 1))); err != nil {
		t.Fatal(err)
	}
	if err := zipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	third := getReview(`{"action":"validate","source":"web-plugin.zip"}`)
	for _, body := range []string{
		`{"action":"update","source":"web-plugin.zip","review_token":` + jsonString(t, third.ReviewToken) + `}`,
		`{"action":"enable","name":"web-demo"}`,
		`{"action":"disable","name":"web-demo"}`,
		`{"action":"remove","name":"web-demo","data_policy":"keep"}`,
	} {
		if res := post(body); res.Code != http.StatusOK {
			t.Fatalf("POST %s: status=%d body=%s", body, res.Code, res.Body)
		}
	}
}

func TestDashboardAndRuntimeMCPCaptureHideCredentialBodies(t *testing.T) {
	cfg := remoteAuthConfig(t)
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	mux := http.NewServeMux()
	oauthStore := auth.NewOAuthStore()
	registerRuntimeAPI(mux, runtime, cfg, oauthStore)
	registerDashboard(mux, cfg, newTestConsoleSession(t), runtimeAPIHandler(runtime, cfg, oauthStore))
	cookie := requireSessionCookie(t, loginThroughDashboard(t, mux, testConsolePassword, ""))
	for _, target := range []string{"/internal/runtime/plugins", "/internal/runtime/mcp"} {
		req := newLocalJSONRuntimeRequest(http.MethodPost, target, strings.NewReader(`{}`))
		req.AddCookie(cookie)
		if res := serveDashboardRequest(mux, req); res.Code != http.StatusUnauthorized {
			t.Fatalf("console session authenticated directly on %s: %d %s", target, res.Code, res.Body)
		}
	}
	capture := observability.NewCaptureStore(true, 20)
	capturedHandler := captureHandler(mux, capture)
	const secret = "scoped-credential-test-value"
	const setEnv = `{"action":"env_set","name":"demo","key":"DEMO_TOKEN","value":"` + secret + `"}`
	for _, target := range []string{"/internal/runtime/mcp/", "/dashboard/api/mcp/"} {
		request := func(body string) *httptest.ResponseRecorder {
			t.Helper()
			var req *http.Request
			if strings.HasPrefix(target, "/dashboard/") {
				req = newRemoteDashboardRequest(http.MethodPost, target, strings.NewReader(body))
				req.AddCookie(cookie)
			} else {
				req = newLocalRuntimeRequest(http.MethodPost, target, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+cfg.AuthToken)
			}
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			capturedHandler.ServeHTTP(res, req)
			return res
		}
		add := request(`{"action":"add","name":"demo","description":"demo","transport":"stdio","command":"demo","enabled":false}`)
		if add.Code != http.StatusOK && !strings.Contains(add.Body.String(), "MCP_SERVER_EXISTS") {
			t.Fatalf("add status=%d body=%s", add.Code, add.Body)
		}
		capture.Clear()
		res := request(setEnv)
		if res.Code != http.StatusOK || strings.Contains(res.Body.String(), secret) {
			t.Fatalf("POST %s status=%d body=%s", target, res.Code, res.Body)
		}
		for _, record := range capture.Query(observability.CaptureQuery{}) {
			if record.Path != target || record.Status != http.StatusOK || record.Request.Bytes != int64(len(setEnv)) || record.Request.Body != "" || record.Response.Body != "" || record.Response.Bytes == 0 {
				t.Fatalf("capture = %#v", record)
			}
		}
		if capture.Status().Count != 1 {
			t.Fatalf("expected one record for %s, got %+v", target, capture.Status())
		}
	}
}

func TestDashboardSessionUpdatesMCPAndShowsOnlyVariableBindings(t *testing.T) {
	cfg := remoteAuthConfig(t)
	mux := newDashboardTestMux(t, cfg, newTestConsoleSession(t))
	cookie := requireSessionCookie(t, loginThroughDashboard(t, mux, testConsolePassword, ""))
	request := func(method, target, body string, session *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := newRemoteDashboardRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", testConsolePublicURL)
		if session != nil {
			req.AddCookie(session)
		}
		return serveDashboardRequest(mux, req)
	}
	const target = "/dashboard/api/mcp"
	const add = `{"action":"add","name":"demo","description":"Initial","transport":"streamable_http","url":"https://old.example/mcp","enabled":false}`
	const update = `{"action":"update","name":"demo","description":"Edited","transport":"streamable_http","url":"https://new.example/mcp","header_env":{"Authorization":"DEMO_TOKEN"},"timeout_ms":2500}`
	if res := request(http.MethodPost, target, add, cookie); res.Code != http.StatusOK {
		t.Fatalf("add: %d %s", res.Code, res.Body)
	}
	if res := request(http.MethodPost, target, add, cookie); res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "MCP_SERVER_EXISTS") {
		t.Fatalf("duplicate add: %d %s", res.Code, res.Body)
	}
	if res := request(http.MethodPost, target, update, nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous update: %d %s", res.Code, res.Body)
	}
	if res := request(http.MethodPost, target, update, cookie); res.Code != http.StatusOK {
		t.Fatalf("update: %d %s", res.Code, res.Body)
	}
	res := request(http.MethodGet, target+"/demo", "", cookie)
	for _, want := range []string{`"server":{`, `"config":{`, `"enabled":false`, `"url":"https://new.example/mcp"`, `"timeout_ms":2500`, `"Authorization":"[REDACTED]"`, `"header_bindings":[{"target":"Authorization","variable":"DEMO_TOKEN"}]`, `"env_bindings":[]`} {
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), want) {
			t.Errorf("inspect missing %s: %d %s", want, res.Code, res.Body)
		}
	}
	const stdio = `{"action":"update","name":"demo","description":"Local","transport":"stdio","command":"demo","env_from_env":{"PASSWORD":"DEMO_TOKEN"},"enabled":true}`
	if res := request(http.MethodPost, target, stdio, cookie); res.Code != http.StatusOK {
		t.Fatalf("change transport: %d %s", res.Code, res.Body)
	}
	res = request(http.MethodGet, target+"/demo", "", cookie)
	for _, want := range []string{`"enabled":true`, `"PASSWORD":"[REDACTED]"`, `"header_bindings":[]`, `"env_bindings":[{"target":"PASSWORD","variable":"DEMO_TOKEN"}]`} {
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), want) {
			t.Errorf("inspect missing %s: %d %s", want, res.Code, res.Body)
		}
	}
	if strings.Contains(res.Body.String(), "https://new.example/mcp") {
		t.Fatalf("stdio update retained HTTP config: %s", res.Body)
	}
}

type mcpAuthorizationRuntime struct{ runtimeapi.Runtime }

const testAuthorizationURL = "https://issuer.example/authorize?state=test-one-time-state"

func (mcpAuthorizationRuntime) RuntimeMCPManage(_ context.Context, _ map[string]any) (app.Result, error) {
	return app.Result{"action": "authorize", "authorization_url": testAuthorizationURL}, nil
}

func TestRuntimeMCPAuthorizationURLReachesCallerWithoutCaptureOrCaching(t *testing.T) {
	cfg := testConfig(t)
	capture := observability.NewCaptureStore(true, 10)
	handler := captureHandler(runtimeAPIHandler(mcpAuthorizationRuntime{}, cfg, auth.NewOAuthStore()), capture)
	res := httptest.NewRecorder()
	req := newLocalJSONRuntimeRequest(http.MethodPost, "/internal/runtime/mcp", strings.NewReader(`{"action":"authorize","name":"demo"}`))
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), testAuthorizationURL) || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("authorization response: %d %s %v", res.Code, res.Body, res.Header())
	}
	records := capture.Query(observability.CaptureQuery{})
	if len(records) != 1 || records[0].Response.Body != "" || records[0].Response.Bytes != int64(res.Body.Len()) {
		t.Fatalf("authorization capture: %+v", records)
	}
}

func jsonString(t *testing.T, value string) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

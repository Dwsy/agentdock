package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/auth"
	"github.com/uvwt/agentdock/internal/runtimeapi"
)

func TestToolProfilesHTTPAndDashboard(t *testing.T) {
	cfg := testConfig(t)
	cfg.AuthToken = "test-tool-profiles-token"
	rt, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	mux := http.NewServeMux()
	registerRuntimeAPI(mux, rt, cfg, auth.NewOAuthStore())
	dashboard := dashboardAPIHandler(cfg, nil, mux)
	const dashboardPath = "/dashboard/api/config/tool-profiles"
	const toggle = `{"action":"toggle","name":"bash","enabled":false}`
	serve := func(handler http.Handler, req *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: status = %d, want %d; body = %s", req.Method, req.URL.Path, res.Code, want, res.Body.String())
		}
		return res
	}
	newAuthorizedPost := func() *http.Request {
		req := newLocalJSONRuntimeRequest(http.MethodPost, runtimeapi.ToolProfilesPath, strings.NewReader(toggle))
		req.Header.Set("Authorization", "Bearer "+cfg.AuthToken)
		return req
	}
	serve(mux, newLocalJSONRuntimeRequest(http.MethodPost, runtimeapi.ToolProfilesPath, strings.NewReader(toggle)), http.StatusUnauthorized)
	badHost := newAuthorizedPost()
	badHost.Host = "foreign.example"
	serve(mux, badHost, http.StatusForbidden)
	badOrigin := newAuthorizedPost()
	badOrigin.Header.Set("Origin", "https://foreign.example")
	serve(mux, badOrigin, http.StatusForbidden)
	noJSON := newAuthorizedPost()
	noJSON.Header.Del("Content-Type")
	serve(mux, noJSON, http.StatusUnsupportedMediaType)
	method := serve(dashboard, newLocalRuntimeRequest(http.MethodDelete, dashboardPath, nil), http.StatusMethodNotAllowed)
	if method.Header().Get("Allow") != "GET, POST" {
		t.Fatalf("Allow = %q", method.Header().Get("Allow"))
	}
	if !slices.Contains(rt.ToolNames(), "bash") {
		t.Fatal("a rejected request disabled bash")
	}
	serve(dashboard, newLocalJSONRuntimeRequest(http.MethodPost, dashboardPath, strings.NewReader(toggle)), http.StatusOK)
	serve(dashboard, newLocalJSONRuntimeRequest(http.MethodPost, dashboardPath, strings.NewReader(`{"action":"save","name":"只读配置"}`)), http.StatusOK)
	res := serve(dashboard, newLocalRuntimeRequest(http.MethodGet, dashboardPath, nil), http.StatusOK)
	var result struct {
		OK            bool     `json:"ok"`
		ActiveProfile string   `json:"active_profile"`
		Profiles      []string `json:"profiles"`
		Tools         []struct {
			Name      string `json:"name"`
			Title     string `json:"title"`
			Available bool   `json:"available"`
			Enabled   bool   `json:"enabled"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.ActiveProfile != "只读配置" || !slices.Equal(result.Profiles, []string{"default", "只读配置"}) {
		t.Fatalf("unexpected response: %s", res.Body.String())
	}
	for _, tool := range result.Tools {
		if tool.Name == "bash" {
			if tool.Title == "" || !tool.Available || tool.Enabled {
				t.Fatalf("unexpected bash row: %+v", tool)
			}
			return
		}
	}
	t.Fatal("bash is missing from the dashboard response")
}

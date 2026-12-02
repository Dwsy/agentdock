package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/uvwt/agentdock/internal/envstore"
	"github.com/uvwt/agentdock/internal/mcp/oauthclient"
)

func TestUpdateStandalonePersistsConfigurationAndInvalidatesTools(t *testing.T) {
	m, connections := newRecoveryTestManager(t, []any{map[string]any{"name": "echo", "inputSchema": map[string]any{"type": "object"}}}, nil)
	ctx := context.Background()
	cfg, _, err := m.Inspect("review")
	if err != nil {
		t.Fatal(err)
	}
	scope := envstore.Scope{Kind: envstore.ScopeMCP, Name: cfg.Name}
	if err := m.envs.Set(scope, "DEMO_TOKEN", "scoped-test-value"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPrivacyOptOut(cfg.Name, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Refresh(ctx, cfg.Name); err != nil {
		t.Fatal(err)
	}
	cfg.Description = "Updated configuration"
	cfg.TimeoutMS = 5000
	if updated, err := m.Update(cfg, nil); err != nil || updated.ToolCount != 0 || updated.Status != "idle" || !updated.Enabled {
		t.Fatalf("Update = %+v, %v", updated, err)
	}
	if _, tools, err := m.Refresh(ctx, cfg.Name); err != nil || len(tools) != 1 || connections.Load() != 2 {
		t.Fatalf("Refresh after update = %+v, %v, initializations %d", tools, err, connections.Load())
	}
	stored, err := m.store.load()
	if err != nil {
		t.Fatal(err)
	}
	if got := stored[cfg.Name]; got.Description != cfg.Description || got.TimeoutMS != 5000 || !got.Enabled || !got.PrivacyOptOut {
		t.Fatalf("persisted config = %+v", got)
	}
	vars, err := m.envs.Load(scope)
	if err != nil || vars["DEMO_TOKEN"] != "scoped-test-value" {
		t.Fatalf("update discarded scoped credentials: %v", err)
	}
	invalid := cfg
	invalid.URL = "invalid-url"
	if _, err := m.Update(invalid, nil); mcpErrorCode(err) != "MCP_CONFIG_INVALID" {
		t.Fatalf("invalid update: %v", err)
	}
	if got, summary, err := m.Inspect(cfg.Name); err != nil || got.URL != cfg.URL || summary.ToolCount != 1 {
		t.Fatalf("invalid update changed the config or cached tools: %+v %+v %v", got, summary, err)
	}
	if got, err := m.Update(stored[cfg.Name], nil); err != nil || got.ToolCount != 1 || got.Status != "ready" {
		t.Fatalf("identical update changed the active connection: %+v %v", got, err)
	}
}

func TestUpdateRejectsMissingAndPluginOwnedNames(t *testing.T) {
	m, _ := newRecoveryTestManager(t, []any{}, nil)
	cfg := ServerConfig{
		Name: "owned", Description: "Plugin fixture", Transport: TransportStdio, Command: "example",
		SourceType: "plugin", PluginName: "fixture", StorageKey: "fixture-owned", PluginRuntimeRoot: t.TempDir(), PluginDataDir: t.TempDir(),
	}
	if _, err := m.Update(cfg, nil); mcpErrorCode(err) != "MCP_SERVER_NOT_FOUND" {
		t.Fatalf("update missing: %v", err)
	}
	if err := m.SetOwnedServers([]ServerConfig{cfg}); err != nil {
		t.Fatal(err)
	}
	cfg.Command = "unexpected"
	if _, err := m.Update(cfg, nil); mcpErrorCode(err) != "MCP_OWNED_BY_PLUGIN" {
		t.Fatalf("update owned: %v", err)
	}
	if got, _, err := m.Inspect("owned"); err != nil || got.Command != "example" {
		t.Fatalf("owned config = %+v, %v", got, err)
	}
}

func TestUpdateEndpointCancelsOldOAuthCallback(t *testing.T) {
	m, _ := newRecoveryTestManager(t, []any{}, nil)
	ctx := context.Background()
	oldEndpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-protected-resource":
			_ = json.NewEncoder(w).Encode(map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base}})
		case "/.well-known/oauth-authorization-server":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token", "registration_endpoint": base + "/register",
				"response_types_supported": []string{"code"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"},
			})
		case "/register":
			var request map[string]any
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			request["client_id"] = "test-client"
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(request)
		case "/token":
			if err := r.ParseForm(); err != nil || r.Form.Get("code") != "initial-code" {
				t.Errorf("unexpected token exchange: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "issued-test-value", "token_type": "Bearer", "expires_in": 3600})
		case "/replacement":
			if r.Header.Get("Authorization") != "" {
				t.Error("replacement endpoint received the previous authorization")
			}
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer oldEndpoint.Close()
	cfg, _, err := m.Inspect("review")
	if err != nil {
		t.Fatal(err)
	}
	cfg.URL = oldEndpoint.URL + "/mcp"
	if _, err := m.Update(cfg, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.SetOAuthCallback(oauthclient.CallbackOption{ID: oauthclient.CallbackLocal, Label: "Local", RedirectURL: "http://127.0.0.1:8765/oauth/mcp/callback"}); err != nil {
		t.Fatal(err)
	}
	flow, err := m.Authorize(ctx, cfg.Name, oauthclient.CallbackLocal)
	if err != nil {
		t.Fatal(err)
	}
	authorizeURL, err := url.Parse(flow.AuthorizationURL)
	if err != nil || authorizeURL.Query().Get("state") == "" {
		t.Fatalf("authorize result = %+v, %v", flow, err)
	}
	if err := m.DeliverOAuthCallback(oauthclient.CallbackResult{State: authorizeURL.Query().Get("state"), Code: "initial-code"}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		source, err := m.oauth.Handler(cfg.Name, cfg.StorageKey, cfg.URL).TokenSource(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if source != nil && m.oauth.Status(cfg.StorageKey, cfg.URL) != oauthclient.StatusAuthorizing {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("OAuth grant was not issued")
		}
		time.Sleep(10 * time.Millisecond)
	}
	flow, err = m.Authorize(ctx, cfg.Name, oauthclient.CallbackLocal)
	if err != nil {
		t.Fatal(err)
	}
	authorizeURL, err = url.Parse(flow.AuthorizationURL)
	if err != nil || authorizeURL.Query().Get("state") == "" {
		t.Fatalf("second authorization state missing: %v", err)
	}
	cfg.Description = "Same endpoint"
	if _, err := m.Update(cfg, nil); err != nil {
		t.Fatal(err)
	}
	if current, err := m.Authorize(ctx, cfg.Name, oauthclient.CallbackLocal); err != nil || current.AuthorizationURL != flow.AuthorizationURL {
		t.Fatalf("same endpoint discarded pending flow: %+v, %v", current, err)
	}
	cfg.URL = oldEndpoint.URL + "/replacement"
	if _, err := m.Update(cfg, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.DeliverOAuthCallback(oauthclient.CallbackResult{State: authorizeURL.Query().Get("state"), Code: "old-code"}); mcpErrorCode(err) != "MCP_AUTH_STATE_MISMATCH" {
		t.Fatalf("old callback accepted after endpoint update: %v", err)
	}
	if _, _, err := m.Refresh(ctx, cfg.Name); err == nil {
		t.Fatal("replacement endpoint accepted a request without authorization")
	}
	if source, err := m.oauth.Handler(cfg.Name, cfg.StorageKey, oldEndpoint.URL+"/mcp").TokenSource(ctx); err != nil || source != nil {
		t.Fatalf("old endpoint grant survived replacement: %v", err)
	}
}

func mcpErrorCode(err error) string {
	var mcpErr *Error
	if errors.As(err, &mcpErr) {
		return mcpErr.Code
	}
	return ""
}

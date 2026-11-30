package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 模拟登录用户和 Linux systemd 服务使用不同 HOME 的场景。
// 显式指定服务数据目录时，配对和状态查询必须指向同一份设备身份。
func TestNexusPairUsesExplicitServiceDataDirectory(t *testing.T) {
	userHome := t.TempDir()
	serviceHome := t.TempDir()
	t.Setenv("AGENTDOCK_HOME", userHome)
	pairServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/nodes/pair" {
			t.Errorf("unexpected pairing request: %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"node":{"id":"node_test"},"device_token":"secret"}`))
	}))
	defer pairServer.Close()

	var output bytes.Buffer
	err := run(t.Context(), []string{"nexus", "pair", "--endpoint", pairServer.URL, "--code", "test-code", "--agentdock-home", serviceHome}, &output, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	identityPath := filepath.Join(serviceHome, "nexus", "device.json")
	if _, err := os.Stat(identityPath); err != nil {
		t.Fatalf("service identity not saved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(userHome, "nexus", "device.json")); !os.IsNotExist(err) {
		t.Fatalf("pair unexpectedly wrote into login user's home: %v", err)
	}
	if !strings.Contains(output.String(), identityPath) {
		t.Fatalf("pair success must display the real identity path: %s", output.String())
	}
	output.Reset()
	err = run(t.Context(), []string{"nexus", "status", "--json", "--agentdock-home", serviceHome}, &output, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"paired":true`) {
		t.Fatalf("service identity not visible from status: %s", output.String())
	}
	output.Reset()
	err = run(t.Context(), []string{"nexus", "status", "--json"}, &output, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"paired":false`) {
		t.Fatalf("login user's identity must remain separate: %s", output.String())
	}
}

func TestNexusPairAndStatusExposeWorkersEditionAndProtocolVersion(t *testing.T) {
	home := t.TempDir()
	pairServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{
			"node":{"id":"node_wk_cli"},
			"device_token":"nx_cli_secret",
			"server_edition":"workers",
			"server_version":"0.1.0-workers",
			"protocol_version":"2",
			"contract_version":"0.9.0"
		}`))
	}))
	defer pairServer.Close()

	var output bytes.Buffer
	err := run(t.Context(), []string{"nexus", "pair", "--endpoint", pairServer.URL, "--code", "pair_cli", "--agentdock-home", home}, &output, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "edition=workers") || !strings.Contains(output.String(), "protocol=v2/0.9.0") {
		t.Fatalf("pair output missing workers/protocol summary: %s", output.String())
	}

	output.Reset()
	err = run(t.Context(), []string{"nexus", "status", "--json", "--agentdock-home", home}, &output, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"server_edition":"workers"`) || !strings.Contains(output.String(), `"is_workers":true`) || !strings.Contains(output.String(), `"protocol_version":"2"`) {
		t.Fatalf("status json missing workers/protocol fields: %s", output.String())
	}

	output.Reset()
	err = run(t.Context(), []string{"nexus", "status", "--agentdock-home", home}, &output, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "edition=workers") || !strings.Contains(output.String(), "protocol=v2/0.9.0") {
		t.Fatalf("status output missing workers/protocol summary: %s", output.String())
	}
}

// nexusStatusPayload 是 `agentdock nexus status --json` 的输出契约镜像。
type nexusStatusPayload struct {
	Version         int    `json:"version"`
	Active          string `json:"active"`
	Count           int    `json:"count"`
	Paired          bool   `json:"paired"`
	Endpoint        string `json:"endpoint"`
	NodeID          string `json:"node_id"`
	DeviceID        string `json:"device_id"`
	ServerEdition   string `json:"server_edition"`
	ProtocolVersion string `json:"protocol_version"`
	ContractVersion string `json:"contract_version"`
	IsWorkers       bool   `json:"is_workers"`
	Nexus           []struct {
		ID        string `json:"id"`
		Alias     string `json:"alias"`
		Endpoint  string `json:"endpoint"`
		NodeID    string `json:"node_id"`
		Active    bool   `json:"active"`
		Connected bool   `json:"connected"`
	} `json:"nexus"`
}

func runNexusStatusJSON(t *testing.T, home string) nexusStatusPayload {
	t.Helper()
	var output bytes.Buffer
	if err := run(t.Context(), []string{"nexus", "status", "--json", "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var payload nexusStatusPayload
	if err := json.Unmarshal(output.Bytes(), &payload); err != nil {
		t.Fatalf("status json = %s: %v", output.String(), err)
	}
	return payload
}

func newPairingServer(t *testing.T, nodeID string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/nodes/pair" {
			t.Errorf("unexpected pairing request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"node":{"id":"` + nodeID + `"},"device_token":"token-` + nodeID + `"}`))
	}))
	t.Cleanup(server.Close)
	return server
}

// v1 单条身份文件必须能被 status 读出，且身份 ID 稳定。
func TestNexusStatusReadsLegacyIdentityFile(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "nexus", "device.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := `{"version":1,"endpoint":"https://nexus.example.com","node_id":"node_legacy","device_id":"device_legacy_01","device_token":"secret"}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	payload := runNexusStatusJSON(t, home)
	if !payload.Paired || payload.Count != 1 || len(payload.Nexus) != 1 {
		t.Fatalf("payload = %#v", payload)
	}
	if payload.Endpoint != "https://nexus.example.com" || payload.NodeID != "node_legacy" {
		t.Fatalf("payload = %#v", payload)
	}
	if payload.Active != payload.Nexus[0].ID || !strings.HasPrefix(payload.Active, "nx_") {
		t.Fatalf("payload = %#v", payload)
	}
	again := runNexusStatusJSON(t, home)
	if again.Active != payload.Active {
		t.Fatalf("legacy identity id changed: %q vs %q", payload.Active, again.Active)
	}
}

// 同一 endpoint 重复配对必须覆盖原条目：身份 ID 不变，节点凭据刷新。
func TestNexusPairSameEndpointOverwritesIdentity(t *testing.T) {
	home := t.TempDir()
	server := newPairingServer(t, "node_one")
	var output bytes.Buffer
	if err := run(t.Context(), []string{"nexus", "pair", "--endpoint", server.URL, "--code", "code", "--alias", "官方", "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	first := runNexusStatusJSON(t, home)
	if first.Count != 1 || first.Nexus[0].Alias != "官方" {
		t.Fatalf("payload = %#v", first)
	}

	output.Reset()
	if err := run(t.Context(), []string{"nexus", "pair", "--endpoint", server.URL, "--code", "code", "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	second := runNexusStatusJSON(t, home)
	if second.Count != 1 {
		t.Fatalf("re-pair must not add an identity: %#v", second)
	}
	if second.Active != first.Active {
		t.Fatalf("identity id changed on re-pair: %q vs %q", first.Active, second.Active)
	}
	if second.Nexus[0].Alias != "官方" {
		t.Fatalf("alias was not preserved: %#v", second.Nexus[0])
	}
}

// 两条 nexus 并存时，顶层单值字段必须取默认那条。
func TestNexusStatusTopLevelFieldsFollowActiveIdentity(t *testing.T) {
	home := t.TempDir()
	first := newPairingServer(t, "node_one")
	second := newPairingServer(t, "node_two")
	for _, endpoint := range []string{first.URL, second.URL} {
		var output bytes.Buffer
		if err := run(t.Context(), []string{"nexus", "pair", "--endpoint", endpoint, "--code", "code", "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}

	payload := runNexusStatusJSON(t, home)
	if payload.Count != 2 || len(payload.Nexus) != 2 {
		t.Fatalf("payload = %#v", payload)
	}
	if payload.Endpoint != second.URL || payload.NodeID != "node_two" {
		t.Fatalf("top level fields must follow the active nexus: %#v", payload)
	}
	if !payload.Nexus[1].Active || payload.Nexus[0].Active {
		t.Fatalf("active marker = %#v", payload.Nexus)
	}

	// use 切默认后，顶层单值字段跟着走。
	var output bytes.Buffer
	if err := run(t.Context(), []string{"nexus", "use", "--id", payload.Nexus[0].ID, "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	after := runNexusStatusJSON(t, home)
	if after.Active != payload.Nexus[0].ID {
		t.Fatalf("active = %q, want %q", after.Active, payload.Nexus[0].ID)
	}
	if after.Endpoint != first.URL || after.NodeID != "node_one" {
		t.Fatalf("top level fields must follow the active nexus: %#v", after)
	}
	if !after.Nexus[0].Active || after.Nexus[1].Active {
		t.Fatalf("active marker = %#v", after.Nexus)
	}
}

// 解绑默认 nexus 后，剩下的第一条自动成为默认。
func TestNexusUnpairMigratesActiveIdentity(t *testing.T) {
	home := t.TempDir()
	first := newPairingServer(t, "node_one")
	second := newPairingServer(t, "node_two")
	for _, endpoint := range []string{first.URL, second.URL} {
		var output bytes.Buffer
		if err := run(t.Context(), []string{"nexus", "pair", "--endpoint", endpoint, "--code", "code", "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	payload := runNexusStatusJSON(t, home)

	var output bytes.Buffer
	if err := run(t.Context(), []string{"nexus", "unpair", "--id", payload.Active, "--json", "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var remaining nexusStatusPayload
	if err := json.Unmarshal(output.Bytes(), &remaining); err != nil {
		t.Fatalf("unpair json = %s: %v", output.String(), err)
	}
	if remaining.Count != 1 || len(remaining.Nexus) != 1 {
		t.Fatalf("remaining = %#v", remaining)
	}
	if remaining.Active != remaining.Nexus[0].ID || !remaining.Nexus[0].Active {
		t.Fatalf("active must migrate to the remaining identity: %#v", remaining)
	}
	if remaining.Endpoint != first.URL {
		t.Fatalf("remaining = %#v", remaining)
	}
}

// 按 endpoint 解绑同样可用。
func TestNexusUnpairAcceptsEndpoint(t *testing.T) {
	home := t.TempDir()
	server := newPairingServer(t, "node_one")
	var output bytes.Buffer
	if err := run(t.Context(), []string{"nexus", "pair", "--endpoint", server.URL, "--code", "code", "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := run(t.Context(), []string{"nexus", "unpair", "--endpoint", server.URL, "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	payload := runNexusStatusJSON(t, home)
	if payload.Paired || payload.Count != 0 || len(payload.Nexus) != 0 {
		t.Fatalf("payload = %#v", payload)
	}
	if payload.Endpoint != "" || payload.NodeID != "" {
		t.Fatalf("top level fields must be empty without an active nexus: %#v", payload)
	}
}

// 未配对时 status 的顶层字段留空，nexus 是空数组。
func TestNexusStatusWithoutPairingReportsEmptyList(t *testing.T) {
	home := t.TempDir()
	var output bytes.Buffer
	if err := run(t.Context(), []string{"nexus", "status", "--json", "--agentdock-home", home}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"nexus":[]`) {
		t.Fatalf("status json = %s", output.String())
	}
	payload := runNexusStatusJSON(t, home)
	if payload.Paired || payload.Count != 0 || payload.Active != "" {
		t.Fatalf("payload = %#v", payload)
	}
}

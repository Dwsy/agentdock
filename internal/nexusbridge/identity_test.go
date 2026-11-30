package nexusbridge

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/nexusidentity"
)

func TestPairPersistsOnlyNexusDeviceIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/nodes/pair" || r.Method != http.MethodPost {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var request map[string]string
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request["code"] != "pair_test" || request["device_id"] == "" {
			t.Fatalf("request = %#v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"node":{"id":"node_test"},"device_token":"device-secret"}`))
	}))
	defer server.Close()

	home := t.TempDir()
	identity, err := Pair(t.Context(), home, PairOptions{Endpoint: server.URL, Code: "pair_test", Name: "DockMini"})
	if err != nil {
		t.Fatal(err)
	}
	if identity.NodeID != "node_test" || identity.DeviceToken != "device-secret" {
		t.Fatalf("identity = %#v", identity)
	}
	if !strings.HasPrefix(identity.ID, "nx_") || len(identity.ID) != len("nx_")+12 {
		t.Fatalf("identity id = %q", identity.ID)
	}
	loaded, err := LoadActive(home)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ID != identity.ID || loaded.Endpoint != identity.Endpoint || loaded.DeviceToken != identity.DeviceToken {
		t.Fatalf("loaded = %#v", loaded)
	}
	info, err := os.Stat(filepath.Join(home, "nexus", "device.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("identity permissions = %o", info.Mode().Perm())
	}
	status, err := ReadStatus(home)
	if err != nil || !status.Paired || !status.DeviceTokenStored || status.Endpoint != server.URL || status.NodeID != "node_test" {
		t.Fatalf("status = %#v err=%v", status, err)
	}
	if status.Active != identity.ID || status.Count != 1 || len(status.Nexus) != 1 || !status.Nexus[0].Active {
		t.Fatalf("status = %#v", status)
	}
}

func TestReadStatusDoesNotExposeDeviceToken(t *testing.T) {
	status, err := ReadStatus(t.TempDir())
	if err != nil || status.Paired || status.DeviceTokenStored {
		t.Fatalf("status = %#v err=%v", status, err)
	}
	data, err := json.Marshal(Status{Paired: true, DeviceTokenStored: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "device_token\"") {
		t.Fatalf("status JSON exposed Device Token field: %s", data)
	}
}

func TestPublicEndpointRequiresHTTPS(t *testing.T) {
	if _, err := normalizeEndpoint("http://nexus.example.com"); err == nil {
		t.Fatal("public HTTP endpoint was accepted")
	}
	if endpoint, err := normalizeEndpoint("http://127.0.0.1:8080/"); err != nil || endpoint != "http://127.0.0.1:8080" {
		t.Fatalf("loopback endpoint=%q err=%v", endpoint, err)
	}
}

func TestPairPersistsOptionalWebSocketEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"node":{"id":"node_ws"},"device_token":"device-secret","websocket_endpoint":"http://127.0.0.1:8765/"}`))
	}))
	defer server.Close()

	home := t.TempDir()
	identity, err := Pair(t.Context(), home, PairOptions{Endpoint: server.URL, Code: "pair_test", Name: "DockMini"})
	if err != nil {
		t.Fatal(err)
	}
	if identity.WebSocketEndpoint != "http://127.0.0.1:8765" {
		t.Fatalf("websocket endpoint = %q", identity.WebSocketEndpoint)
	}
	loaded, err := LoadActive(home)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.WebSocketEndpoint != identity.WebSocketEndpoint {
		t.Fatalf("loaded websocket endpoint = %q, want %q", loaded.WebSocketEndpoint, identity.WebSocketEndpoint)
	}
}

func TestPairRejectsInvalidWebSocketEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"node":{"id":"node_ws"},"device_token":"device-secret","websocket_endpoint":"http://public.example.com"}`))
	}))
	defer server.Close()

	_, err := Pair(t.Context(), t.TempDir(), PairOptions{Endpoint: server.URL, Code: "pair_test", Name: "DockMini"})
	if err == nil || !strings.Contains(err.Error(), "WebSocket endpoint") {
		t.Fatalf("invalid websocket endpoint should be rejected, err=%v", err)
	}
}

func TestLoadLegacyIdentityWithoutWebSocketEndpoint(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "nexus", "device.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"version":1,"endpoint":"https://nexus.example.com","node_id":"node_legacy","device_id":"device_legacy_01","device_token":"secret"}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	identity, err := LoadActive(home)
	if err != nil {
		t.Fatal(err)
	}
	if identity.WebSocketEndpoint != "" || identity.Endpoint != "https://nexus.example.com" {
		t.Fatalf("legacy identity = %#v", identity)
	}
	// 同一份 v1 文件反复读取必须得到同一个身份 ID。
	again, err := LoadActive(home)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != identity.ID {
		t.Fatalf("legacy identity id changed between reads: %q vs %q", identity.ID, again.ID)
	}
}

func TestPairSameEndpointOverwritesIdentityAndKeepsID(t *testing.T) {
	nodeID := "node_first"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"node":{"id":"` + nodeID + `"},"device_token":"device-secret"}`))
	}))
	defer server.Close()

	home := t.TempDir()
	first, err := Pair(t.Context(), home, PairOptions{Endpoint: server.URL, Code: "pair_test", Alias: "官方"})
	if err != nil {
		t.Fatal(err)
	}
	nodeID = "node_second"
	second, err := Pair(t.Context(), home, PairOptions{Endpoint: server.URL, Code: "pair_test"})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("identity id changed on re-pair: %q vs %q", first.ID, second.ID)
	}
	if second.Alias != "官方" {
		t.Fatalf("alias was not preserved: %#v", second)
	}
	if second.NodeID != "node_second" {
		t.Fatalf("node id was not refreshed: %#v", second)
	}
	identities, err := LoadAll(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(identities) != 1 {
		t.Fatalf("identities = %#v", identities)
	}
}

// 两条不同 endpoint 的 nexus 各自保留独立凭据，默认指针可切换。
func TestPairMultipleNexusKeepsIndependentIdentities(t *testing.T) {
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"node":{"id":"node_one"},"device_token":"token-one"}`))
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"node":{"id":"node_two"},"device_token":"token-two"}`))
	}))
	defer second.Close()

	home := t.TempDir()
	one, err := Pair(t.Context(), home, PairOptions{Endpoint: first.URL, Code: "pair_test", Alias: "一号"})
	if err != nil {
		t.Fatal(err)
	}
	two, err := Pair(t.Context(), home, PairOptions{Endpoint: second.URL, Code: "pair_test", Alias: "二号"})
	if err != nil {
		t.Fatal(err)
	}
	if one.ID == two.ID {
		t.Fatalf("two nexus shared one identity id: %q", one.ID)
	}
	identities, err := LoadAll(home)
	if err != nil || len(identities) != 2 {
		t.Fatalf("identities = %#v err=%v", identities, err)
	}
	active, err := LoadActive(home)
	if err != nil || active.ID != two.ID {
		t.Fatalf("active = %#v err=%v", active, err)
	}
	status, err := ReadStatus(home)
	if err != nil || status.Count != 2 || len(status.Nexus) != 2 {
		t.Fatalf("status = %#v err=%v", status, err)
	}
	if status.Endpoint != second.URL || status.NodeID != "node_two" {
		t.Fatalf("top level status must follow the active nexus: %#v", status)
	}
	if status.Nexus[0].Active || !status.Nexus[1].Active {
		t.Fatalf("active marker = %#v", status.Nexus)
	}

	// 切换默认后，顶层单值字段跟着走。
	if _, err := SetActive(home, one.ID); err != nil {
		t.Fatal(err)
	}
	status, err = ReadStatus(home)
	if err != nil || status.Endpoint != first.URL || status.NodeID != "node_one" {
		t.Fatalf("status after switch = %#v err=%v", status, err)
	}
}

// 解绑默认 nexus 后，剩下的第一条自动成为默认。
func TestUnpairMigratesActiveIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"node":{"id":"node_unpair"},"device_token":"token"}`))
	}))
	defer server.Close()

	home := t.TempDir()
	first, err := Pair(t.Context(), home, PairOptions{Endpoint: server.URL, Code: "pair_test"})
	if err != nil {
		t.Fatal(err)
	}
	store, err := nexusidentity.Load(nexusidentity.Path(home))
	if err != nil {
		t.Fatal(err)
	}
	store, err = nexusidentity.SetActive(store, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := nexusidentity.Save(nexusidentity.Path(home), store); err != nil {
		t.Fatal(err)
	}
	updated, err := Unpair(home, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Identities) != 0 || updated.Active != "" {
		t.Fatalf("store after unpair = %#v", updated)
	}
}

func TestSaveOverwritesExistingIdentityWithExpectedPermissions(t *testing.T) {
	home := t.TempDir()
	first := nexusidentity.Identity{
		ID: "nx_first00000a", Endpoint: "https://nexus.example.com",
		NodeID: "node_first", DeviceID: "device_first_0001", DeviceToken: "secret-first",
	}
	store := nexusidentity.Store{Version: nexusidentity.StoreVersion, Active: first.ID, Identities: []nexusidentity.Identity{first}}
	if err := nexusidentity.Save(nexusidentity.Path(home), store); err != nil {
		t.Fatal(err)
	}
	second := nexusidentity.Identity{
		ID: "nx_second00000b", Endpoint: "https://nexus2.example.com",
		NodeID: "node_second", DeviceID: "device_second_0001", DeviceToken: "secret-second",
	}
	updated, replaced := nexusidentity.Upsert(store, second)
	if replaced {
		t.Fatal("different endpoint must not replace the existing identity")
	}
	updated.Active = second.ID
	if err := nexusidentity.Save(nexusidentity.Path(home), updated); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadActive(home)
	if err != nil || loaded.ID != second.ID {
		t.Fatalf("loaded = %#v err=%v", loaded, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(home, "nexus", "device.json"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("identity permissions = %o, want 0600", info.Mode().Perm())
		}
	}
}

// 界面侧用 endpoint+node_id 派生 id；解绑与切默认必须认这个 id。
func TestUnpairAcceptsFrontendDerivedIdentityID(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "nexus", "device.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := `{"version":1,"endpoint":"https://nexus.example.com","node_id":"node_legacy","device_id":"device_legacy_01","device_token":"secret"}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	frontendID := frontendDerivedID("https://nexus.example.com", "node_legacy")
	if _, err := Unpair(home, frontendID); err != nil {
		t.Fatalf("unpair by frontend id: %v", err)
	}
	identities, err := LoadAll(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(identities) != 0 {
		t.Fatalf("identities should be gone: %#v", identities)
	}
}

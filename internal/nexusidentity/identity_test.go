package nexusidentity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// v1 单条身份文件必须读成单元素列表，且身份 ID 稳定不变。
func TestLoadReadsLegacySingleIdentity(t *testing.T) {
	home := t.TempDir()
	path := Path(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := `{"version":1,"endpoint":"https://nexus.example.com","node_id":"node_legacy","device_id":"device_legacy_01","device_token":"secret"}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Identities) != 1 {
		t.Fatalf("identities = %#v", store.Identities)
	}
	identity := store.Identities[0]
	if identity.Endpoint != "https://nexus.example.com" || identity.NodeID != "node_legacy" {
		t.Fatalf("identity = %#v", identity)
	}
	if !strings.HasPrefix(identity.ID, IDPrefix) || len(identity.ID) != len(IDPrefix)+idHexLength {
		t.Fatalf("identity id = %q", identity.ID)
	}
	if store.Active != identity.ID {
		t.Fatalf("active = %q, want %q", store.Active, identity.ID)
	}
	if store.Version != StoreVersion {
		t.Fatalf("store version = %d", store.Version)
	}

	again, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if again.Identities[0].ID != identity.ID {
		t.Fatalf("legacy identity id changed: %q vs %q", identity.ID, again.Identities[0].ID)
	}
}

func TestLoadMissingFileReturnsNotExist(t *testing.T) {
	store, err := Load(Path(t.TempDir()))
	if !os.IsNotExist(err) {
		t.Fatalf("err = %v, want os.ErrNotExist", err)
	}
	if len(store.Identities) != 0 {
		t.Fatalf("store = %#v", store)
	}
}

func TestSaveWritesVersion2WithPrivatePermissions(t *testing.T) {
	home := t.TempDir()
	path := Path(home)
	identity := Identity{
		ID: "nx_7f3a2b9c1d4e", Alias: "官方",
		Endpoint: "https://mcp.nexusdock.co", WebSocketEndpoint: "wss://ws.nexusdock.co",
		NodeID: "node_1", DeviceID: "device_1", DeviceToken: "token_1",
		ServerEdition: EditionWorkers, ServerVersion: "", ProtocolVersion: "1", ContractVersion: "1",
	}
	store := Store{Version: StoreVersion, Active: identity.ID, Identities: []Identity{identity}}
	if err := Save(path, store); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["version"] != float64(2) || raw["active"] != identity.ID {
		t.Fatalf("file = %s", data)
	}
	identities, ok := raw["identities"].([]any)
	if !ok || len(identities) != 1 {
		t.Fatalf("identities = %#v", raw["identities"])
	}
	entry, ok := identities[0].(map[string]any)
	if !ok {
		t.Fatalf("identity = %#v", identities[0])
	}
	for _, key := range []string{"id", "alias", "endpoint", "websocket_endpoint", "node_id", "device_id", "device_token", "server_edition", "server_version", "protocol_version", "contract_version"} {
		if _, ok := entry[key]; !ok {
			t.Fatalf("identity entry missing %q: %#v", key, entry)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("permissions = %o, want 0600", info.Mode().Perm())
		}
	}
}

// 同一 endpoint 再次写入必须覆盖原条目：保留 ID 与别名，刷新凭据。
func TestUpsertReplacesIdentityWithSameEndpoint(t *testing.T) {
	store := Store{Version: StoreVersion}
	first := Identity{ID: "nx_000000000001", Alias: "官方", Endpoint: "https://a.example.com", NodeID: "node_a", DeviceID: "device_a", DeviceToken: "token_a"}
	store, replaced := Upsert(store, first)
	if replaced {
		t.Fatal("first upsert must not report a replacement")
	}
	second := Identity{ID: "nx_000000000002", Endpoint: "https://a.example.com", NodeID: "node_a2", DeviceID: "device_a2", DeviceToken: "token_a2"}
	updated, replaced := Upsert(store, second)
	if !replaced {
		t.Fatal("same endpoint must replace the existing identity")
	}
	if len(updated.Identities) != 1 {
		t.Fatalf("identities = %#v", updated.Identities)
	}
	entry := updated.Identities[0]
	if entry.ID != first.ID {
		t.Fatalf("id = %q, want %q", entry.ID, first.ID)
	}
	if entry.Alias != "官方" {
		t.Fatalf("alias = %q", entry.Alias)
	}
	if entry.NodeID != "node_a2" || entry.DeviceToken != "token_a2" {
		t.Fatalf("credentials were not refreshed: %#v", entry)
	}
}

func TestUpsertKeepsOriginalSliceUntouched(t *testing.T) {
	store := Store{Version: StoreVersion}
	store, _ = Upsert(store, Identity{ID: "nx_000000000001", Endpoint: "https://a.example.com", NodeID: "node_a", DeviceID: "device_a", DeviceToken: "token_a"})
	original := store.Identities[0]
	Upsert(store, Identity{ID: "nx_000000000002", Endpoint: "https://a.example.com", NodeID: "node_b", DeviceID: "device_b", DeviceToken: "token_b"})
	if store.Identities[0] != original {
		t.Fatalf("Upsert mutated the caller's store: %#v", store.Identities[0])
	}
}

// 解绑默认身份后，剩下的第一条自动成为默认；解绑非默认身份不动默认指针。
func TestRemoveMigratesActiveIdentity(t *testing.T) {
	store := Store{Version: StoreVersion, Active: "nx_1"}
	store, _ = Upsert(store, Identity{ID: "nx_1", Endpoint: "https://a.example.com", NodeID: "n1", DeviceID: "d1", DeviceToken: "t1"})
	store, _ = Upsert(store, Identity{ID: "nx_2", Endpoint: "https://b.example.com", NodeID: "n2", DeviceID: "d2", DeviceToken: "t2"})

	updated, ok := Remove(store, "nx_2")
	if !ok {
		t.Fatal("removing an existing identity must report success")
	}
	if updated.Active != "nx_1" {
		t.Fatalf("active = %q, want nx_1", updated.Active)
	}

	updated, ok = Remove(updated, "nx_1")
	if !ok {
		t.Fatal("removing the active identity must report success")
	}
	if len(updated.Identities) != 0 || updated.Active != "" {
		t.Fatalf("store = %#v", updated)
	}

	if _, ok := Remove(store, "nx_missing"); ok {
		t.Fatal("removing an unknown identity must report failure")
	}
}

func TestSetActiveRejectsUnknownIdentity(t *testing.T) {
	store := Store{Version: StoreVersion}
	store, _ = Upsert(store, Identity{ID: "nx_1", Endpoint: "https://a.example.com", NodeID: "n1", DeviceID: "d1", DeviceToken: "t1"})
	updated, err := SetActive(store, "nx_1")
	if err != nil || updated.Active != "nx_1" {
		t.Fatalf("store = %#v err=%v", updated, err)
	}
	if _, err := SetActive(store, "nx_missing"); err == nil {
		t.Fatal("unknown identity must be rejected")
	}
}

func TestFindHelpers(t *testing.T) {
	store := Store{Version: StoreVersion, Active: "nx_1"}
	store, _ = Upsert(store, Identity{ID: "nx_1", Endpoint: "https://a.example.com", NodeID: "n1", DeviceID: "d1", DeviceToken: "t1"})
	store, _ = Upsert(store, Identity{ID: "nx_2", Endpoint: "https://b.example.com", NodeID: "n2", DeviceID: "d2", DeviceToken: "t2"})

	if identity, ok := store.Find("nx_2"); !ok || identity.Endpoint != "https://b.example.com" {
		t.Fatalf("find = %#v ok=%v", identity, ok)
	}
	if _, ok := store.Find("nx_missing"); ok {
		t.Fatal("unknown id must not be found")
	}
	if identity, ok := store.FindByEndpoint("https://b.example.com"); !ok || identity.ID != "nx_2" {
		t.Fatalf("find by endpoint = %#v ok=%v", identity, ok)
	}
	if _, ok := store.FindByEndpoint("https://c.example.com"); ok {
		t.Fatal("unknown endpoint must not be found")
	}
	if identity, ok := store.ActiveIdentity(); !ok || identity.ID != "nx_1" {
		t.Fatalf("active identity = %#v ok=%v", identity, ok)
	}
}

func TestNewIDFormat(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 32; i++ {
		id, err := NewID()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(id, IDPrefix) || len(id) != len(IDPrefix)+idHexLength {
			t.Fatalf("id = %q", id)
		}
		if strings.ToLower(id) != id {
			t.Fatalf("id must be lowercase hex: %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestServerInfoNormalizeTrimsAndLimits(t *testing.T) {
	info := ServerInfo{Edition: "  workers ", Version: strings.Repeat("v", 100)}.Normalize()
	if info.Edition != "workers" {
		t.Fatalf("edition = %q", info.Edition)
	}
	if len(info.Version) != maxServerTokenBytes {
		t.Fatalf("version length = %d", len(info.Version))
	}
	if !info.IsWorkers() {
		t.Fatal("workers edition must be recognized")
	}
}

func TestActiveCredentialsFollowActiveIdentity(t *testing.T) {
	store := Store{Version: StoreVersion, Active: "nx_2"}
	store, _ = Upsert(store, Identity{ID: "nx_1", Endpoint: "https://a.example.com", NodeID: "n1", DeviceID: "d1", DeviceToken: "t1"})
	store, _ = Upsert(store, Identity{ID: "nx_2", Endpoint: "https://b.example.com", NodeID: "n2", DeviceID: "d2", DeviceToken: "t2"})

	credentials, ok := store.ActiveCredentials()
	if !ok {
		t.Fatal("active credentials must be found")
	}
	if credentials.Endpoint != "https://b.example.com" || credentials.NodeID != "n2" || credentials.DeviceToken != "t2" {
		t.Fatalf("credentials = %#v", credentials)
	}
	empty := Store{Version: StoreVersion}
	if _, ok := empty.ActiveCredentials(); ok {
		t.Fatal("store without active identity must not report credentials")
	}
}

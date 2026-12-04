package nexusstate

import "testing"

func TestRegistryTracksEachNexusIndependently(t *testing.T) {
	registry := NewRegistry()
	if registry.Connected() {
		t.Fatal("new registry should start disconnected")
	}

	registry.SetConnected("nx_1", "https://a.example.com", true)
	registry.SetConnected("nx_2", "https://b.example.com", false)
	if !registry.Connected() {
		t.Fatal("one connected nexus must make the registry connected")
	}

	entries := registry.Snapshot()
	if len(entries) != 2 {
		t.Fatalf("entries = %#v", entries)
	}
	// 输出按 ID 排序，保证界面与日志顺序稳定。
	if entries[0].ID != "nx_1" || entries[1].ID != "nx_2" {
		t.Fatalf("entries = %#v", entries)
	}
	if !entries[0].Connected || entries[1].Connected {
		t.Fatalf("entries = %#v", entries)
	}
	if entries[0].Endpoint != "https://a.example.com" {
		t.Fatalf("entry = %#v", entries[0])
	}
}

func TestRegistryDisconnectClearsServerInfo(t *testing.T) {
	registry := NewRegistry()
	registry.SetConnectedServer("nx_1", "https://a.example.com", "dev-a", ServerInfo{
		Edition:         "workers",
		Version:         "0.1.0-workers",
		ProtocolVersion: "2",
		ContractVersion: "0.9.0",
	})
	entries := registry.Snapshot()
	if len(entries) != 1 {
		t.Fatalf("entries = %#v", entries)
	}
	entry := entries[0]
	if !entry.Connected || entry.ServerEdition != "workers" || entry.ProtocolVersion != "2" || entry.ContractVersion != "0.9.0" {
		t.Fatalf("entry = %#v", entry)
	}
	if entry.ServerVersion != "0.1.0-workers" {
		t.Fatalf("entry = %#v", entry)
	}

	registry.SetConnected("nx_1", "https://a.example.com", false)
	entry = registry.Snapshot()[0]
	if entry.Connected {
		t.Fatalf("entry = %#v", entry)
	}
	if entry.ServerEdition != "" || entry.ContractVersion != "" {
		t.Fatalf("disconnect must clear server info: %#v", entry)
	}
	if registry.Connected() {
		t.Fatal("registry must be disconnected after the last nexus disconnects")
	}
}

func TestDefaultRegistryIsProcessSingleton(t *testing.T) {
	if DefaultRegistry() != DefaultRegistry() {
		t.Fatal("default registry must be a singleton")
	}
	DefaultRegistry().SetConnected("nx_singleton", "https://a.example.com", true)
	found := false
	for _, entry := range DefaultRegistry().Snapshot() {
		if entry.ID == "nx_singleton" {
			found = true
		}
	}
	if !found {
		t.Fatal("default registry must record the connection")
	}
	DefaultRegistry().SetConnected("nx_singleton", "https://a.example.com", false)
}

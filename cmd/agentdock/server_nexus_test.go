package main

import (
	"testing"

	"github.com/uvwt/agentdock/internal/nexusstate"
)

// TestNexusConnectionsMapsRegistrySnapshot 验证注册表快照被完整映射成桌面端的
// nexus_connections 明细：桌面端按 id 把连接状态映射回具体条目，字段不能丢。
func TestNexusConnectionsMapsRegistrySnapshot(t *testing.T) {
	registry := nexusstate.NewRegistry()
	registry.SetConnectedServer("nx_active000001", "https://a.example.com", nexusstate.ServerInfo{
		Edition:         "workers",
		Version:         "1.2.3",
		ProtocolVersion: "2",
		ContractVersion: "7",
	})
	registry.SetConnected("nx_second000002", "https://b.example.com", false)

	connections := nexusConnections(registry)
	if len(connections) != 2 {
		t.Fatalf("connections length = %d, want 2", len(connections))
	}
	// 注册表按 id 排序，输出顺序稳定。
	if connections[0].ID != "nx_active000001" || connections[1].ID != "nx_second000002" {
		t.Fatalf("unexpected connection ids: %#v", connections)
	}
	if !connections[0].Connected {
		t.Fatalf("first connection must be connected: %#v", connections[0])
	}
	if connections[0].Endpoint != "https://a.example.com" {
		t.Fatalf("first connection endpoint = %q", connections[0].Endpoint)
	}
	if connections[0].ServerEdition != "workers" || connections[0].ServerVersion != "1.2.3" {
		t.Fatalf("first connection server info = %#v", connections[0])
	}
	if connections[0].ProtocolVersion != "2" || connections[0].ContractVersion != "7" {
		t.Fatalf("first connection protocol info = %#v", connections[0])
	}
	if connections[1].Connected {
		t.Fatalf("second connection must be disconnected: %#v", connections[1])
	}
}

// TestNexusConnectionsHandlesEmptyRegistry 验证没有连接记录时返回空数组，
// 而不是 nil：桌面端按数组长度判断「后端尚未上报明细」。
func TestNexusConnectionsHandlesEmptyRegistry(t *testing.T) {
	connections := nexusConnections(nexusstate.NewRegistry())
	if connections == nil {
		t.Fatal("expected empty slice, got nil")
	}
	if len(connections) != 0 {
		t.Fatalf("expected no connections, got %#v", connections)
	}
	if got := nexusConnections(nil); got == nil || len(got) != 0 {
		t.Fatalf("nil registry must map to an empty slice, got %#v", got)
	}
}

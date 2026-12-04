package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	protocol "github.com/uvwt/agentdock-protocol"
	"github.com/uvwt/agentdock/internal/nexusidentity"
	"github.com/uvwt/agentdock/internal/nexusstate"
)

// TestNexusConnectionsMapsRegistrySnapshot 验证注册表快照被完整映射成桌面端的
// nexus_connections 明细：桌面端按 id 把连接状态映射回具体条目，字段不能丢。
func TestNexusConnectionsMapsRegistrySnapshot(t *testing.T) {
	registry := nexusstate.NewRegistry()
	registry.SetConnectedServer("nx_active000001", "https://a.example.com", "dev-a", nexusstate.ServerInfo{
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

func TestRunningServerConnectsAfterFirstPairing(t *testing.T) {
	home := t.TempDir()
	for key, value := range map[string]string{
		"AGENTDOCK_HOME": home, "AGENTDOCK_DEFAULT_DIR": home,
		"AGENTDOCK_RUNTIME_ROOT": "", "AGENTDOCK_ENV_FILE": "",
		"AGENTDOCK_NEXUS_ENDPOINT": "", "AGENTDOCK_NEXUS_TOKEN": "",
	} {
		t.Setenv(key, value)
	}
	logger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(logger) })

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	hellos := make(chan protocol.Message, 1)
	ack := make(chan struct{})
	upgrader := websocket.Upgrader{}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != protocol.ConnectPath || r.Header.Get("Authorization") != "Bearer paired-token" {
			http.Error(w, "unexpected connection request", http.StatusUnauthorized)
			return
		}
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer socket.Close()
		var hello protocol.Message
		if socket.ReadJSON(&hello) != nil {
			return
		}
		select {
		case hellos <- hello:
		case <-ctx.Done():
			return
		}
		select {
		case <-ack:
		case <-ctx.Done():
			return
		}
		ready := protocol.Message{Type: protocol.MessageNodeReady, ProtocolVersion: protocol.ConnectionProtocolVersion}
		if socket.WriteJSON(ready) != nil {
			return
		}
		for {
			if _, _, err := socket.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer peer.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_, port, err := net.SplitHostPort(addr)
	_ = listener.Close()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- runServer(ctx, []string{"--host", "127.0.0.1", "--port", port}, io.Discard) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(6 * time.Second):
			t.Error("test Core did not stop")
		}
	})

	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	wait := func(failure string, condition func() bool) {
		t.Helper()
		for !condition() {
			select {
			case <-ticker.C:
			case <-ctx.Done():
				t.Fatal(failure)
			}
		}
	}
	wait("test Core never became healthy", func() bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/healthz", nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		defer response.Body.Close()
		return response.StatusCode == http.StatusOK
	})
	identity := nexusidentity.Identity{
		ID: "nx_first_pair", Endpoint: peer.URL, NodeID: "paired-node", DeviceID: "paired-device", DeviceToken: "paired-token",
	}
	store, _ := nexusidentity.Upsert(nexusidentity.Store{}, identity)
	if err := nexusidentity.Save(nexusidentity.Path(home), store); err != nil {
		t.Fatal(err)
	}
	select {
	case hello := <-hellos:
		if hello.Type != protocol.MessageNodeHello || hello.Hello == nil || hello.Hello.DeviceID != identity.DeviceID {
			t.Fatalf("unexpected hello: %+v", hello)
		}
	case <-ctx.Done():
		t.Fatal("running Core never sent node.hello after pairing")
	}
	connected := func() bool {
		for _, entry := range nexusConnections(nexusstate.DefaultRegistry()) {
			if entry.ID == identity.ID && entry.Connected {
				return true
			}
		}
		return false
	}
	if connected() {
		t.Fatal("node marked connected before node.ready")
	}
	close(ack)
	wait("node.ready never made the paired identity connected", connected)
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

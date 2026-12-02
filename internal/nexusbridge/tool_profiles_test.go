package nexusbridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	protocol "github.com/uvwt/agentdock-protocol"
	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/mcp"
	"github.com/uvwt/agentdock/internal/nexusstate"
	"github.com/uvwt/agentdock/internal/publicartifacts"
)

func TestToolProfilesRefreshAtNexusHandshake(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{AgentDockHome: filepath.Join(root, "home"), AgentDockDefaultDir: root}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	rt, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	node := mcp.NewServer(rt, cfg)
	hellos := make(chan protocol.Message, 1)
	var upgrader websocket.Upgrader
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer socket.Close()
		_ = socket.SetReadDeadline(time.Now().Add(5 * time.Second))
		var msg protocol.Message
		if err := socket.ReadJSON(&msg); err != nil {
			t.Errorf("read hello: %v", err)
			return
		}
		if err := socket.WriteJSON(protocol.Message{Type: protocol.MessageNodeReady, ProtocolVersion: protocol.ConnectionProtocolVersion}); err != nil {
			t.Errorf("write ready: %v", err)
			return
		}
		hellos <- msg
	}))
	defer worker.Close()
	client := NewClient(Identity{ID: "tool-profile-test", Endpoint: worker.URL}, node, rt, publicartifacts.Store{}, nexusstate.NewRegistry())
	handshake := func() *protocol.Hello {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		client.connect(ctx, worker.URL)
		select {
		case msg := <-hellos:
			if msg.Type != protocol.MessageNodeHello || msg.Hello == nil {
				t.Fatalf("handshake message = %#v", msg)
			}
			return msg.Hello
		default:
			t.Fatal("no hello received")
			return nil
		}
	}
	initial := handshake()
	if !slices.Contains(initial.Capabilities, "bash") || initial.ToolContractHash != node.ToolContractHash() {
		t.Fatalf("initial capabilities = %v, hash = %s", initial.Capabilities, initial.ToolContractHash)
	}
	if _, err := rt.RuntimeToolProfiles(t.Context(), []byte(`{"action":"toggle","name":"bash","enabled":false}`), true); err != nil {
		t.Fatal(err)
	}
	updated := handshake()
	tools := make([]string, 0, len(updated.Tools))
	for _, tool := range updated.Tools {
		tools = append(tools, tool.Name)
	}
	if !slices.Equal(updated.Capabilities, tools) || !slices.Equal(tools, node.ToolNames()) || slices.Contains(tools, "bash") ||
		updated.ToolContractHash == initial.ToolContractHash || updated.ToolContractHash != node.ToolContractHash() {
		t.Fatalf("updated capabilities = %v, tools = %v, hash = %s", updated.Capabilities, tools, updated.ToolContractHash)
	}
}

package nexusbridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	protocol "github.com/uvwt/agentdock-protocol"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/mcp"
	"github.com/uvwt/agentdock/internal/nexusidentity"
	"github.com/uvwt/agentdock/internal/nexusstate"
	"github.com/uvwt/agentdock/internal/publicartifacts"
)

type storeTestPeer struct {
	url         string
	connections atomic.Int32
	hellos      chan string
	closed      chan string
}

func newStoreTestPeer(t *testing.T) *storeTestPeer {
	t.Helper()
	peer := &storeTestPeer{hellos: make(chan string, 10), closed: make(chan string, 10)}
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer.connections.Add(1)
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer socket.Close()
		token := r.Header.Get("Authorization")
		var hello protocol.Message
		if err := socket.ReadJSON(&hello); err != nil || hello.Type != protocol.MessageNodeHello {
			return
		}
		select {
		case peer.hellos <- token:
		case <-t.Context().Done():
			return
		}
		ready := protocol.Message{Type: protocol.MessageNodeReady, ProtocolVersion: protocol.ConnectionProtocolVersion}
		if socket.WriteJSON(ready) != nil {
			return
		}
		for {
			if _, _, err := socket.ReadMessage(); err != nil {
				select {
				case peer.closed <- token:
				case <-t.Context().Done():
				}
				return
			}
		}
	}))
	t.Cleanup(server.Close)
	peer.url = server.URL
	return peer
}

func TestRunStoreReconcilesMultipleIdentities(t *testing.T) {
	first, second := newStoreTestPeer(t), newStoreTestPeer(t)
	registry := nexusstate.NewRegistry()
	path := nexusidentity.Path(t.TempDir())
	a := Identity{ID: "nx_a", Endpoint: first.url, NodeID: "node-a", DeviceID: "device-a", DeviceToken: "token-a"}
	b := Identity{ID: "nx_b", Endpoint: second.url, NodeID: "node-b", DeviceID: "device-b", DeviceToken: "token-b"}
	store := nexusidentity.Store{Active: a.ID, Identities: []Identity{a}}
	save := func() {
		t.Helper()
		if err := nexusidentity.Save(path, store); err != nil {
			t.Fatal(err)
		}
	}
	save()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunStore(ctx, path, mcp.NewServer(nil, config.Config{}), nil, publicartifacts.Store{}, registry)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("bridge store did not stop")
		}
	})

	waitToken := func(events <-chan string, want string) {
		t.Helper()
		select {
		case got := <-events:
			if got != "Bearer "+want {
				t.Fatalf("connection authorization = %q, want Bearer %s", got, want)
			}
		case <-time.After(4 * storePollInterval):
			t.Fatalf("no connection event for %s", want)
		}
	}
	waitRegistry := func(ids ...string) {
		t.Helper()
		deadline := time.Now().Add(4 * storePollInterval)
		for {
			entries := registry.Snapshot()
			matches := len(entries) == len(ids)
			for i, entry := range entries {
				matches = matches && entry.ID == ids[i] && entry.Connected
			}
			if matches {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("registry = %+v, want connected identities %v", entries, ids)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	assertConnections := func(aCount, bCount int32) {
		t.Helper()
		if gotA, gotB := first.connections.Load(), second.connections.Load(); gotA != aCount || gotB != bCount {
			t.Fatalf("upgrade counts = (%d, %d), want (%d, %d)", gotA, gotB, aCount, bCount)
		}
	}

	waitToken(first.hellos, a.DeviceToken)
	waitRegistry(a.ID)
	store.Identities = append(store.Identities, b)
	save()
	waitToken(second.hellos, b.DeviceToken)
	waitRegistry(a.ID, b.ID)
	assertConnections(1, 1)

	store.Active = b.ID
	store.Identities[0].Alias = "renamed"
	save()
	time.Sleep(2 * storePollInterval)
	waitRegistry(a.ID, b.ID)
	assertConnections(1, 1)

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * storePollInterval)
	waitRegistry(a.ID, b.ID)
	assertConnections(1, 1)

	store.Identities[0].DeviceToken = "rotated-token-a"
	save()
	waitToken(first.closed, a.DeviceToken)
	waitToken(first.hellos, store.Identities[0].DeviceToken)
	waitRegistry(a.ID, b.ID)
	assertConnections(2, 1)

	store.Identities = []Identity{b}
	save()
	waitToken(first.closed, "rotated-token-a")
	waitRegistry(b.ID)
	assertConnections(2, 1)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	waitToken(second.closed, b.DeviceToken)
	waitRegistry()
}

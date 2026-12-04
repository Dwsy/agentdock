package nexusbridge

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/nexusidentity"
	"github.com/uvwt/agentdock/internal/nexusstate"
	"github.com/uvwt/agentdock/internal/publicartifacts"
	"github.com/uvwt/agentdock/internal/runtimeapi"
)

const storePollInterval = time.Second

type storeConnection struct {
	identity nexusidentity.Identity
	cancel   context.CancelFunc
	done     <-chan struct{}
}

// RunStore reconciles paired identities with live bridge clients until ctx is canceled.
// It waits for all clients to stop before returning.
func RunStore(ctx context.Context, path string, node NodeAPI, runtime runtimeapi.Runtime, artifacts publicartifacts.Store, registry *nexusstate.Registry) {
	if registry == nil {
		registry = nexusstate.DefaultRegistry()
	}
	connections := make(map[string]storeConnection)
	defer func() {
		for _, connection := range connections {
			<-connection.done
		}
	}()

	ticker := time.NewTicker(storePollInterval)
	defer ticker.Stop()
	var loadFailed bool
	for ctx.Err() == nil {
		store, err := nexusidentity.Load(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			loadFailed = false
			desired := make(map[string]nexusidentity.Identity, len(store.Identities))
			for _, identity := range store.Identities {
				// Match the registry's endpoint fallback for an identity without an ID.
				key := strings.TrimSpace(identity.ID)
				if key == "" {
					key = strings.TrimSpace(identity.Endpoint)
				}
				desired[key] = identity
			}
			for key, connection := range connections {
				select {
				case <-connection.done:
					delete(connections, key)
				default:
					identity, keep := desired[key]
					if !keep || !sameBridgeIdentity(connection.identity, identity) {
						connection.cancel()
					}
				}
			}
			for key, identity := range desired {
				// Keep the slot while the old client drains so its cleanup cannot
				// overwrite the replacement's registry state.
				if _, exists := connections[key]; exists || ctx.Err() != nil {
					continue
				}
				clientCtx, cancel := context.WithCancel(ctx)
				done := make(chan struct{})
				connections[key] = storeConnection{identity: identity, cancel: cancel, done: done}
				go func() {
					defer close(done)
					defer cancel()
					defer registry.Remove(identity.ID, identity.Endpoint)
					NewClient(identity, node, runtime, artifacts, registry).Run(clientCtx)
				}()
			}
		} else if !loadFailed {
			loadFailed = true
			slog.Warn("NexusDock device identity reload failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sameBridgeIdentity(a, b nexusidentity.Identity) bool {
	return a.Endpoint == b.Endpoint && a.WebSocketEndpoint == b.WebSocketEndpoint &&
		a.NodeID == b.NodeID && a.DeviceID == b.DeviceID && a.DeviceToken == b.DeviceToken
}

//go:build darwin

package desktopruntime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/uvwt/agentdock/internal/desktopcontrol"
)

func TestDispatchControlRequestIncludesNexusConnection(t *testing.T) {
	runtimeRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(runtimeRoot, "agentdock.env"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// 隔离真实 launchd，确保测试只验证本地控制状态的注入契约。
	t.Setenv("AGENTDOCK_LAUNCHCTL_BIN", "/usr/bin/false")
	SetNexusConnectionProvider(func() []NexusConnection {
		return []NexusConnection{
			{ID: "nx_7f3a2b9c1d4e", Endpoint: "https://mcp.nexusdock.co", Connected: true, ServerEdition: "workers"},
			{ID: "nx_112233445566", Endpoint: "https://nexus.example.com"},
		}
	})
	t.Cleanup(func() { SetNexusConnectionProvider(nil) })
	params, err := json.Marshal(controlActionParams{RuntimeRoot: runtimeRoot})
	if err != nil {
		t.Fatal(err)
	}

	result, err := DispatchControlRequest(
		context.Background(),
		desktopcontrol.Request{ID: "test", Method: "service.status", Params: params},
		ControlRuntimeStatus{NexusConnected: true},
	)
	if err != nil {
		t.Fatal(err)
	}
	status, ok := result.(ServiceStatus)
	if !ok {
		t.Fatalf("service.status returned %T, want ServiceStatus", result)
	}
	if !status.NexusConnected {
		t.Fatal("service.status did not include live Nexus connection state")
	}
	if len(status.NexusConnections) != 2 {
		t.Fatalf("service.status returned %d nexus connections, want 2", len(status.NexusConnections))
	}
	if status.NexusConnections[0].ID != "nx_7f3a2b9c1d4e" || !status.NexusConnections[0].Connected {
		t.Fatalf("unexpected first nexus connection: %#v", status.NexusConnections[0])
	}
	if status.NexusConnections[1].Connected {
		t.Fatal("second nexus connection must stay disconnected")
	}
}

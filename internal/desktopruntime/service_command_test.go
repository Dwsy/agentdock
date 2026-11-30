package desktopruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunServiceCommandRejectsUnknownAction(t *testing.T) {
	err := RunServiceCommand(context.Background(), []string{"unknown"}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "agentdock service") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestParseRuntimeRootUsesEnvironmentDefaultAndExplicitOverride(t *testing.T) {
	environmentRoot := t.TempDir()
	t.Setenv("AGENTDOCK_RUNTIME_ROOT", environmentRoot)

	got, err := parseRuntimeRoot("agentdock service status", nil, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if got != environmentRoot {
		t.Fatalf("runtime root = %q, want environment root %q", got, environmentRoot)
	}

	explicitRoot := t.TempDir()
	got, err = parseRuntimeRoot("agentdock service status", []string{"--runtime-root", explicitRoot}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if got != explicitRoot {
		t.Fatalf("runtime root = %q, want explicit root %q", got, explicitRoot)
	}
}

func TestRunServiceCommandHelpShowsOptionalRuntimeRoot(t *testing.T) {
	var stdout bytes.Buffer
	if err := RunServiceCommand(context.Background(), []string{"-h"}, &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if output := stdout.String(); !strings.Contains(output, "agentdock service <start|stop|restart> [--runtime-root <目录>]") ||
		!strings.Contains(output, "AGENTDOCK_RUNTIME_ROOT") {
		t.Fatalf("unexpected help output: %s", output)
	}
}

func TestRunServiceCommandValidatesAutostartArgumentsBeforePlatformAccess(t *testing.T) {
	t.Setenv("AGENTDOCK_RUNTIME_ROOT", t.TempDir())
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "component",
			args: []string{"autostart", "--component", "tunnel", "--enabled", "true"},
			want: "component",
		},
		{
			name: "enabled",
			args: []string{"autostart", "--component", "core", "--enabled", "yes"},
			want: "enabled",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := RunServiceCommand(context.Background(), test.args, &bytes.Buffer{}, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestRunServiceCommandTaskStartRequiresTaskName(t *testing.T) {
	err := RunServiceCommand(context.Background(), []string{"task-start"}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "--task-name") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestServiceStatusJSONIncludesNexusConnection(t *testing.T) {
	data, err := json.Marshal(ServiceStatus{NexusConnected: true})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["nexus_connected"] != true {
		t.Fatalf("nexus_connected = %#v, want true", decoded["nexus_connected"])
	}
}

func TestServiceStatusJSONIncludesNexusConnections(t *testing.T) {
	status := ServiceStatus{
		NexusConnected: true,
		NexusConnections: []NexusConnection{
			{
				ID:              "nx_7f3a2b9c1d4e",
				Endpoint:        "https://mcp.nexusdock.co",
				Connected:       true,
				ServerEdition:   "workers",
				ServerVersion:   "1.2.3",
				ProtocolVersion: "2",
				ContractVersion: "3",
			},
			{
				ID:       "nx_112233445566",
				Endpoint: "https://nexus.example.com",
			},
		},
	}
	data, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		NexusConnected   bool              `json:"nexus_connected"`
		NexusConnections []NexusConnection `json:"nexus_connections"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.NexusConnections) != 2 {
		t.Fatalf("nexus_connections length = %d, want 2", len(decoded.NexusConnections))
	}
	first := decoded.NexusConnections[0]
	if first.ID != "nx_7f3a2b9c1d4e" || !first.Connected || first.ServerEdition != "workers" {
		t.Fatalf("unexpected first nexus connection: %#v", first)
	}
	if decoded.NexusConnections[1].Connected {
		t.Fatal("second nexus connection must stay disconnected")
	}
}

func TestSnapshotNexusConnectionsUsesRegisteredProvider(t *testing.T) {
	SetNexusConnectionProvider(nil)
	t.Cleanup(func() { SetNexusConnectionProvider(nil) })

	if connections := snapshotNexusConnections(); len(connections) != 0 {
		t.Fatalf("default provider must report no connections, got %#v", connections)
	}

	SetNexusConnectionProvider(func() []NexusConnection {
		return []NexusConnection{{ID: "nx_7f3a2b9c1d4e", Endpoint: "https://mcp.nexusdock.co", Connected: true}}
	})
	connections := snapshotNexusConnections()
	if len(connections) != 1 || !connections[0].Connected {
		t.Fatalf("registered provider must be used, got %#v", connections)
	}
	if !anyNexusConnected(connections) {
		t.Fatal("anyNexusConnected must report the connected entry")
	}
}

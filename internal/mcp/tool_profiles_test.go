package mcp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/config"
)

func TestToolProfilesMCPLiveListsAndCalls(t *testing.T) {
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
	server := NewServer(rt, cfg)
	clientInput, serverOutput := io.Pipe()
	serverInput, clientOutput := io.Pipe()
	stdioDone := make(chan error, 1)
	go func() { stdioDone <- server.ServeStdio(serverInput, serverOutput) }()
	defer func() {
		_ = clientOutput.Close()
		_ = clientInput.Close()
		select {
		case err := <-stdioDone:
			if err != nil {
				t.Errorf("ServeStdio: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("ServeStdio did not stop")
		}
	}()
	httpServer := httptest.NewServer(server.HTTPHandler())
	defer httpServer.Close()
	ctx := t.Context()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "tool-profile-test", Version: "1"}, nil)
	stdio, err := client.Connect(ctx, &mcpsdk.IOTransport{Reader: clientInput, Writer: clientOutput}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stdio.Close()
	httpSession, err := client.Connect(ctx, &mcpsdk.StreamableClientTransport{Endpoint: httpServer.URL, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer httpSession.Close()

	verifyLists := func(want []string) {
		t.Helper()
		want = slices.Clone(want)
		slices.Sort(want)
		for _, session := range []*mcpsdk.ClientSession{stdio, httpSession} {
			result, err := session.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			names := make([]string, 0, len(result.Tools))
			for _, tool := range result.Tools {
				names = append(names, tool.Name)
			}
			if result.Tools == nil || result.NextCursor != "" || !slices.Equal(names, want) {
				t.Fatalf("tools/list = %v, cursor %q, want %v", result.Tools, result.NextCursor, want)
			}
		}
	}
	apply := func(body string) {
		t.Helper()
		if _, err := rt.RuntimeToolProfiles(ctx, []byte(body), true); err != nil {
			t.Fatal(err)
		}
	}
	baseline, _, baselineHash := server.ToolContract()
	verifyLists(baseline)
	apply(`{"action":"toggle","name":"bash","enabled":false}`)
	names, descriptors, hash := server.ToolContract()
	if slices.Contains(names, "bash") || len(names) != len(baseline)-1 || len(names) != len(descriptors) ||
		hash == baselineHash || hash != hashToolDescriptors(descriptors) || hash != server.ToolContractHash() {
		t.Fatalf("contract after toggle: names=%v, descriptors=%d, hash=%s", names, len(descriptors), hash)
	}
	for i, descriptor := range server.ToolDescriptors() {
		if descriptor["name"] != names[i] {
			t.Fatalf("descriptor %v mismatches name %s", descriptor["name"], names[i])
		}
	}
	verifyLists(names)
	for _, name := range []string{"bash", "exec_command"} {
		for _, session := range []*mcpsdk.ClientSession{stdio, httpSession} {
			result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: map[string]any{"cmd": "printf disabled"}})
			if err != nil || !result.IsError || !strings.Contains(fmt.Sprint(result.StructuredContent), "TOOL_DISABLED") {
				t.Fatalf("MCP call %s = %+v, %v", name, result, err)
			}
		}
		result, err := server.Invoke(ctx, name, map[string]any{"cmd": "printf disabled"})
		encoded, _ := json.Marshal(result)
		if err != nil || !strings.Contains(string(encoded), "TOOL_DISABLED") {
			t.Fatalf("Nexus invoke %s = %s, %v", name, encoded, err)
		}
	}
	for _, def := range app.ToolDefinitions() {
		apply(fmt.Sprintf(`{"action":"toggle","name":%q,"enabled":false}`, def.Name))
	}
	apply(`{"action":"save","name":"全关"}`)
	verifyLists(nil)
	names, descriptors, hash = server.ToolContract()
	if len(names) != 0 || len(descriptors) != 0 || hash != hashToolDescriptors([]map[string]any{}) {
		t.Fatalf("empty contract = %v, %v, %s", names, descriptors, hash)
	}
	apply(`{"action":"activate","name":"default"}`)
	verifyLists(baseline)
	if server.ToolContractHash() != baselineHash {
		t.Fatal("restoring default changed the original contract hash")
	}
	apply(`{"action":"activate","name":"全关"}`)
	verifyLists(nil)
}

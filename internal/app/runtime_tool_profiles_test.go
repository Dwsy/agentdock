package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/tool/coderun"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == coderun.HelperCommand {
		os.Exit(coderun.HelperMain())
	}
	os.Exit(m.Run())
}

func TestToolProfilesEnforceRuntimeCalls(t *testing.T) {
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	ctx := t.Context()
	initial, err := rt.RuntimeToolProfiles(ctx, nil, false)
	if err != nil || initial["active_profile"] != "default" {
		t.Fatalf("default = %v, %v", initial, err)
	}
	tools := initial["tools"].([]map[string]any)
	if len(tools) != len(ToolDefinitions()) {
		t.Fatalf("tools = %d, registry = %d", len(tools), len(ToolDefinitions()))
	}
	baseline := rt.ToolNames()
	for _, row := range tools {
		name := row["name"].(string)
		if row["enabled"] != true || row["available"] != slices.Contains(baseline, name) {
			t.Errorf("unexpected default selection: %v", row)
		}
	}
	if slices.Contains(rt.ToolNames(), "browser_snapshot") {
		t.Fatal("default profile exposed a config-unavailable tool")
	}

	applyToolProfile(t, rt, `{"action":"toggle","name":"bash","enabled":false}`, "")
	status := rt.RuntimeStatus()
	if slices.Contains(status["tools"].([]string), "bash") || status["tool_count"] != len(baseline)-1 {
		t.Fatalf("status did not reflect the toggle: %v", status)
	}
	for _, name := range []string{"bash", "exec_command"} {
		_, err := rt.Call(ctx, name, map[string]any{"cmd": "printf disabled"})
		assertProfileError(t, err, "TOOL_DISABLED")
		_, err = rt.Call(ctx, "run_code", map[string]any{"code": fmt.Sprintf(`return await tools[%q]({cmd: "printf disabled"});`, name)})
		assertProfileError(t, err, "CODE_EXECUTION_FAILED")
		if !strings.Contains(err.Error(), "TOOL_DISABLED") {
			t.Fatalf("run_code child %s returned %v", name, err)
		}
	}
	applyToolProfile(t, rt, `{"action":"toggle","name":"mcp_tool_call","enabled":false}`, "")
	_, err = rt.Call(ctx, "mcp_tool_call", map[string]any{"name": "missing:fake"})
	assertProfileError(t, err, "TOOL_DISABLED")
	applyToolProfile(t, rt, `{"action":"toggle","name":"run_code","enabled":false}`, "")
	_, err = rt.Call(ctx, "run_code", map[string]any{"code": "return 1;"})
	assertProfileError(t, err, "TOOL_DISABLED")
	applyToolProfile(t, rt, `{"action":"activate","name":"default"}`, "default")
	if _, err := rt.Call(ctx, "run_code", map[string]any{"code": "return 1;"}); err != nil {
		t.Fatalf("default did not restore run_code: %v", err)
	}
}

func TestToolProfilesAllowInFlightCallToFinish(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses POSIX shell syntax")
	}
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	started, release := filepath.Join(root, "started"), filepath.Join(root, "release")
	args := map[string]any{
		"cmd": `touch "$STARTED"; while [ ! -f "$RELEASE" ]; do sleep 0.02; done; printf completed`,
		"env": map[string]any{"STARTED": started, "RELEASE": release},
	}
	done := make(chan error, 1)
	go func() {
		result, err := rt.Call(ctx, "bash", args)
		if err == nil && result["stdout"] != "completed" {
			err = fmt.Errorf("unexpected command result: %v", result)
		}
		done <- err
	}()
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("command exited before the toggle: %v", err)
		case <-ctx.Done():
			t.Fatal("command did not start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	applyToolProfile(t, rt, `{"action":"toggle","name":"bash","enabled":false}`, "")
	_, err := rt.Call(ctx, "bash", map[string]any{"cmd": "printf disabled"})
	assertProfileError(t, err, "TOOL_DISABLED")
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("in-flight command did not finish")
	}
}

func TestToolProfilesPersistAcrossProcesses(t *testing.T) {
	const homeEnv = "AGENTDOCK_TEST_TOOL_PROFILE_REOPEN_HOME"
	if home := os.Getenv(homeEnv); home != "" {
		cfg := config.Config{AgentDockHome: home, AgentDockDefaultDir: filepath.Dir(home), TraceMode: config.TraceModeMemory}
		if err := cfg.Normalize(); err != nil {
			t.Fatal(err)
		}
		rt, err := NewRuntime(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer rt.Close()
		state, err := rt.RuntimeToolProfiles(t.Context(), nil, false)
		if err != nil || state["active_profile"] != "只读" || slices.Contains(rt.ToolNames(), "bash") {
			t.Fatalf("reopened profile = %v, %v", state, err)
		}
		return
	}

	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	applyToolProfile(t, rt, `{"action":"toggle","name":"bash","enabled":false}`, "")
	applyToolProfile(t, rt, `{"action":"save","name":"只读"}`, "只读")
	applyToolProfile(t, rt, `{"action":"toggle","name":"bash","enabled":false}`, "只读")
	applyToolProfile(t, rt, `{"action":"toggle","name":"bash","enabled":true}`, "")
	applyToolProfile(t, rt, `{"action":"save","name":"另一份"}`, "另一份")
	applyToolProfile(t, rt, `{"action":"activate","name":"只读"}`, "只读")
	if slices.Contains(rt.ToolNames(), "bash") {
		t.Fatal("editing active selection modified the saved snapshot")
	}
	state := applyToolProfile(t, rt, `{"action":"activate","name":"default"}`, "default")
	if !slices.Equal(state["profiles"].([]string), []string{"default", "另一份", "只读"}) || !slices.Contains(rt.ToolNames(), "bash") {
		t.Fatalf("default activation = %v", state)
	}
	applyToolProfile(t, rt, `{"action":"activate","name":"只读"}`, "只读")
	home := rt.Config().AgentDockHome
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), binary, "-test.run=^TestToolProfilesPersistAcrossProcesses$")
	command.Env = append(os.Environ(), homeEnv+"="+home)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("new process could not load the active profile: %v\n%s", err, out)
	}
}

func TestToolProfilesRejectInvalidRequestsAndState(t *testing.T) {
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	ctx := t.Context()
	applyToolProfile(t, rt, `{"action":"toggle","name":"bash","enabled":false}`, "")
	applyToolProfile(t, rt, `{"action":"save","name":"测试"}`, "测试")
	path := rt.toolProfiles.path
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ body, code string }{
		{`{"action":"toggle","name":"bash"}`, "TOOL_PROFILE_INVALID"},
		{`{"action":"toggle","name":"bash","enabled":null}`, "TOOL_PROFILE_INVALID"},
		{`{"action":"toggle","name":"bash","enabled":false,"enabled":true}`, "TOOL_PROFILE_INVALID"},
		{`{"action":"toggle","name":"exec_command","enabled":true}`, "TOOL_PROFILE_INVALID"},
		{`{"action":"toggle","name":"bash","enabled":true,"extra":0}`, "TOOL_PROFILE_INVALID"},
		{`{"action":"save","name":"default"}`, "TOOL_PROFILE_INVALID"},
		{`{"action":"save","name":"测试","replace":false}`, "TOOL_PROFILE_INVALID"},
		{`{"action":"save","name":"测试"}`, "TOOL_PROFILE_EXISTS"},
		{`{"action":"activate","name":"unknown"}`, "TOOL_PROFILE_NOT_FOUND"},
	} {
		t.Run(test.body, func(t *testing.T) {
			_, err := rt.RuntimeToolProfiles(ctx, []byte(test.body), true)
			assertProfileError(t, err, test.code)
			assertToolProfilesFile(t, path, before)
		})
	}
	applyToolProfile(t, rt, `{"action":"toggle","name":"bash","enabled":true}`, "")
	applyToolProfile(t, rt, `{"action":"save","name":"测试","replace":true}`, "测试")
	applyToolProfile(t, rt, `{"action":"toggle","name":"bash","enabled":false}`, "")
	corrupt := []byte(`{"active_profile":"default","selected":["unknown"],"profiles":{}}`)
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = rt.RuntimeToolProfiles(ctx, nil, false)
	assertProfileError(t, err, "TOOL_PROFILE_STATE_ERROR")
	_, err = rt.RuntimeToolProfiles(ctx, []byte(`{"action":"activate","name":"default"}`), true)
	assertProfileError(t, err, "TOOL_PROFILE_STATE_ERROR")
	assertToolProfilesFile(t, path, corrupt)
	_, err = rt.Call(ctx, "bash", map[string]any{"cmd": "printf disabled"})
	assertProfileError(t, err, "TOOL_DISABLED")
	if _, err := NewRuntime(rt.Config()); err == nil || !strings.Contains(err.Error(), "invalid tool profiles state") {
		t.Fatalf("runtime accepted corrupt state: %v", err)
	}
}

func TestToolProfilesSerializeSharedHomeUpdates(t *testing.T) {
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	other, err := NewRuntime(rt.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	updates := make(chan error, 2)
	for i, runtime := range []*Runtime{rt, other} {
		go func() {
			name := []string{"bash", "run_code"}[i]
			_, err := runtime.RuntimeToolProfiles(t.Context(), []byte(fmt.Sprintf(`{"action":"toggle","name":%q,"enabled":false}`, name)), true)
			updates <- err
		}()
	}
	for range 2 {
		if err := <-updates; err != nil {
			t.Fatal(err)
		}
	}
	for _, runtime := range []*Runtime{rt, other} {
		names := runtime.ToolNames()
		if slices.Contains(names, "bash") || slices.Contains(names, "run_code") {
			t.Fatalf("shared state lost an update: %v", names)
		}
	}
}

func applyToolProfile(t *testing.T, rt *Runtime, payload, active string) Result {
	t.Helper()
	state, err := rt.RuntimeToolProfiles(t.Context(), []byte(payload), true)
	if err != nil || state["ok"] != true || state["active_profile"] != active {
		t.Fatalf("%s = %v, %v", payload, state, err)
	}
	return state
}

func assertProfileError(t *testing.T, err error, code string) {
	t.Helper()
	var toolErr *ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != code {
		t.Fatalf("error = %v, want %s", err, code)
	}
}

func assertToolProfilesFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("profile file changed: %s, %v", got, err)
	}
}

// 工具改名后，磁盘上保存的旧档案里还留着旧名。若不迁移，校验失败会让 Core
// 启动即退出——用户升级后 AgentDock 直接起不来（list_dir → tree_dir 就是实例）。
func TestToolProfilesMigrateRenamedToolsOnLoad(t *testing.T) {
	rt := newTraceTestRuntime(t, config.TraceModeMemory)
	applyToolProfile(t, rt, `{"action":"toggle","name":"bash","enabled":false}`, "")
	applyToolProfile(t, rt, `{"action":"save","name":"测试"}`, "测试")

	// 把状态文件里的 list_dir 改回旧名，模拟「升级前保存的档案」。
	path := rt.toolProfiles.path
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.ReplaceAll(string(raw), "tree_dir", "list_dir")
	if legacy == string(raw) {
		t.Fatal("state file does not mention tree_dir; test fixture is stale")
	}
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	// 新 Runtime 必须能加载这份旧档案：旧名被迁移成新名，而不是报错。
	if _, err := NewRuntime(rt.Config()); err != nil {
		t.Fatalf("runtime rejected a profile with a renamed tool: %v", err)
	}
	if slices.Contains(rt.ToolNames(), "list_dir") {
		t.Fatal("the legacy tool name must be migrated away")
	}
	if !slices.Contains(rt.ToolNames(), "tree_dir") {
		t.Fatal("the renamed tool must stay enabled after migration")
	}

	// 迁移结果必须固化回文件：否则每次启动都依赖迁移表常驻，日后清理迁移表时
	// 老用户会再次起不来。
	rewritten, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rewritten), "list_dir") {
		t.Fatalf("the legacy name must be rewritten on disk, got %s", rewritten)
	}
	if !strings.Contains(string(rewritten), "tree_dir") {
		t.Fatalf("the new name must be persisted, got %s", rewritten)
	}
}

// 未登记的陌生工具名仍然报错（状态文件损坏时宁可拒绝启动）。
func TestToolProfilesStillRejectUnknownTools(t *testing.T) {
	if _, err := decodeToolSelection([]byte(`["not_a_real_tool"]`)); err == nil {
		t.Fatal("an unregistered tool name must be rejected")
	}
	if _, err := decodeToolSelection([]byte(`["list_dir"]`)); err != nil {
		t.Fatalf("a renamed tool must be migrated, not rejected: %v", err)
	}
}

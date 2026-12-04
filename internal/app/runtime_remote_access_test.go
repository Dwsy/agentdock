package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/nexusstate"
)

func remoteAccessTestRuntime(t *testing.T) *Runtime {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENTDOCK_HOME", filepath.Join(home, ".agentdock"))
	t.Setenv("AGENTDOCK_RUNTIME_ROOT", filepath.Join(home, "runtime-root"))
	cfg := config.Config{
		AgentDockDefaultDir: home,
		AgentDockHome:       filepath.Join(home, ".agentdock"),
		LogLevel:            "info",
		MCPAppsMode:         config.MCPAppsModeFull,
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatalf("Normalize config: %v", err)
	}
	runtime, err := NewRuntime(cfg)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	t.Cleanup(func() { runtime.Close() })
	return runtime
}

func TestRuntimeRemoteTokenUpdateValidatesAndPersists(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	envPath := filepath.Join(t.TempDir(), "agentdock.env")
	t.Setenv("AGENTDOCK_ENV_FILE", envPath)
	if err := os.WriteFile(envPath, []byte("AGENTDOCK_PORT=8765\n"), 0o600); err != nil {
		t.Fatalf("seed env file: %v", err)
	}

	cases := []struct {
		name  string
		token string
	}{
		{"empty", ""},
		{"too short", "short-token"},
		{"contains space", "validlength token value!"},
		{"contains control", "validlength\x00token"},
	}
	for _, tc := range cases {
		if _, err := runtime.RuntimeRemoteTokenUpdate(tc.token); err == nil {
			t.Fatalf("%s: expected validation error", tc.name)
		}
	}

	const token = "test-token-0123456789abcdef"
	result, err := runtime.RuntimeRemoteTokenUpdate(token)
	if err != nil {
		t.Fatalf("RuntimeRemoteTokenUpdate: %v", err)
	}
	if hint, _ := result["restart_hint"].(string); hint == "" {
		t.Fatalf("expected restart_hint in result: %#v", result)
	}
	raw, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read env file: %v", err)
	}
	// envstore.Marshal 会给值加引号，断言键与值分开匹配。
	if !strings.Contains(string(raw), "AGENTDOCK_AUTH_TOKEN=") || !strings.Contains(string(raw), token) {
		t.Fatalf("env file missing new token: %s", raw)
	}
	// 未知键必须保留：轮换 token 不能顺手抹掉其它配置。
	if !strings.Contains(string(raw), "AGENTDOCK_PORT=") {
		t.Fatalf("env file lost existing keys: %s", raw)
	}
}

func TestRuntimeRemoteAccessNeverEchoesSecrets(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	// 注入假的 nexus status 响应：验证映射链路，避免单测真的派生子进程
	// （os.Executable 在测试里是 test binary，会重新拉起整个测试套件）。
	const pairedEndpoint = "https://nexus.example.com"
	originalNexusStatus := execNexusStatusCommand
	execNexusStatusCommand = func(ctx context.Context, self, home string) ([]byte, error) {
		return []byte(`{"paired":true,"endpoint":"` + pairedEndpoint + `","node_id":"node-1","device_id":"dev-1","device_token_stored":true,"server_edition":"self-hosted","protocol_version":"2"}`), nil
	}
	t.Cleanup(func() { execNexusStatusCommand = originalNexusStatus })

	const token = "super-secret-token-value"
	cfg := runtime.cfg
	cfg.AuthToken = token
	runtime.cfg = cfg

	result := runtime.RuntimeRemoteAccess(t.Context())
	if ok, _ := result["ok"].(bool); !ok {
		t.Fatalf("expected ok status: %#v", result)
	}
	if configured, _ := result["auth_token_configured"].(bool); !configured {
		t.Fatal("expected auth_token_configured=true")
	}
	// 密钥值绝不进响应：全量序列化里不允许出现 token 原文。
	assertResultOmits(t, result, token)
	nexus, _ := result["nexus"].(map[string]any)
	if nexus == nil {
		t.Fatalf("expected nexus map: %#v", result)
	}
	if endpoint, _ := nexus["endpoint"].(string); endpoint != pairedEndpoint {
		t.Fatalf("expected injected endpoint in nexus map: %#v", nexus)
	}
	if _, hasTunnel := result["tunnel"]; !hasTunnel {
		t.Fatalf("expected tunnel entry (nil or map): %#v", result)
	}
}

func TestRuntimeTunnelConfigureValidatesInput(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)

	if _, err := runtime.RuntimeTunnelConfigure(t.Context(), "invalid", "", ""); err == nil {
		t.Fatal("expected mode validation error")
	}
	if _, err := runtime.RuntimeTunnelConfigure(t.Context(), "named", "https://example.com", ""); err == nil {
		t.Fatal("expected named mode to require tunnel token")
	}
}

func TestRuntimeNexusPairValidatesInput(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	if _, err := runtime.RuntimeNexusPair(t.Context(), "", "code123", "", ""); err == nil {
		t.Fatal("expected endpoint validation error")
	}
	if _, err := runtime.RuntimeNexusPair(t.Context(), "https://nexus.example.com", "", "", ""); err == nil {
		t.Fatal("expected pairing code validation error")
	}
}

func assertResultOmits(t *testing.T, value any, secret string) {
	t.Helper()
	switch typed := value.(type) {
	case map[string]any:
		for _, v := range typed {
			assertResultOmits(t, v, secret)
		}
	case []any:
		for _, v := range typed {
			assertResultOmits(t, v, secret)
		}
	case string:
		if strings.Contains(typed, secret) {
			t.Fatalf("result echoes secret value")
		}
	}
}

// nexusStatusJSONFixture 是两条已配对 nexus 的 CLI 状态输出。
// connected 恒为 false：CLI 子进程看不到 Core 进程的连接注册表。
const nexusStatusJSONFixture = `{
  "version": 2,
  "active": "nx_active000001",
  "count": 2,
  "paired": true,
  "nexus": [
    {"id":"nx_active000001","alias":"官方","endpoint":"https://a.example.com","node_id":"node-a","device_id":"dev-a","device_token_stored":true,"server_edition":"workers","server_version":"1.2.3","protocol_version":"2","contract_version":"7","is_workers":true,"active":true,"connected":false},
    {"id":"nx_second000002","alias":"内网","endpoint":"https://b.example.com","node_id":"node-b","device_id":"dev-b","device_token_stored":true,"server_edition":"self-hosted","server_version":"0.9.1","protocol_version":"1","contract_version":"5","is_workers":false,"active":false,"connected":false}
  ],
  "endpoint": "https://a.example.com",
  "node_id": "node-a",
  "device_id": "dev-a",
  "device_token_stored": true,
  "server_edition": "workers",
  "server_version": "1.2.3",
  "protocol_version": "2",
  "contract_version": "7",
  "is_workers": true
}`

// TestRuntimeRemoteAccessReturnsNexusListFromRegistry 验证 nexus_list 给出全部
// 已配对的 nexus，且每条的 connected 来自 Core 进程的 nexusstate 注册表
// （CLI 输出里的 connected 恒为 false）。
func TestRuntimeRemoteAccessReturnsNexusListFromRegistry(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	originalNexusStatus := execNexusStatusCommand
	execNexusStatusCommand = func(ctx context.Context, self, home string) ([]byte, error) {
		return []byte(nexusStatusJSONFixture), nil
	}
	t.Cleanup(func() { execNexusStatusCommand = originalNexusStatus })

	// 只把第二条标记为已连接：注册表是进程级单例，用例结束必须复位。
	registry := nexusstate.DefaultRegistry()
	registry.SetConnectedServer("nx_second000002", "https://b.example.com", "dev-b", nexusstate.ServerInfo{})
	t.Cleanup(func() { registry.Remove("nx_second000002", "https://b.example.com") })

	result := runtime.RuntimeRemoteAccess(t.Context())
	list, ok := result["nexus_list"].([]map[string]any)
	if !ok {
		t.Fatalf("expected nexus_list array: %#v", result["nexus_list"])
	}
	if len(list) != 2 {
		t.Fatalf("nexus_list length = %d, want 2: %#v", len(list), list)
	}
	if id, _ := list[0]["id"].(string); id != "nx_active000001" {
		t.Fatalf("first nexus id = %q", id)
	}
	if alias, _ := list[0]["alias"].(string); alias != "官方" {
		t.Fatalf("first nexus alias = %q", alias)
	}
	if active, _ := list[0]["active"].(bool); !active {
		t.Fatalf("first nexus must be the active one: %#v", list[0])
	}
	if connected, _ := list[0]["connected"].(bool); connected {
		t.Fatalf("first nexus must not be connected: %#v", list[0])
	}
	if connected, _ := list[1]["connected"].(bool); !connected {
		t.Fatalf("second nexus must be connected via the registry: %#v", list[1])
	}
	if edition, _ := list[1]["server_edition"].(string); edition != "self-hosted" {
		t.Fatalf("second nexus server_edition = %q", edition)
	}

	// 顶层 nexus 仍是默认那条的单对象（向后兼容），并带上默认条目的 id。
	nexus, _ := result["nexus"].(map[string]any)
	if nexus == nil {
		t.Fatalf("expected nexus map: %#v", result)
	}
	if endpoint, _ := nexus["endpoint"].(string); endpoint != "https://a.example.com" {
		t.Fatalf("expected active endpoint in nexus map: %#v", nexus)
	}
	if id, _ := nexus["id"].(string); id != "nx_active000001" {
		t.Fatalf("expected active id in nexus map: %#v", nexus)
	}
	if connected, _ := nexus["connected"].(bool); connected {
		t.Fatalf("active nexus must not be connected: %#v", nexus)
	}

	registry.SetConnectedServer("nx_second000002", "https://b.example.com", "old-device", nexusstate.ServerInfo{})
	list = runtime.RuntimeRemoteAccess(t.Context())["nexus_list"].([]map[string]any)
	if list[1]["connected"] != false {
		t.Fatalf("re-paired device inherited its old connection: %#v", list[1])
	}
}

// TestRuntimeRemoteAccessNexusListEmptyWhenStatusFails 验证状态读取失败时
// nexus_list 仍是空数组，界面不会出现 undefined。
func TestRuntimeRemoteAccessNexusListEmptyWhenStatusFails(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	originalNexusStatus := execNexusStatusCommand
	execNexusStatusCommand = func(ctx context.Context, self, home string) ([]byte, error) {
		return nil, errors.New("读取 Nexus 状态失败: boom")
	}
	t.Cleanup(func() { execNexusStatusCommand = originalNexusStatus })

	result := runtime.RuntimeRemoteAccess(t.Context())
	list, ok := result["nexus_list"].([]map[string]any)
	if !ok || len(list) != 0 {
		t.Fatalf("expected empty nexus_list, got %#v", result["nexus_list"])
	}
	nexus, _ := result["nexus"].(map[string]any)
	if message, _ := nexus["error"].(string); message == "" {
		t.Fatalf("expected error message in nexus map: %#v", nexus)
	}
}

// TestRuntimeNexusPairReturnsIdentityAndList 验证配对后回传新条目的 id/alias
// 与完整的 nexus 列表。
func TestRuntimeNexusPairReturnsIdentityAndList(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	originalNexusCommand := execNexusCommand
	var captured []string
	execNexusCommand = func(ctx context.Context, self string, args ...string) ([]byte, error) {
		captured = append(captured, args...)
		return []byte(`{"paired":true,"id":"nx_new00000001","alias":"内网","endpoint":"https://b.example.com","node_id":"node-b","device_id":"dev-b"}`), nil
	}
	t.Cleanup(func() { execNexusCommand = originalNexusCommand })
	originalNexusStatus := execNexusStatusCommand
	execNexusStatusCommand = func(ctx context.Context, self, home string) ([]byte, error) {
		return []byte(nexusStatusJSONFixture), nil
	}
	t.Cleanup(func() { execNexusStatusCommand = originalNexusStatus })

	result, err := runtime.RuntimeNexusPair(t.Context(), "https://b.example.com", "code123", "我的设备", "内网")
	if err != nil {
		t.Fatalf("RuntimeNexusPair: %v", err)
	}
	if id, _ := result["id"].(string); id != "nx_new00000001" {
		t.Fatalf("pair id = %#v", result["id"])
	}
	if alias, _ := result["alias"].(string); alias != "内网" {
		t.Fatalf("pair alias = %#v", result["alias"])
	}
	if list, ok := result["nexus_list"].([]map[string]any); !ok || len(list) != 2 {
		t.Fatalf("pair nexus_list = %#v", result["nexus_list"])
	}
	if active, _ := result["active"].(string); active != "nx_active000001" {
		t.Fatalf("pair active = %#v", result["active"])
	}
	if result["endpoint"] != "https://b.example.com" || result["node_id"] != "node-b" {
		t.Fatalf("pair must return the newly paired node: %#v", result)
	}
	if _, ok := result["restart_hint"]; ok || !slices.Contains(captured, "--no-restart") {
		t.Fatal("pairing through the running Core must not request a restart")
	}
	joined := strings.Join(captured, " ")
	if !strings.Contains(joined, "--alias 内网") || !strings.Contains(joined, "--name 我的设备") {
		t.Fatalf("pair command args = %v", captured)
	}
}

// TestRuntimeNexusIdentityCommandsUseCLI 验证解绑与切换默认都走 CLI 子进程，
// 并回传最新的列表与默认项。
func TestRuntimeNexusIdentityCommandsUseCLI(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	originalNexusCommand := execNexusCommand
	var captured [][]string
	execNexusCommand = func(ctx context.Context, self string, args ...string) ([]byte, error) {
		captured = append(captured, args)
		return []byte(`{"version":2,"active":"nx_second000002","count":2,"paired":true,"nexus":[{"id":"nx_active000001","alias":"官方","endpoint":"https://a.example.com","active":false},{"id":"nx_second000002","alias":"内网","endpoint":"https://b.example.com","active":true}]}`), nil
	}
	t.Cleanup(func() { execNexusCommand = originalNexusCommand })

	unpairResult, err := runtime.RuntimeNexusUnpair(t.Context(), "nx_active000001")
	if err != nil {
		t.Fatalf("RuntimeNexusUnpair: %v", err)
	}
	if active, _ := unpairResult["active"].(string); active != "nx_second000002" {
		t.Fatalf("unpair active = %#v", unpairResult["active"])
	}
	if list, ok := unpairResult["nexus_list"].([]map[string]any); !ok || len(list) != 2 {
		t.Fatalf("unpair nexus_list = %#v", unpairResult["nexus_list"])
	}
	if len(captured) != 1 || !strings.Contains(strings.Join(captured[0], " "), "unpair --id nx_active000001") {
		t.Fatalf("unpair command args = %#v", captured)
	}

	useResult, err := runtime.RuntimeNexusSetActive(t.Context(), "nx_second000002")
	if err != nil {
		t.Fatalf("RuntimeNexusSetActive: %v", err)
	}
	if active, _ := useResult["active"].(string); active != "nx_second000002" {
		t.Fatalf("use active = %#v", useResult["active"])
	}
	if len(captured) != 2 || !strings.Contains(strings.Join(captured[1], " "), "use --id nx_second000002") {
		t.Fatalf("use command args = %#v", captured)
	}
}

// TestRuntimeNexusIdentityCommandsRejectEmptyID 验证 id 为空时直接失败，
// 不去派生子进程。
func TestRuntimeNexusIdentityCommandsRejectEmptyID(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	originalNexusCommand := execNexusCommand
	execNexusCommand = func(ctx context.Context, self string, args ...string) ([]byte, error) {
		t.Fatalf("must not spawn CLI for empty id: %v", args)
		return nil, nil
	}
	t.Cleanup(func() { execNexusCommand = originalNexusCommand })

	if _, err := runtime.RuntimeNexusUnpair(t.Context(), "   "); err == nil {
		t.Fatal("expected unpair to reject empty id")
	}
	if _, err := runtime.RuntimeNexusSetActive(t.Context(), ""); err == nil {
		t.Fatal("expected use to reject empty id")
	}
}

// TestRuntimeNexusIdentityCommandsReportCLIError 验证 id 不存在时把 CLI 的
// 失败原因带回给调用方。
func TestRuntimeNexusIdentityCommandsReportCLIError(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	originalNexusCommand := execNexusCommand
	execNexusCommand = func(ctx context.Context, self string, args ...string) ([]byte, error) {
		return nil, errors.New("未找到要解绑的 NexusDock 身份 nx_missing")
	}
	t.Cleanup(func() { execNexusCommand = originalNexusCommand })

	if _, err := runtime.RuntimeNexusUnpair(t.Context(), "nx_missing"); err == nil {
		t.Fatal("expected unpair to report the CLI failure")
	} else if !strings.Contains(err.Error(), "nx_missing") {
		t.Fatalf("unpair error lost the CLI detail: %v", err)
	}
	if _, err := runtime.RuntimeNexusSetActive(t.Context(), "nx_missing"); err == nil {
		t.Fatal("expected use to report the CLI failure")
	}
}

package app

import (
	"path/filepath"
	"testing"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/manualllm"
)

// newPrivacyRuntime 构造一个开着手动推理与隐私脱敏的 runtime，状态目录落在临时
// HOME 下，避免碰到真实配置。
func newPrivacyRuntime(t *testing.T) *Runtime {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENTDOCK_HOME", filepath.Join(home, ".agentdock"))
	// 控制台开关的初始值来自 settings.json；尚未写入时落在环境变量上。
	t.Setenv("AGENTDOCK_MANUAL_LLM_ENABLED", "true")
	t.Setenv("AGENTDOCK_MANUAL_LLM_PRIVACY_ENABLED", "true")

	cfg := config.Config{
		AgentDockDefaultDir:      home,
		AgentDockHome:            filepath.Join(home, ".agentdock"),
		LogLevel:                 "info",
		MCPAppsMode:              config.MCPAppsModeFull,
		ManualLLMEnabled:         true,
		ManualLLMPrivacyEnabled:  true,
		ManualLLMPrivacyModelDir: filepath.Join(home, "model"),
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	rt, err := NewRuntime(cfg)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	if rt.ManualLLM() == nil {
		t.Fatal("expected a manual LLM broker")
	}
	return rt
}

// TestRuntimePrivacyStatusAndSettings 覆盖控制台总览与局部更新：更新只改提到的
// 字段，其余保留，并且落盘后重新读取仍是新值。
func TestRuntimePrivacyStatusAndSettings(t *testing.T) {
	rt := newPrivacyRuntime(t)
	ctx := t.Context()

	status := rt.RuntimePrivacy(ctx)
	if status["ok"] != true || status["available"] != true {
		t.Fatalf("unexpected status: %#v", status)
	}
	if enabled, _ := status["enabled"].(bool); !enabled {
		t.Fatalf("expected the environment switch to seed enabled=true: %#v", status)
	}
	before, ok := status["settings"].(manualllm.PrivacySettingsView)
	if !ok {
		t.Fatalf("unexpected settings shape: %T", status["settings"])
	}
	if _, present := status["model"]; !present {
		t.Fatal("status must report the model status")
	}

	threshold := 0.91
	modelDir := filepath.Join(t.TempDir(), "guard")
	updated, err := rt.RuntimePrivacyUpdate(ctx, PrivacyUpdateRequest{
		Threshold:    &threshold,
		IgnoreTerms:  &[]string{"acme.internal", "ACME.internal"},
		ServerOptOut: &map[string]bool{"local-llm": true},
		ModelDir:     &modelDir,
		Kinds:        map[string]bool{"URL": true},
	})
	if err != nil {
		t.Fatalf("RuntimePrivacyUpdate: %v", err)
	}
	if updated["ok"] != true || updated["action"] != "update" {
		t.Fatalf("unexpected update result: %#v", updated)
	}
	after, _ := updated["settings"].(manualllm.PrivacySettingsView)
	if after.Threshold != threshold || after.ModelDir != modelDir {
		t.Fatalf("threshold/model dir not applied: %#v", after)
	}
	// 去重后只剩一条，判重不分大小写。
	if len(after.IgnoreTerms) != 1 || after.IgnoreTerms[0] != "acme.internal" {
		t.Fatalf("ignore terms not sanitized: %#v", after.IgnoreTerms)
	}
	if !after.ServerOptOut["local-llm"] {
		t.Fatalf("server opt-out not applied: %#v", after.ServerOptOut)
	}
	if !after.KindMap["URL"] {
		t.Fatalf("kind toggle not applied: %#v", after.KindMap)
	}

	// enabled 未出现在更新里，必须保持原值。
	if enabled, _ := updated["enabled"].(bool); !enabled {
		t.Fatalf("partial update must not clear enabled: %#v", updated)
	}

	// 重新读取确认已落盘。
	reloaded := rt.RuntimePrivacy(ctx)
	reloadedSettings, _ := reloaded["settings"].(manualllm.PrivacySettingsView)
	if reloadedSettings.Threshold != threshold || reloadedSettings.ModelDir != modelDir {
		t.Fatalf("settings were not persisted: %#v", reloadedSettings)
	}
	if reloadedSettings.Threshold == before.Threshold && before.Threshold != threshold {
		t.Fatal("threshold was not persisted")
	}

	// 关掉开关只需要一个字段。
	off := false
	disabled, err := rt.RuntimePrivacyUpdate(ctx, PrivacyUpdateRequest{Enabled: &off})
	if err != nil {
		t.Fatalf("disable: %v", err)
	}
	if enabled, _ := disabled["enabled"].(bool); enabled {
		t.Fatalf("expected enabled=false: %#v", disabled)
	}
	if disabledSettings, _ := disabled["settings"].(manualllm.PrivacySettingsView); disabledSettings.Threshold != threshold {
		t.Fatal("disabling must not reset other settings")
	}
}

// TestRuntimePrivacyUpdateRejectsInvalid 断言校验失败不落盘：非法阈值、相对模型
// 目录、未知种类和超长服务器名都必须报错，磁盘上的设置保持原样。
func TestRuntimePrivacyUpdateRejectsInvalid(t *testing.T) {
	rt := newPrivacyRuntime(t)
	ctx := t.Context()
	beforeView := rt.RuntimePrivacy(ctx)
	before, _ := beforeView["settings"].(manualllm.PrivacySettingsView)

	belowFloor := 0.2
	relativeDir := "model"
	for name, request := range map[string]PrivacyUpdateRequest{
		"threshold below floor": {Threshold: &belowFloor},
		"threshold above one":   {Threshold: ptrFloat(1.5)},
		"relative model dir":    {ModelDir: &relativeDir},
		"unknown kind":          {Kinds: map[string]bool{"NOT_A_KIND": true}},
		"server name too long":  {ServerOptOut: &map[string]bool{string(make([]byte, 65)): true}},
	} {
		if _, err := rt.RuntimePrivacyUpdate(ctx, request); err == nil {
			t.Fatalf("%s: expected a validation error", name)
		}
	}
	afterView := rt.RuntimePrivacy(ctx)
	after, _ := afterView["settings"].(manualllm.PrivacySettingsView)
	if after.Threshold != before.Threshold || after.ModelDir != before.ModelDir {
		t.Fatalf("a rejected update must not persist: before %#v after %#v", before, after)
	}
}

// TestRuntimePrivacyRotateRecordsAndPreview 覆盖轮换、记录台账与还原预览。遮罩
// 预览依赖本地模型，这里只断言不依赖模型的路径；模型相关路径在 manualllm 的
// console 测试里用夹具检测器覆盖。
func TestRuntimePrivacyRotateRecordsAndPreview(t *testing.T) {
	rt := newPrivacyRuntime(t)
	ctx := t.Context()

	// 空目录下还没有记录。
	records, err := rt.RuntimePrivacyRecords(0)
	if err != nil {
		t.Fatalf("records: %v", err)
	}
	if count, _ := records["count"].(int); count != 0 {
		t.Fatalf("expected an empty ledger: %#v", records)
	}

	// 还原预览不写任何东西，没有占位符时原文照回。
	restored, err := rt.RuntimePrivacyPreview(ctx, "unmask", "no placeholders here", false)
	if err != nil {
		t.Fatalf("preview unmask: %v", err)
	}
	if restored["restored"] != 0 || restored["text"] != "no placeholders here" {
		t.Fatalf("unexpected unmask preview: %#v", restored)
	}
	if _, err := rt.RuntimePrivacyPreview(ctx, "inspect", "x", false); err == nil {
		t.Fatal("expected an error for an unknown preview action")
	}

	// 轮换：拿到新的当前密钥，密钥环仍在，且只保留一个有上限的环。
	before := rt.RuntimePrivacy(ctx)
	beforeKeyring, _ := before["keyring"].(*manualllm.PrivacyKeyringStatus)
	if beforeKeyring == nil {
		t.Fatalf("expected keyring status before rotation: %#v", before)
	}
	if beforeKeyring.CurrentID == "" {
		t.Fatalf("expected a keyring before rotation: %#v", before)
	}
	rotated, err := rt.RuntimePrivacyRotate(ctx)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if rotated["action"] != "rotate" {
		t.Fatalf("unexpected rotate result: %#v", rotated)
	}
	afterKeyring, _ := rotated["keyring"].(*manualllm.PrivacyKeyringStatus)
	if afterKeyring == nil {
		t.Fatalf("expected keyring status after rotation: %#v", rotated)
	}
	if afterKeyring.CurrentID == "" || afterKeyring.CurrentID == beforeKeyring.CurrentID {
		t.Fatalf("rotation must mint a new current key: %q -> %q", beforeKeyring.CurrentID, afterKeyring.CurrentID)
	}
	if afterKeyring.Retained < 2 || afterKeyring.Retained > afterKeyring.MaxKeys {
		t.Fatalf("rotation must keep the retired key within bounds: %+v", afterKeyring)
	}
	retired := 0
	for _, key := range afterKeyring.Keys {
		if key.RetiredAt != nil {
			retired++
		}
	}
	if retired != afterKeyring.Retained-1 {
		t.Fatalf("exactly one key must remain live: %+v", afterKeyring.Keys)
	}

	if cleared, err := rt.RuntimePrivacyClearRecords(); err != nil || cleared["cleared"] != true {
		t.Fatalf("clear records: %#v %v", cleared, err)
	}
}

// TestRuntimePrivacyAvailableWithBridgeSeedOff 断言隐私引擎随桥接构造：环境变量
// 只给 settings.json 的初始开关，关着它不该让控制台 unavailable。
func TestRuntimePrivacyAvailableWithBridgeSeedOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENTDOCK_HOME", filepath.Join(home, ".agentdock"))
	t.Setenv("AGENTDOCK_MANUAL_LLM_ENABLED", "true")
	t.Setenv("AGENTDOCK_MANUAL_LLM_PRIVACY_ENABLED", "false")

	cfg := config.Config{
		AgentDockDefaultDir: home,
		AgentDockHome:       filepath.Join(home, ".agentdock"),
		LogLevel:            "info",
		MCPAppsMode:         config.MCPAppsModeFull,
		ManualLLMEnabled:    true,
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	ctx := t.Context()
	status := rt.RuntimePrivacy(ctx)
	if status["ok"] != true || status["available"] != true {
		t.Fatalf("bridge on but privacy reported unavailable: %#v", status)
	}
	if enabled, _ := status["enabled"].(bool); enabled {
		t.Fatalf("privacy seed off must leave the console switch off: %#v", status)
	}
	broker := rt.ManualLLM()
	if broker == nil || broker.PrivacyConsole() == nil {
		t.Fatal("expected a privacy console whenever the manual LLM bridge is on")
	}

	// 控制台自己开一次：设置落盘后下一次总览仍是 available，且开关才打开。
	on := true
	if _, err := rt.RuntimePrivacyUpdate(ctx, PrivacyUpdateRequest{Enabled: &on}); err != nil {
		t.Fatalf("enable via console: %v", err)
	}
	status = rt.RuntimePrivacy(ctx)
	if status["available"] != true {
		t.Fatalf("console enable must keep privacy available: %#v", status)
	}
	if enabled, _ := status["enabled"].(bool); !enabled {
		t.Fatalf("console enable must turn the switch on: %#v", status)
	}
}

// TestRuntimePrivacyUnavailableWithoutManualLLM 断言手动推理未启用时控制台拿到
// available=false 的只读总览，写操作明确报错。
func TestRuntimePrivacyUnavailableWithoutManualLLM(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENTDOCK_HOME", filepath.Join(home, ".agentdock"))
	t.Setenv("AGENTDOCK_MANUAL_LLM_ENABLED", "false")
	t.Setenv("AGENTDOCK_MANUAL_LLM_PRIVACY_ENABLED", "false")

	cfg := config.Config{
		AgentDockDefaultDir: home,
		AgentDockHome:       filepath.Join(home, ".agentdock"),
		LogLevel:            "info",
		MCPAppsMode:         config.MCPAppsModeFull,
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	status := rt.RuntimePrivacy(t.Context())
	if status["available"] != false || status["ok"] != true {
		t.Fatalf("expected a read-only available=false status: %#v", status)
	}
	if _, err := rt.RuntimePrivacyUpdate(t.Context(), PrivacyUpdateRequest{}); err == nil {
		t.Fatal("expected an error when privacy is unavailable")
	}
	if _, err := rt.RuntimePrivacyRotate(t.Context()); err == nil {
		t.Fatal("expected an error when privacy is unavailable")
	}
	if _, err := rt.RuntimePrivacyRecords(10); err == nil {
		t.Fatal("expected an error when privacy is unavailable")
	}
	if _, err := rt.RuntimePrivacyClearRecords(); err == nil {
		t.Fatal("expected an error when privacy is unavailable")
	}
	if _, err := rt.RuntimePrivacyPreview(t.Context(), "mask", "x", false); err == nil {
		t.Fatal("expected an error when privacy is unavailable")
	}
}

// TestRuntimePrivacyProtectorWiring 断言运行时把保护器挂到了 MCP 管理器上。
func TestRuntimePrivacyProtectorWiring(t *testing.T) {
	rt := newPrivacyRuntime(t)
	if rt.mcpClients == nil {
		t.Fatal("expected the MCP manager to be retained on the runtime")
	}
	broker := rt.ManualLLM()
	if broker == nil || broker.PrivacyProtector() == nil {
		t.Fatal("expected a protector on the privacy-enabled broker")
	}
	// 隐私控制台也必须可达，否则保护器开关无从调整。
	if broker.PrivacyConsole() == nil {
		t.Fatal("expected a privacy console on the privacy-enabled broker")
	}

	// 关掉手动推理后 broker 被释放，控制台随之不可用。
	if _, err := rt.RuntimeManualLLMToggle(false, false); err != nil {
		t.Fatalf("toggle off: %v", err)
	}
	if rt.ManualLLM() != nil {
		t.Fatal("expected the broker to be released")
	}
	if rt.RuntimePrivacy(t.Context())["available"] != false {
		t.Fatal("privacy console must become unavailable with the broker")
	}
}

func ptrFloat(value float64) *float64 { return &value }

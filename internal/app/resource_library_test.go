package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeNexusDeviceFile 把凭据文件写到默认的 AgentDock 数据目录下。
func writeNexusDeviceFile(t *testing.T, runtime *Runtime, content string) {
	t.Helper()
	path := filepath.Join(runtime.cfg.AgentDockHome, "nexus", "device.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create nexus dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write nexus device file: %v", err)
	}
}

// TestResourceIdentityReadsV1CredentialFile 验证旧版 v1 单条身份文件仍能取到
// endpoint 与 device token：资源库依赖单地址身份，不能因为文件格式升级而失效。
func TestResourceIdentityReadsV1CredentialFile(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	writeNexusDeviceFile(t, runtime, `{
  "version": 1,
  "endpoint": "https://legacy.example.com",
  "node_id": "node-legacy",
  "device_id": "device-legacy",
  "device_token": "token-legacy"
}`)

	identity, err := runtime.resourceIdentity()
	if err != nil {
		t.Fatalf("resourceIdentity: %v", err)
	}
	if identity.Endpoint != "https://legacy.example.com" {
		t.Fatalf("endpoint = %q", identity.Endpoint)
	}
	if identity.NodeID != "node-legacy" {
		t.Fatalf("node id = %q", identity.NodeID)
	}
	if identity.DeviceToken != "token-legacy" {
		t.Fatalf("device token = %q", identity.DeviceToken)
	}
}

// TestResourceIdentityReadsActiveIdentityFromV2File 验证 v2 多身份文件里
// 资源库只取默认那条：切换默认后资源库跟着走。
func TestResourceIdentityReadsActiveIdentityFromV2File(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	writeNexusDeviceFile(t, runtime, `{
  "version": 2,
  "active": "nx_second000002",
  "identities": [
    {"id":"nx_active000001","alias":"官方","endpoint":"https://a.example.com","node_id":"node-a","device_id":"device-a","device_token":"token-a"},
    {"id":"nx_second000002","alias":"内网","endpoint":"https://b.example.com","node_id":"node-b","device_id":"device-b","device_token":"token-b"}
  ]
}`)

	identity, err := runtime.resourceIdentity()
	if err != nil {
		t.Fatalf("resourceIdentity: %v", err)
	}
	if identity.Endpoint != "https://b.example.com" {
		t.Fatalf("expected active endpoint, got %q", identity.Endpoint)
	}
	if identity.NodeID != "node-b" {
		t.Fatalf("expected active node id, got %q", identity.NodeID)
	}
	if identity.DeviceToken != "token-b" {
		t.Fatalf("expected active device token, got %q", identity.DeviceToken)
	}
}

// TestResourceIdentityRejectsMissingAndSymlinkedFiles 保留原有安全约束：
// 凭据文件必须是普通文件，不能是符号链接。
func TestResourceIdentityRejectsMissingAndSymlinkedFiles(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	if _, err := runtime.resourceIdentity(); err == nil {
		t.Fatal("expected missing credential file to fail")
	}

	// 真身放在别的文件名上，device.json 指向它的符号链接。
	nexusDir := filepath.Join(runtime.cfg.AgentDockHome, "nexus")
	if err := os.MkdirAll(nexusDir, 0o700); err != nil {
		t.Fatalf("create nexus dir: %v", err)
	}
	realPath := filepath.Join(nexusDir, "device-real.json")
	if err := os.WriteFile(realPath, []byte(`{"version":1,"endpoint":"https://legacy.example.com","node_id":"node","device_id":"device","device_token":"token"}`), 0o600); err != nil {
		t.Fatalf("write nexus device file: %v", err)
	}
	if err := os.Symlink(realPath, filepath.Join(nexusDir, "device.json")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	if _, err := runtime.resourceIdentity(); err == nil {
		t.Fatal("expected symlinked credential file to fail")
	} else if !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestResourceIdentityRejectsInvalidCredentialFile 验证没有可用默认身份时
// 按「未配对」失败关闭。
func TestResourceIdentityRejectsInvalidCredentialFile(t *testing.T) {
	runtime := remoteAccessTestRuntime(t)
	writeNexusDeviceFile(t, runtime, `{"version":2,"identities":[]}`)

	if _, err := runtime.resourceIdentity(); err == nil {
		t.Fatal("expected empty credential store to fail")
	} else if !strings.Contains(err.Error(), "Nexus device identity is invalid") {
		t.Fatalf("unexpected error: %v", err)
	}
}

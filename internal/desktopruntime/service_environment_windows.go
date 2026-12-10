//go:build windows

package desktopruntime

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	agentconfig "github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/envstore"
	"golang.org/x/sys/windows"
)

var managedCoreEnvironment = []string{
	"AGENTDOCK_AUTH_TOKEN",
	"AGENTDOCK_HOST",
	"AGENTDOCK_PORT",
	"AGENTDOCK_LOG_LEVEL",
	"AGENTDOCK_MCP_APPS_MODE",
	"AGENTDOCK_MCP_APPS_ENABLED", // 仅用于清除旧服务环境；新版桌面只写 mode。
	// 仅用于清除旧服务环境，核心不再读取这两个配置。
	"AGENTDOCK_NEXUS_ENDPOINT",
	"AGENTDOCK_NEXUS_TOKEN",
	"AGENTDOCK_SERVER_URL",
	"AGENTDOCK_OAUTH_ENABLED",
	"AGENTDOCK_OAUTH_PASSWORD",
	"AGENTDOCK_OAUTH_TOKEN_SECRET",
	"AGENTDOCK_OAUTH_ACCESS_TOKEN_TTL",
	"AGENTDOCK_MANUAL_LLM_ENABLED",
	"AGENTDOCK_MANUAL_LLM_PRIVACY_ENABLED",
	"AGENTDOCK_MANUAL_LLM_PRIVACY_HELPER",
	"AGENTDOCK_MANUAL_LLM_PRIVACY_MODEL",
	"AGENTDOCK_MANUAL_LLM_PREVIEW_BYTES",
	"AGENTDOCK_MANUAL_LLM_SLICE_BYTES",
	"AGENTDOCK_MANUAL_LLM_MAX_SLICE_BYTES",
	"AGENTDOCK_MANUAL_LLM_WAIT_MS",
	"AGENTDOCK_MANUAL_LLM_MAX_WAIT_MS",
	"AGENTDOCK_MANUAL_LLM_MAX_PENDING",
	"AGENTDOCK_MANUAL_LLM_CACHE_MAX_RESPONSES",
	"AGENTDOCK_MANUAL_LLM_CACHE_TTL_SEC",
	"AGENTDOCK_MANUAL_LLM_KEEPALIVE_MS",
	"AGENTDOCK_MANUAL_LLM_CACHE_MAX_IMAGE_MB",
	"AGENTDOCK_TRACE_MODE",
	"AGENTDOCK_TRACE_RETENTION_DAYS",
	"AGENTDOCK_USAGE_COUNT_MODE",
	"AGENTDOCK_NETWORK_CAPTURE_ENABLED",
	"AGENTDOCK_NETWORK_CAPTURE_MAX",
}

type controlPanelSettings struct {
	Port                int                     `json:"port"`
	LogLevel            string                  `json:"log_level"`
	OAuthAccessTokenTTL string                  `json:"oauth_access_token_ttl,omitempty"`
	MCPAppsMode         agentconfig.MCPAppsMode `json:"mcp_apps_mode,omitempty"`
}

func platformPrepareCoreEnvironment(runtimeRoot string) error {
	manifest, root, err := loadDesktopManifest(runtimeRoot)
	if err != nil {
		return err
	}
	settings, err := loadControlPanelSettings(root, manifest.Port)
	if err != nil {
		return err
	}
	inheritedOAuthAccessTokenTTL := strings.TrimSpace(os.Getenv("AGENTDOCK_OAUTH_ACCESS_TOKEN_TTL"))

	for _, name := range managedCoreEnvironment {
		if err := os.Unsetenv(name); err != nil {
			return fmt.Errorf("清理 %s 失败: %w", name, err)
		}
	}
	// Device Token 已由 ~/.agentdock/nexus/device.json 唯一管理；旧 DPAPI Token 不再读取并立即清除。
	legacyNexusTokenPath := filepath.Join(root, "nexus-token.dpapi")
	if err := os.Remove(legacyNexusTokenPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除已废弃的 Nexus Token 失败: %w", err)
	}
	authToken, err := readOrCreateProtectedText(filepath.Join(root, "auth-token.dpapi"), "agentdock.startup.v1", 32, "Bearer Token")
	if err != nil {
		return err
	}

	managed := map[string]string{
		"AGENTDOCK_RUNTIME_ROOT":  root,
		"AGENTDOCK_AUTH_TOKEN":    authToken,
		"AGENTDOCK_HOST":          "127.0.0.1",
		"AGENTDOCK_PORT":          strconv.Itoa(settings.Port),
		"AGENTDOCK_LOG_LEVEL":     settings.LogLevel,
		"AGENTDOCK_MCP_APPS_MODE": string(settings.MCPAppsMode),
	}
	if path := strings.TrimSpace(manifest.AgentDockHome); path != "" {
		managed["AGENTDOCK_HOME"] = filepath.Clean(path)
	}
	if path := strings.TrimSpace(manifest.AgentDockDefaultDir); path != "" {
		managed["AGENTDOCK_DEFAULT_DIR"] = filepath.Clean(path)
	}
	serverURL, err := readTrimmedText(filepath.Join(root, "server-url.txt"))
	if err != nil {
		return err
	}
	if serverURL != "" {
		serverURL, err = normalizeHTTPSOrigin(serverURL)
		if err != nil {
			return err
		}
		if err := writeRuntimeText(filepath.Join(root, "server-url.txt"), serverURL); err != nil {
			return err
		}
		oauthPassword, passwordErr := readOrCreateProtectedText(filepath.Join(root, "oauth-password.dpapi"), "agentdock.oauth.password.v1", 12, "OAuth 密码")
		if passwordErr != nil {
			return passwordErr
		}
		oauthSecret, secretErr := readOrCreateProtectedText(filepath.Join(root, "oauth-token-secret.dpapi"), "agentdock.oauth.secret.v1", 32, "OAuth 签名密钥")
		if secretErr != nil {
			return secretErr
		}
		managed["AGENTDOCK_SERVER_URL"] = serverURL
		managed["AGENTDOCK_OAUTH_ENABLED"] = "true"
		managed["AGENTDOCK_OAUTH_PASSWORD"] = oauthPassword
		managed["AGENTDOCK_OAUTH_TOKEN_SECRET"] = oauthSecret
	}
	oauthAccessTokenTTL := effectiveOAuthAccessTokenTTL(settings.OAuthAccessTokenTTL, inheritedOAuthAccessTokenTTL)
	if oauthAccessTokenTTL != "" {
		managed["AGENTDOCK_OAUTH_ACCESS_TOKEN_TTL"] = oauthAccessTokenTTL
	}

	// 合并 Web 控制台与 API 持久写入 agentdock.env 的配置（如手动推理参数、追踪与抓包），
	// 控制面板与 DPAPI 凭据仍保持权威覆盖。
	if envValues, envErr := envstore.ParseFile(filepath.Join(root, "agentdock.env")); envErr == nil {
		for key, value := range envValues {
			if _, controlled := managed[key]; !controlled {
				managed[key] = value
			}
		}
	} else if !errors.Is(envErr, os.ErrNotExist) {
		return fmt.Errorf("读取 agentdock.env 失败: %w", envErr)
	}

	for name, value := range managed {
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("设置 %s 失败: %w", name, err)
		}
	}
	return nil
}

func loadControlPanelSettings(runtimeRoot string, fallbackPort int) (controlPanelSettings, error) {
	settings := controlPanelSettings{Port: fallbackPort, LogLevel: "info", MCPAppsMode: agentconfig.MCPAppsModeFull}
	data, err := os.ReadFile(filepath.Join(runtimeRoot, "control-panel-settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return controlPanelSettings{}, fmt.Errorf("读取控制面板设置失败: %w", err)
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return controlPanelSettings{}, fmt.Errorf("解析控制面板设置失败: %w", err)
	}
	// 旧 bool 只在读取边界迁移一次；新版 settings 只保存 mcp_apps_mode。
	var legacyMCPApps struct {
		Mode    string `json:"mcp_apps_mode"`
		Enabled *bool  `json:"mcp_apps_enabled"`
	}
	if err := json.Unmarshal(data, &legacyMCPApps); err != nil {
		return controlPanelSettings{}, fmt.Errorf("解析旧聊天卡片设置失败: %w", err)
	}
	if strings.TrimSpace(legacyMCPApps.Mode) == "" && legacyMCPApps.Enabled != nil && !*legacyMCPApps.Enabled {
		settings.MCPAppsMode = agentconfig.MCPAppsModeOff
	}
	mode, err := agentconfig.ParseMCPAppsMode(string(settings.MCPAppsMode))
	if err != nil {
		return controlPanelSettings{}, fmt.Errorf("聊天卡片模式无效: %w", err)
	}
	settings.MCPAppsMode = mode
	if settings.Port < 1 || settings.Port > 65535 {
		return controlPanelSettings{}, fmt.Errorf("控制面板端口超出范围: %d", settings.Port)
	}
	settings.LogLevel = strings.ToLower(strings.TrimSpace(settings.LogLevel))
	if settings.LogLevel == "" {
		settings.LogLevel = "info"
	}
	if settings.LogLevel != "debug" && settings.LogLevel != "info" && settings.LogLevel != "warn" && settings.LogLevel != "error" {
		return controlPanelSettings{}, fmt.Errorf("不支持的日志级别: %s", settings.LogLevel)
	}
	settings.OAuthAccessTokenTTL = strings.TrimSpace(settings.OAuthAccessTokenTTL)
	if settings.OAuthAccessTokenTTL != "" {
		if err := agentconfig.ValidateOAuthAccessTokenTTL(settings.OAuthAccessTokenTTL); err != nil {
			return controlPanelSettings{}, fmt.Errorf("OAuth Access Token 有效期无效: %w", err)
		}
	}
	return settings, nil
}

func effectiveOAuthAccessTokenTTL(configured, inherited string) string {
	if configured = strings.TrimSpace(configured); configured != "" {
		return configured
	}
	return strings.TrimSpace(inherited)
}

func readProtectedText(path, entropy string) (string, error) {
	encoded, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	ciphertext, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		return "", fmt.Errorf("解析 DPAPI 数据失败: %w", err)
	}
	if len(ciphertext) == 0 {
		return "", errors.New("DPAPI 数据为空")
	}
	entropyBytes := []byte(entropy)
	input := windows.DataBlob{Size: uint32(len(ciphertext)), Data: &ciphertext[0]}
	optionalEntropy := windows.DataBlob{Size: uint32(len(entropyBytes)), Data: &entropyBytes[0]}
	var output windows.DataBlob
	if err := windows.CryptUnprotectData(&input, nil, &optionalEntropy, 0, nil, 0, &output); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(output.Data))))
	plain := unsafe.Slice(output.Data, int(output.Size))
	return string(append([]byte(nil), plain...)), nil
}

func readTrimmedText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	return strings.TrimSpace(string(data)), nil
}

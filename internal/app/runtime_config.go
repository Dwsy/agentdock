package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/desktopruntime"
	"github.com/uvwt/agentdock/internal/envstore"
	"github.com/uvwt/agentdock/internal/fs/atomicfile"
	"github.com/uvwt/agentdock/internal/manualllm"
	"github.com/uvwt/agentdock/internal/rtk"
)

// manualLLMModelsConfigKey 的值在运行期会被归一化（逗号切分、去空格、去空项），
// env 文件里保留的却是用户原文，两者比较前要先归一化。
const manualLLMModelsConfigKey = "AGENTDOCK_MANUAL_LLM_MODELS"

// 配置 API 只暴露这份白名单里的键：token、OAuth 密钥、设备身份等敏感项
// 既不回显也不允许从这里改，避免把凭据带进 Web 控制台。
var editableConfigKeys = []string{
	"AGENTDOCK_HOST",
	"AGENTDOCK_PORT",
	"AGENTDOCK_LOG_LEVEL",
	"AGENTDOCK_SHELL",
	"AGENTDOCK_RTK_ENABLED",
	"AGENTDOCK_RTK_READ_ENABLED",
	"AGENTDOCK_RTK_READ_LEVEL",
	"AGENTDOCK_MCP_APPS_MODE",
	"AGENTDOCK_MANUAL_LLM_ENABLED",
	"AGENTDOCK_MANUAL_LLM_MODELS",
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
	"AGENTDOCK_USAGE_COUNT_MODE",
	"AGENTDOCK_TRACE_MODE",
	"AGENTDOCK_TRACE_RETENTION_DAYS",
	"AGENTDOCK_TRACE_ARCHIVE_DAYS",
	"AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED",
	"AGENTDOCK_NETWORK_CAPTURE_ENABLED",
	"AGENTDOCK_NETWORK_CAPTURE_MAX",
	"AGENTDOCK_READ_MAX_LINES",
	"AGENTDOCK_READ_MAX_BYTES",
	"AGENTDOCK_TASK_ID_REQUIRED",
	"AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS",
}

func init() {
	// 启动期一次性校验白名单，防止手滑把敏感 key 加进来。
	for _, key := range editableConfigKeys {
		upper := strings.ToUpper(key)
		if strings.Contains(upper, "TOKEN") || strings.Contains(upper, "SECRET") || strings.Contains(upper, "PASSWORD") {
			panic("editableConfigKeys contains sensitive key: " + key)
		}
	}
}

var errConfigUnsupported = errors.New("配置管理需要桌面运行目录（AGENTDOCK_RUNTIME_ROOT）")

// hotReloadConfigKeys 列出支持热切换的配置项：它们的进程值与 env 文件值
// 本来就可能不同（用户可在运行时开关并持久化），不能算「待重启才生效」。
var hotReloadConfigKeys = map[string]bool{
	"AGENTDOCK_MANUAL_LLM_ENABLED": true,
}

func configRuntimeRoot() (string, error) {
	root := strings.TrimSpace(os.Getenv("AGENTDOCK_RUNTIME_ROOT"))
	if root == "" {
		root = strings.TrimSpace(desktopruntime.DefaultRuntimeRoot())
	}
	if root == "" {
		return "", errConfigUnsupported
	}
	return root, nil
}

func configEnvFilePath() (string, error) {
	if explicit := strings.TrimSpace(os.Getenv("AGENTDOCK_ENV_FILE")); explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", fmt.Errorf("解析 AGENTDOCK_ENV_FILE 失败: %w", err)
		}
		return abs, nil
	}
	root, err := configRuntimeRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "agentdock.env"), nil
}

// RuntimeConfig 回显当前生效的可编辑配置（来自进程环境，非 env 文件），值均已脱敏。
func (r *Runtime) RuntimeConfig() Result {
	cfg := r.cfg
	values := map[string]string{
		"AGENTDOCK_HOST":                           cfg.Host,
		"AGENTDOCK_PORT":                           strconv.Itoa(cfg.Port),
		"AGENTDOCK_LOG_LEVEL":                      cfg.LogLevel,
		"AGENTDOCK_SHELL":                          cfg.CommandShell,
		"AGENTDOCK_RTK_ENABLED":                    strconv.FormatBool(cfg.RTKEnabled),
		"AGENTDOCK_RTK_READ_ENABLED":               strconv.FormatBool(cfg.RTKReadEnabled),
		"AGENTDOCK_RTK_READ_LEVEL":                 cfg.RTKReadLevel,
		"AGENTDOCK_MCP_APPS_MODE":                  string(cfg.MCPAppsMode),
		"AGENTDOCK_MANUAL_LLM_ENABLED":             strconv.FormatBool(r.ManualLLMEnabled()),
		"AGENTDOCK_MANUAL_LLM_MODELS":              strings.Join(cfg.ManualLLMModels, ","),
		"AGENTDOCK_MANUAL_LLM_PREVIEW_BYTES":       strconv.Itoa(cfg.ManualLLMPreviewBytes),
		"AGENTDOCK_MANUAL_LLM_SLICE_BYTES":         strconv.Itoa(cfg.ManualLLMSliceBytes),
		"AGENTDOCK_MANUAL_LLM_MAX_SLICE_BYTES":     strconv.Itoa(cfg.ManualLLMMaxSliceBytes),
		"AGENTDOCK_MANUAL_LLM_WAIT_MS":             strconv.Itoa(cfg.ManualLLMWaitMs),
		"AGENTDOCK_MANUAL_LLM_MAX_WAIT_MS":         strconv.Itoa(cfg.ManualLLMMaxWaitMs),
		"AGENTDOCK_MANUAL_LLM_MAX_PENDING":         strconv.Itoa(cfg.ManualLLMMaxPending),
		"AGENTDOCK_MANUAL_LLM_CACHE_MAX_RESPONSES": strconv.Itoa(cfg.ManualLLMCacheMaxResponses),
		"AGENTDOCK_MANUAL_LLM_CACHE_TTL_SEC":       strconv.Itoa(cfg.ManualLLMCacheTTLSec),
		"AGENTDOCK_MANUAL_LLM_KEEPALIVE_MS":        strconv.Itoa(cfg.ManualLLMKeepaliveMS),
		"AGENTDOCK_MANUAL_LLM_CACHE_MAX_IMAGE_MB":  strconv.Itoa(cfg.ManualLLMCacheMaxImageMB),
		"AGENTDOCK_USAGE_COUNT_MODE":               string(effectiveUsageCountMode(cfg.UsageCountMode)),
		"AGENTDOCK_TRACE_MODE":                     string(cfg.TraceMode),
		"AGENTDOCK_TRACE_RETENTION_DAYS":           strconv.Itoa(cfg.TraceRetentionDays),
		"AGENTDOCK_TRACE_ARCHIVE_DAYS":             strconv.Itoa(cfg.TraceArchiveDays),
		"AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED":   strconv.FormatBool(cfg.TraceCommandRedactEnabled == nil || *cfg.TraceCommandRedactEnabled),
		"AGENTDOCK_NETWORK_CAPTURE_ENABLED":        strconv.FormatBool(cfg.NetworkCaptureEnabled),
		"AGENTDOCK_NETWORK_CAPTURE_MAX":            strconv.Itoa(cfg.NetworkCaptureMax),
		"AGENTDOCK_READ_MAX_LINES":                 strconv.Itoa(cfg.ReadMaxLines),
		"AGENTDOCK_READ_MAX_BYTES":                 strconv.Itoa(cfg.ReadMaxBytes),
		"AGENTDOCK_TASK_ID_REQUIRED":               strconv.FormatBool(cfg.TaskIDRequired),
		"AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS":    strconv.Itoa(cfg.OutputSpillRetentionDays),
	}
	_, rootErr := configRuntimeRoot()
	configFile, fileErr := configEnvFilePath()

	// 回显以 env 文件为准，而不是进程启动时的快照 r.cfg。
	// 配置保存只写 env 文件，Core 要重启才会重新读取；继续回显旧快照会让用户
	// 看到「保存了但值没变」，误以为保存失败。
	pending := []string{}
	if fileErr == nil {
		if stored, err := envstore.ParseFile(configFile); err == nil {
			values, pending = mergeStoredConfigValues(values, stored)
		}
	}

	return Result{
		"ok":          true,
		"source":      runtimeAPISource,
		"values":      values,
		"keys":        editableConfigKeys,
		"pending":     pending,
		"restartable": rootErr == nil,
		"config_file": func() string {
			if fileErr == nil {
				return configFile
			}
			return ""
		}(),
		"restart_hint": restartHint(len(pending)),
	}
}

// restartHint 区分「有改动待重启」和「全部已生效」两种状态。
func restartHint(pendingCount int) string {
	if pendingCount == 0 {
		return "配置保存在 agentdock.env，重启 Core 后生效。当前所有配置均已生效。"
	}
	return fmt.Sprintf("配置保存在 agentdock.env，重启 Core 后生效。有 %d 项已保存但尚未生效。", pendingCount)
}

// mergeStoredConfigValues 把 env 文件里的值覆盖到回显值上，并返回待生效的键。
//
// effective 是进程启动时的快照，stored 是配置文件里的当前值。两者不一致说明
// 配置已落盘但运行中的 Core 还没重新读取——回显要显示 stored（用户刚保存的），
// 而不是 effective（旧的），否则用户刷新页面会看到「保存没反应」。
func mergeStoredConfigValues(effective map[string]string, stored map[string]string) (map[string]string, []string) {
	values := make(map[string]string, len(effective))
	for key, value := range effective {
		values[key] = value
	}
	pending := []string{}
	for _, key := range editableConfigKeys {
		storedValue, ok := stored[key]
		if !ok {
			continue
		}
		if key == manualLLMModelsConfigKey {
			// env 文件里保留用户原文，运行期按逗号切分归一化。比较和回显都用归一化
			// 后的形式，否则重启后 stored 与 effective 永远不相等，「待重启」提示
			// 消不掉，回显也会一直显示未生效的原始文本。
			storedValue = config.NormalizeCommaSeparated(storedValue)
		}
		if storedValue == effective[key] {
			continue
		}
		values[key] = storedValue
		// 热切换项的进程值与 env 值本来就可以不同（用户可手动开关并持久化），
		// 不算「待重启才生效」。
		if hotReloadConfigKeys[key] {
			continue
		}
		pending = append(pending, key)
	}
	return values, pending
}

func validateConfigUpdate(key, value string) error {
	switch key {
	case "AGENTDOCK_HOST":
		if strings.TrimSpace(value) == "" {
			return errors.New("host 不能为空")
		}
	case "AGENTDOCK_PORT":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 || n > 65535 {
			return errors.New("port 必须是 1-65535 的整数")
		}
	case "AGENTDOCK_LOG_LEVEL":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "debug", "info", "warn", "error":
		default:
			return errors.New("log_level 必须是 debug/info/warn/error")
		}
	case "AGENTDOCK_SHELL":
		if strings.TrimSpace(value) == "" {
			return errors.New("shell 不能为空（默认 /bin/bash）")
		}
	case "AGENTDOCK_RTK_ENABLED":
		if _, err := strconv.ParseBool(strings.TrimSpace(value)); err != nil {
			return errors.New("rtk_enabled 必须是 true/false")
		}
	case "AGENTDOCK_RTK_READ_ENABLED":
		if _, err := strconv.ParseBool(strings.TrimSpace(value)); err != nil {
			return errors.New("rtk_read_enabled 必须是 true/false")
		}
	case "AGENTDOCK_RTK_READ_LEVEL":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case rtk.ReadLevelNone, rtk.ReadLevelMinimal, rtk.ReadLevelAggressive:
		default:
			return errors.New("rtk_read_level 必须是 none/minimal/aggressive")
		}
	case "AGENTDOCK_MCP_APPS_MODE":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "full", "compact", "off":
		default:
			return errors.New("mcp_apps_mode 必须是 full/compact/off")
		}
	case "AGENTDOCK_NETWORK_CAPTURE_ENABLED", "AGENTDOCK_MANUAL_LLM_ENABLED", "AGENTDOCK_TASK_ID_REQUIRED", "AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED":
		if _, err := strconv.ParseBool(strings.TrimSpace(value)); err != nil {
			return fmt.Errorf("%s 必须是 true/false", key)
		}
	case "AGENTDOCK_TRACE_MODE":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "disk", "memory", "off":
		default:
			return errors.New("trace_mode 必须是 disk/memory/off")
		}
	case "AGENTDOCK_USAGE_COUNT_MODE":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "tiktoken", "chars":
		default:
			return errors.New("usage_count_mode 必须是 tiktoken/chars")
		}
	case "AGENTDOCK_TRACE_RETENTION_DAYS":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 || n > 30 {
			return errors.New("trace_retention_days 必须是 0–30 的整数，0 表示永久保留")
		}
	case "AGENTDOCK_TRACE_ARCHIVE_DAYS":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 || n > 3650 {
			return errors.New("trace_archive_days 必须是 0–3650 的整数，0 表示不压缩归档")
		}
	case "AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 || n > 365 {
			return errors.New("output_spill_retention_days 必须是 0–365 的整数，0 表示永久保留、不清理（默认 7）")
		}
	case "AGENTDOCK_NETWORK_CAPTURE_MAX":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 || n > 100000 {
			return errors.New("network_capture_max 必须是 1-100000 的整数")
		}
	case "AGENTDOCK_READ_MAX_LINES":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 || n > 20000 {
			return errors.New("read_max_lines 必须是 1-20000 的整数")
		}
	case "AGENTDOCK_READ_MAX_BYTES":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 || n > 4194304 {
			return errors.New("read_max_bytes 必须是 1-4194304 的整数")
		}
	case "AGENTDOCK_MANUAL_LLM_PREVIEW_BYTES":
		if err := validateIntRange(value, manualllm.ConfigMinPreview, manualllm.ConfigMaxPreview, "preview_bytes"); err != nil {
			return err
		}
	case "AGENTDOCK_MANUAL_LLM_SLICE_BYTES", "AGENTDOCK_MANUAL_LLM_MAX_SLICE_BYTES":
		if err := validateIntRange(value, manualllm.ConfigMinSliceBytes, manualllm.ConfigMaxSliceBytes, "slice_bytes"); err != nil {
			return err
		}
	case "AGENTDOCK_MANUAL_LLM_WAIT_MS", "AGENTDOCK_MANUAL_LLM_MAX_WAIT_MS":
		if err := validateIntRange(value, manualllm.ConfigMinWaitTimeoutMs, manualllm.ConfigMaxWaitTimeoutMs, "wait_ms"); err != nil {
			return err
		}
	case "AGENTDOCK_MANUAL_LLM_MAX_PENDING":
		if err := validateIntRange(value, 1, manualllm.ConfigMaxPendingQueue, "max_pending"); err != nil {
			return err
		}
	case "AGENTDOCK_MANUAL_LLM_CACHE_MAX_RESPONSES":
		if err := validateIntRange(value, manualllm.ConfigMinCacheResponses, manualllm.ConfigMaxCacheResponses, "cache_max_responses"); err != nil {
			return err
		}
	case "AGENTDOCK_MANUAL_LLM_CACHE_TTL_SEC":
		if err := validateIntRange(value, int(manualllm.ConfigMinCacheTTL.Seconds()), int(manualllm.ConfigMaxCacheTTL.Seconds()), "cache_ttl_sec"); err != nil {
			return err
		}
	case "AGENTDOCK_MANUAL_LLM_KEEPALIVE_MS":
		if err := validateIntRange(value, int(manualllm.ConfigMinKeepalive.Milliseconds()), int(manualllm.ConfigMaxKeepalive.Milliseconds()), "keepalive_ms"); err != nil {
			return err
		}
	case "AGENTDOCK_MANUAL_LLM_CACHE_MAX_IMAGE_MB":
		if err := validateIntRange(value, 1, manualllm.ConfigMaxRetainedImageMB, "cache_max_image_mb"); err != nil {
			return err
		}
	case "AGENTDOCK_MANUAL_LLM_MODELS":
		if strings.ContainsRune(value, 0) {
			return errors.New("模型别名不能包含 NUL 字符")
		}
	}
	return nil
}

func validateIntRange(value string, minVal, maxVal int, label string) error {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < minVal || n > maxVal {
		return fmt.Errorf("%s 必须是 %d-%d 的整数", label, minVal, maxVal)
	}
	return nil
}

func effectiveUsageCountMode(mode config.TokenCountMode) config.TokenCountMode {
	if mode == config.TokenCountModeChars {
		return config.TokenCountModeChars
	}
	return config.TokenCountModeTiktoken
}

func isEditableConfigKey(key string) bool {
	for _, k := range editableConfigKeys {
		if k == key {
			return true
		}
	}
	return false
}

// RuntimeConfigUpdate 原子更新 env 文件：保留未知 key，只覆盖白名单里的值。
func (r *Runtime) RuntimeConfigUpdate(updates map[string]string) (Result, error) {
	path, err := configEnvFilePath()
	if err != nil {
		return nil, err
	}
	if len(updates) == 0 {
		return nil, errors.New("没有可更新的配置")
	}
	for key, value := range updates {
		if !isEditableConfigKey(key) {
			return nil, fmt.Errorf("不允许修改配置项 %s", key)
		}
		if err := validateConfigUpdate(key, value); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
	}
	values, err := envstore.ParseFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	if values == nil {
		values = map[string]string{}
	}
	for key, value := range updates {
		values[key] = value
	}
	if err := r.validateManualLLMConfigCrossFields(values); err != nil {
		return nil, err
	}
	if err := validateTraceConfigCrossFields(values); err != nil {
		return nil, err
	}
	if err := atomicfile.Write(path, envstore.Marshal(values), 0o600); err != nil {
		return nil, fmt.Errorf("写入配置失败: %w", err)
	}
	return Result{
		"ok":      true,
		"source":  runtimeAPISource,
		"updated": len(updates),
		"hint":    "配置已保存，重启 Core 后生效。",
	}, nil
}

// validateTraceConfigCrossFields 拒绝「归档阈值 ≥ 保留阈值」的组合：
// 单项校验都合法，但组合起来压缩永远不会发生，配置看起来生效了。
func validateTraceConfigCrossFields(values map[string]string) error {
	days := func(key string) int {
		raw := strings.TrimSpace(values[key])
		if raw == "" {
			return 0
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return 0
		}
		return n
	}
	archive, retention := days("AGENTDOCK_TRACE_ARCHIVE_DAYS"), days("AGENTDOCK_TRACE_RETENTION_DAYS")
	if retention > 0 && archive >= retention {
		return fmt.Errorf("AGENTDOCK_TRACE_ARCHIVE_DAYS (%d) 必须小于 AGENTDOCK_TRACE_RETENTION_DAYS (%d)：否则追踪文件在被压缩前就已被清理", archive, retention)
	}
	return nil
}

func (r *Runtime) validateManualLLMConfigCrossFields(values map[string]string) error {
	opts := r.manualLLMOptions()
	intOrDefault := func(key string, fallback int) int {
		raw := strings.TrimSpace(values[key])
		if raw == "" {
			return fallback
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return fallback
		}
		return n
	}
	sliceBytes := intOrDefault("AGENTDOCK_MANUAL_LLM_SLICE_BYTES", opts.SliceBytes)
	maxSliceBytes := intOrDefault("AGENTDOCK_MANUAL_LLM_MAX_SLICE_BYTES", opts.MaxSliceBytes)
	if sliceBytes > maxSliceBytes {
		return fmt.Errorf("AGENTDOCK_MANUAL_LLM_SLICE_BYTES (%d) 不能大于 AGENTDOCK_MANUAL_LLM_MAX_SLICE_BYTES (%d)", sliceBytes, maxSliceBytes)
	}
	waitMs := intOrDefault("AGENTDOCK_MANUAL_LLM_WAIT_MS", opts.DefaultWaitMs)
	maxWaitMs := intOrDefault("AGENTDOCK_MANUAL_LLM_MAX_WAIT_MS", opts.MaxWaitMs)
	if waitMs > maxWaitMs {
		return fmt.Errorf("AGENTDOCK_MANUAL_LLM_WAIT_MS (%d) 不能大于 AGENTDOCK_MANUAL_LLM_MAX_WAIT_MS (%d)", waitMs, maxWaitMs)
	}
	return nil
}

// RuntimeConfigRestart 重启 Core。只有 launchd/SMAppService 管理的实例能重启；
// 手动启动的实例会明确报错，而不是杀掉后拉不回来。
//
// 必须先回响应再触发重启：kickstart 会停掉当前 job，而处理本请求的正是这个
// 进程——同步重启会让 HTTP 连接在响应写出前被切断，前端只看到网络错误。
// 因此校验与前置检查同步做（失败可即时返回），真正的重启延迟到响应之后。
func (r *Runtime) RuntimeConfigRestart(ctx context.Context) (Result, error) {
	root, err := configRuntimeRoot()
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("定位可执行文件失败: %w", err)
	}
	go func() {
		// 给 HTTP 层留出写出响应的时间窗口。
		time.Sleep(700 * time.Millisecond)
		cmd := exec.Command(self, "service", "restart", "--runtime-root", root)
		if out, err := cmd.CombinedOutput(); err != nil {
			slog.Warn("deferred core restart failed", "error", err, "output", strings.TrimSpace(string(out)))
		}
	}()
	return Result{"ok": true, "source": runtimeAPISource, "message": "Core 正在重启，页面将短暂中断后恢复"}, nil
}

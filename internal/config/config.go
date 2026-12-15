package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/fs/securepath"
	"github.com/uvwt/agentdock/internal/rtk"
)

const (
	ProtocolVersion = "2026-08-11"
	ServerName      = "agentdock"
	PathModel       = "host"
	RecallTimeoutMS = 30000

	defaultOAuthAccessTokenTTLSeconds = int64(time.Hour / time.Second)
	maxOAuthAccessTokenTTLSeconds     = int64(999999 * 24 * 60 * 60)

	// 远程控制台登录：默认关闭，开启后浏览器可用口令换取会话 Cookie 访问 /dashboard。
	defaultRemoteAuthSessionTTLSeconds = int64(12 * 60 * 60)
	minRemoteAuthSessionTTLSeconds     = int64(time.Minute / time.Second)
	maxRemoteAuthSessionTTLSeconds     = int64(30 * 24 * 60 * 60)
	minRemoteAuthPasswordLength        = 12
)

// TraceMode 控制工具调用追踪的保留方式：off 停止采集，memory 保留在
// 当前进程，disk（默认）把历史追加到磁盘。
type TraceMode string

const (
	TraceModeOff    TraceMode = "off"
	TraceModeMemory TraceMode = "memory"
	TraceModeDisk   TraceMode = "disk"
)

// TokenCountMode 控制工具与手动推理桥接的 token 估算方式：tiktoken（默认）或 chars。
type TokenCountMode string

const (
	TokenCountModeTiktoken TokenCountMode = "tiktoken"
	TokenCountModeChars    TokenCountMode = "chars"
)

const (
	defaultTraceRetentionDays = 0
	defaultTraceBufferSize    = 32
	defaultTraceFlushMS       = 1000
	defaultTraceMaxRecords    = 0
	maxTraceRetentionDays     = 30
	// 归档天数只受保留天数约束（归档阈值必须小于保留阈值），
	// 保留关闭时允许更长的冷数据窗口。
	defaultTraceArchiveDays = 0
	maxTraceArchiveDays     = 3650

	// HTTP 抓包是内存环，默认关闭：它保留未脱敏的 header 与 body，
	// 默认开启会把每次请求的凭据都留在进程内存里。
	defaultNetworkCaptureMax = 200
	maxNetworkCaptureMax     = 2000

	// read_file 的默认输出预算：行数或字节先到为准。
	// 默认对齐 pi read 工具的 2000 行 / 50KB，可在配置里放宽。
	defaultReadMaxLines = 2000
	defaultReadMaxBytes = 50 * 1024
	maxReadMaxLines     = 20000
	maxReadMaxBytes     = 4 * 1024 * 1024

	// 命令输出外挂文件（<AgentDockHome>/tmp/command-output-*.txt）的保留天数：
	// 默认 7 天。0 表示永久保留、不自动清理——语义与 AGENTDOCK_TRACE_RETENTION_DAYS
	// 的 0=永久保留一致。Normalize 不把 0 改写回默认值，否则显式设置的 0 会被吞掉；
	// 默认值只在 FromEnv 未设置该 env 时提供。
	defaultOutputSpillRetentionDays = 7
	maxOutputSpillRetentionDays     = 365

	defaultManualLLMPreviewBytes      = 1800
	minManualLLMPreviewBytes          = 256
	maxManualLLMPreviewBytes          = 32 * 1024
	defaultManualLLMSliceBytes        = 4096
	minManualLLMSliceBytes            = 512
	defaultManualLLMMaxSliceBytes     = 16 * 1024
	maxManualLLMMaxSliceBytes         = 128 * 1024
	defaultManualLLMWaitMs            = 30000
	minManualLLMWaitMs                = 1000
	defaultManualLLMMaxWaitMs         = 55000
	maxManualLLMMaxWaitMs             = 120000
	defaultManualLLMMaxPending        = 32
	maxManualLLMMaxPending            = 512
	defaultManualLLMCacheMaxResponses = 256
	minManualLLMCacheMaxResponses     = 16
	maxManualLLMCacheMaxResponses     = 4096
	defaultManualLLMCacheTTLSec       = 1800
	minManualLLMCacheTTLSec           = 60
	maxManualLLMCacheTTLSec           = 86400
	defaultManualLLMKeepaliveMS       = 15000
	minManualLLMKeepaliveMS           = 1000
	maxManualLLMKeepaliveMS           = 60000
	defaultManualLLMCacheMaxImageMB   = 32
	minManualLLMCacheMaxImageMB       = 1
	maxManualLLMCacheMaxImageMB       = 512
)

func ParseTraceMode(value string) (TraceMode, error) {
	mode := TraceMode(strings.ToLower(strings.TrimSpace(value)))
	if mode == "" {
		return TraceModeDisk, nil
	}
	switch mode {
	case TraceModeOff, TraceModeMemory, TraceModeDisk:
		return mode, nil
	default:
		return "", fmt.Errorf("unsupported trace mode %q; expected off, memory, or disk", value)
	}
}

func traceModeFromEnv() (TraceMode, error) {
	mode, err := ParseTraceMode(os.Getenv("AGENTDOCK_TRACE_MODE"))
	if err != nil {
		return "", fmt.Errorf("AGENTDOCK_TRACE_MODE: %w", err)
	}
	return mode, nil
}

type MCPAppsMode string

const (
	MCPAppsModeFull    MCPAppsMode = "full"
	MCPAppsModeCompact MCPAppsMode = "compact"
	MCPAppsModeOff     MCPAppsMode = "off"
)

func ParseMCPAppsMode(value string) (MCPAppsMode, error) {
	mode := MCPAppsMode(strings.ToLower(strings.TrimSpace(value)))
	if mode == "" {
		return MCPAppsModeFull, nil
	}
	switch mode {
	case MCPAppsModeFull, MCPAppsModeCompact, MCPAppsModeOff:
		return mode, nil
	default:
		return "", fmt.Errorf("unsupported MCP Apps mode %q; expected full, compact, or off", value)
	}
}

func mcpAppsModeFromEnv() (MCPAppsMode, error) {
	if raw := strings.TrimSpace(os.Getenv("AGENTDOCK_MCP_APPS_MODE")); raw != "" {
		mode, err := ParseMCPAppsMode(raw)
		if err != nil {
			return "", fmt.Errorf("AGENTDOCK_MCP_APPS_MODE: %w", err)
		}
		return mode, nil
	}
	legacy := strings.TrimSpace(os.Getenv("AGENTDOCK_MCP_APPS_ENABLED"))
	if legacy == "" {
		return MCPAppsModeFull, nil
	}
	enabled, err := strconv.ParseBool(legacy)
	if err != nil {
		return "", fmt.Errorf("parse AGENTDOCK_MCP_APPS_ENABLED as boolean: %w", err)
	}
	if !enabled {
		return MCPAppsModeOff, nil
	}
	return MCPAppsModeFull, nil
}

type Config struct {
	AgentDockHome                string
	AgentDockDefaultDir          string
	CommandEnvFromEnv            map[string]string
	CommandShell                 string
	CommandShellArgs             []string
	BashProfile                  string // Optional administrator-selected absolute startup file.
	RTKEnabled                   bool
	RTKReadEnabled               bool
	RTKReadLevel                 string
	Host                         string
	Port                         int
	AuthToken                    string
	OAuthEnabled                 bool
	OAuthServerURL               string
	OAuthAccessTokenTTLSeconds   int64
	OAuthAccessTokenNeverExpires bool
	RemoteAuthEnabled            bool
	RemoteAuthPassword           string
	RemoteAuthSessionTTLSeconds  int64
	RemoteAuthPublicURL          string
	LogLevel                     string
	NexusEndpoint                string
	NexusDeviceToken             string
	MCPAppsMode                  MCPAppsMode
	ManualLLMEnabled             bool
	ManualLLMPrivacyEnabled      bool
	ManualLLMPrivacyModelDir     string
	ManualLLMModels              []string
	ManualLLMPreviewBytes        int
	ManualLLMSliceBytes          int
	ManualLLMMaxSliceBytes       int
	ManualLLMWaitMs              int
	ManualLLMMaxWaitMs           int
	ManualLLMMaxPending          int
	ManualLLMCacheMaxResponses   int
	ManualLLMCacheTTLSec         int
	ManualLLMKeepaliveMS         int
	ManualLLMCacheMaxImageMB     int
	Stdio                        bool
	TrustedProxyCIDRs            []string
	TraceMode                    TraceMode
	TraceRetentionDays           int
	TraceArchiveDays             int
	TraceBufferSize              int
	TraceFlushMS                 int
	TraceMaxRecords              int
	// TraceCommandRedactEnabled 控制命令專用脫敏（observability 的
	// redactCommandPayload）：指向 true（默認）時，呼叫追蹤中命令/stdout/stderr
	// 預覽與全文、Error 全文、FileDiffPreview 遮蔽 password/token 等憑據樣值；
	// 指向 false 時這些內容直通原文展示並落盤到 ~/.agentdock/traces，
	// 請謹慎在本機以外使用。只關閉這一層：Arguments/Result 的通用脫敏
	// （redactTracePayload）與 Record 裡 Error 的 RedactSecrets 不受影響，
	// 返回給模型的 bash 工具正文也不受影響。
	// 用 *bool：nil 表示未設置（直接構造 Config 的零值），視為開啟。
	// 若用 bool，零值 false 直接構造時就是「關閉」，測試 helper 順手構造
	// Config 就會意外關閉脫敏、洩漏明文——這是刻意的反向約定，與
	// Retention 零值=不清理（安全默認）方向相反，見 observability.TraceOptions。
	// FromEnv 用 getenvBool(..., true) 讀 env 後始終返回非 nil。
	TraceCommandRedactEnabled *bool
	UsageCountMode            TokenCountMode
	NetworkCaptureEnabled     bool
	NetworkCaptureMax         int
	// ReadMaxLines / ReadMaxBytes 是 read_file 的默认输出预算：
	// 「行数或字节先到为准」。0 表示用内置默认值。
	ReadMaxLines int
	ReadMaxBytes int
	// TaskIDRequired 打开后，所有带 task_id 的工具都必须携带任务 ID：
	// 缺失即拒绝调用，不再是「可有可无的关联键」。
	TaskIDRequired bool
	// OutputSpillRetentionDays 是命令输出外挂文件（tmp/command-output-*.txt）
	// 的保留天数：0 表示永久保留、不清理。FromEnv 未设置 env 时默认为 7；
	// 直接构造 Config 时零值 0 同样表示不清理，与 0=永久保留的语义一致。
	OutputSpillRetentionDays int
}

func FromEnv() (Config, error) {
	port, err := getenvInt("AGENTDOCK_PORT", 8765)
	if err != nil {
		return Config{}, err
	}
	// exec_command 的 shell：恒默认 /bin/bash，不继承进程 $SHELL（否则用户
	// 在 fish/zsh 下会得到与 bash 语法不兼容的解释器）。只有显式设置
	// AGENTDOCK_SHELL 才覆盖；这与 rtk 重写只在 bash 下生效的约定一致。
	commandShell := strings.TrimSpace(os.Getenv("AGENTDOCK_SHELL"))
	if commandShell == "" {
		commandShell = "/bin/bash"
	}
	rtkEnabled, err := getenvBool("AGENTDOCK_RTK_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	// read_file 的 rtk 过滤单独开关：默认关闭，只有显式开启才压缩读取内容。
	rtkReadEnabled, err := getenvBool("AGENTDOCK_RTK_READ_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	rtkReadLevel, err := getenvRTKReadLevel("AGENTDOCK_RTK_READ_LEVEL")
	if err != nil {
		return Config{}, err
	}
	traceMode, err := traceModeFromEnv()
	if err != nil {
		return Config{}, err
	}
	traceRetentionDays, err := getenvInt("AGENTDOCK_TRACE_RETENTION_DAYS", defaultTraceRetentionDays)
	if err != nil {
		return Config{}, err
	}
	traceArchiveDays, err := getenvInt("AGENTDOCK_TRACE_ARCHIVE_DAYS", defaultTraceArchiveDays)
	if err != nil {
		return Config{}, err
	}
	traceBufferSize, err := getenvInt("AGENTDOCK_TRACE_BUFFER_SIZE", defaultTraceBufferSize)
	if err != nil {
		return Config{}, err
	}
	traceFlushMS, err := getenvInt("AGENTDOCK_TRACE_FLUSH_MS", defaultTraceFlushMS)
	if err != nil {
		return Config{}, err
	}
	traceMaxRecords, err := getenvInt("AGENTDOCK_TRACE_MAX_RECORDS", defaultTraceMaxRecords)
	if err != nil {
		return Config{}, err
	}
	// 命令脫敏默認開啟：未設置 env 時為 true，與既有脫敏行為逐字一致。
	// 顯式 false 只跳過 redactCommandPayload 這層命令專用脫敏。
	traceCommandRedactEnabledValue, err := getenvBool("AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED", true)
	if err != nil {
		return Config{}, err
	}
	traceCommandRedactEnabled := &traceCommandRedactEnabledValue
	networkCaptureEnabled, err := getenvBool("AGENTDOCK_NETWORK_CAPTURE_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	networkCaptureMax, err := getenvInt("AGENTDOCK_NETWORK_CAPTURE_MAX", defaultNetworkCaptureMax)
	if err != nil {
		return Config{}, err
	}
	readMaxLines, err := getenvInt("AGENTDOCK_READ_MAX_LINES", defaultReadMaxLines)
	if err != nil {
		return Config{}, err
	}
	readMaxBytes, err := getenvInt("AGENTDOCK_READ_MAX_BYTES", defaultReadMaxBytes)
	if err != nil {
		return Config{}, err
	}
	// 强制任务 ID 默认关闭：开了会让没有 task_create 的调用方直接失败。
	taskIDRequired, err := getenvBool("AGENTDOCK_TASK_ID_REQUIRED", false)
	if err != nil {
		return Config{}, err
	}
	// 外挂文件保留天数默认 7 天；显式 0 表示永久保留（不清理），与 trace
	// retention 的 0 语义一致。默认值只在 env 未设置时提供，见字段注释。
	outputSpillRetentionDays, err := getenvInt("AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS", defaultOutputSpillRetentionDays)
	if err != nil {
		return Config{}, err
	}
	oauthEnabled, err := getenvBool("AGENTDOCK_OAUTH_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	oauthAccessTokenTTLSeconds, oauthAccessTokenNeverExpires, err := getenvOAuthAccessTokenTTL("AGENTDOCK_OAUTH_ACCESS_TOKEN_TTL", defaultOAuthAccessTokenTTLSeconds)
	if err != nil {
		return Config{}, err
	}
	remoteAuthEnabled, err := getenvBool("AGENTDOCK_REMOTE_AUTH_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	remoteAuthSessionTTLSeconds, err := getenvRemoteAuthSessionTTL("AGENTDOCK_REMOTE_AUTH_SESSION_TTL", defaultRemoteAuthSessionTTLSeconds)
	if err != nil {
		return Config{}, err
	}
	stdio, err := getenvBool("AGENTDOCK_STDIO", false)
	if err != nil {
		return Config{}, err
	}
	mcpAppsMode, err := mcpAppsModeFromEnv()
	if err != nil {
		return Config{}, err
	}
	commandEnvFromEnv, err := getenvStringMapJSON("AGENTDOCK_COMMAND_ENV_FROM_ENV_JSON")
	if err != nil {
		return Config{}, err
	}
	manualLLMEnabled, err := getenvBool("AGENTDOCK_MANUAL_LLM_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	manualLLMPrivacyEnabled, err := getenvBool("AGENTDOCK_MANUAL_LLM_PRIVACY_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	manualLLMPreviewBytes, err := getenvInt("AGENTDOCK_MANUAL_LLM_PREVIEW_BYTES", defaultManualLLMPreviewBytes)
	if err != nil {
		return Config{}, err
	}
	manualLLMSliceBytes, err := getenvInt("AGENTDOCK_MANUAL_LLM_SLICE_BYTES", defaultManualLLMSliceBytes)
	if err != nil {
		return Config{}, err
	}
	manualLLMMaxSliceBytes, err := getenvInt("AGENTDOCK_MANUAL_LLM_MAX_SLICE_BYTES", defaultManualLLMMaxSliceBytes)
	if err != nil {
		return Config{}, err
	}
	manualLLMWaitMs, err := getenvInt("AGENTDOCK_MANUAL_LLM_WAIT_MS", defaultManualLLMWaitMs)
	if err != nil {
		return Config{}, err
	}
	manualLLMMaxWaitMs, err := getenvInt("AGENTDOCK_MANUAL_LLM_MAX_WAIT_MS", defaultManualLLMMaxWaitMs)
	if err != nil {
		return Config{}, err
	}
	manualLLMMaxPending, err := getenvInt("AGENTDOCK_MANUAL_LLM_MAX_PENDING", defaultManualLLMMaxPending)
	if err != nil {
		return Config{}, err
	}
	manualLLMCacheMaxResponses, err := getenvInt("AGENTDOCK_MANUAL_LLM_CACHE_MAX_RESPONSES", defaultManualLLMCacheMaxResponses)
	if err != nil {
		return Config{}, err
	}
	manualLLMCacheTTLSec, err := getenvInt("AGENTDOCK_MANUAL_LLM_CACHE_TTL_SEC", defaultManualLLMCacheTTLSec)
	if err != nil {
		return Config{}, err
	}
	manualLLMKeepaliveMS, err := getenvInt("AGENTDOCK_MANUAL_LLM_KEEPALIVE_MS", defaultManualLLMKeepaliveMS)
	if err != nil {
		return Config{}, err
	}
	manualLLMCacheMaxImageMB, err := getenvInt("AGENTDOCK_MANUAL_LLM_CACHE_MAX_IMAGE_MB", defaultManualLLMCacheMaxImageMB)
	if err != nil {
		return Config{}, err
	}
	usageCountMode, err := usageCountModeFromEnv()
	if err != nil {
		return Config{}, err
	}
	return Config{
		AgentDockHome:                strings.TrimSpace(os.Getenv("AGENTDOCK_HOME")),
		AgentDockDefaultDir:          strings.TrimSpace(os.Getenv("AGENTDOCK_DEFAULT_DIR")),
		CommandEnvFromEnv:            commandEnvFromEnv,
		CommandShell:                 commandShell,
		CommandShellArgs:             []string{"-c"},
		BashProfile:                  strings.TrimSpace(os.Getenv("AGENTDOCK_BASH_PROFILE")),
		RTKEnabled:                   rtkEnabled,
		RTKReadEnabled:               rtkReadEnabled,
		RTKReadLevel:                 rtkReadLevel,
		Host:                         getenv("AGENTDOCK_HOST", "127.0.0.1"),
		Port:                         port,
		AuthToken:                    os.Getenv("AGENTDOCK_AUTH_TOKEN"),
		OAuthEnabled:                 oauthEnabled,
		OAuthServerURL:               os.Getenv("AGENTDOCK_SERVER_URL"),
		OAuthAccessTokenTTLSeconds:   oauthAccessTokenTTLSeconds,
		OAuthAccessTokenNeverExpires: oauthAccessTokenNeverExpires,
		RemoteAuthEnabled:            remoteAuthEnabled,
		RemoteAuthPassword:           os.Getenv("AGENTDOCK_REMOTE_AUTH_PASSWORD"),
		RemoteAuthSessionTTLSeconds:  remoteAuthSessionTTLSeconds,
		RemoteAuthPublicURL:          strings.TrimSpace(os.Getenv("AGENTDOCK_REMOTE_AUTH_PUBLIC_URL")),
		LogLevel:                     getenv("AGENTDOCK_LOG_LEVEL", "info"),
		MCPAppsMode:                  mcpAppsMode,
		ManualLLMEnabled:             manualLLMEnabled,
		ManualLLMPrivacyEnabled:      manualLLMPrivacyEnabled,
		ManualLLMPrivacyModelDir:     strings.TrimSpace(os.Getenv("AGENTDOCK_MANUAL_LLM_PRIVACY_MODEL_DIR")),
		ManualLLMModels:              splitCommaSeparated(os.Getenv("AGENTDOCK_MANUAL_LLM_MODELS")),
		ManualLLMPreviewBytes:        manualLLMPreviewBytes,
		ManualLLMSliceBytes:          manualLLMSliceBytes,
		ManualLLMMaxSliceBytes:       manualLLMMaxSliceBytes,
		ManualLLMWaitMs:              manualLLMWaitMs,
		ManualLLMMaxWaitMs:           manualLLMMaxWaitMs,
		ManualLLMMaxPending:          manualLLMMaxPending,
		ManualLLMCacheMaxResponses:   manualLLMCacheMaxResponses,
		ManualLLMCacheTTLSec:         manualLLMCacheTTLSec,
		ManualLLMKeepaliveMS:         manualLLMKeepaliveMS,
		ManualLLMCacheMaxImageMB:     manualLLMCacheMaxImageMB,
		Stdio:                        stdio,
		TrustedProxyCIDRs:            splitCommaSeparated(os.Getenv("AGENTDOCK_TRUSTED_PROXY_CIDRS")),
		TraceMode:                    traceMode,
		TraceRetentionDays:           traceRetentionDays,
		TraceArchiveDays:             traceArchiveDays,
		TraceBufferSize:              traceBufferSize,
		TraceFlushMS:                 traceFlushMS,
		TraceMaxRecords:              traceMaxRecords,
		TraceCommandRedactEnabled:    traceCommandRedactEnabled,
		UsageCountMode:               usageCountMode,
		NetworkCaptureEnabled:        networkCaptureEnabled,
		NetworkCaptureMax:            networkCaptureMax,
		ReadMaxLines:                 readMaxLines,
		ReadMaxBytes:                 readMaxBytes,
		TaskIDRequired:               taskIDRequired,
		OutputSpillRetentionDays:     outputSpillRetentionDays,
	}, nil
}

func (c *Config) Normalize() error {
	if c.BashProfile != "" && !filepath.IsAbs(c.BashProfile) {
		return errors.New("AGENTDOCK_BASH_PROFILE must be an absolute path")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve user home for AgentDock directories: %w", err)
	}
	if strings.TrimSpace(home) == "" {
		return errors.New("resolve user home for AgentDock directories: home directory is empty")
	}
	if c.AgentDockHome == "" {
		c.AgentDockHome = filepath.Join(home, ".agentdock")
	}
	if c.AgentDockDefaultDir == "" {
		c.AgentDockDefaultDir = filepath.Join(home, "AgentDock")
	}
	paths := []struct {
		label string
		value *string
	}{
		{label: "AgentDockHome", value: &c.AgentDockHome},
		{label: "AgentDockDefaultDir", value: &c.AgentDockDefaultDir},
	}
	for _, path := range paths {
		cleaned := filepath.Clean(strings.TrimSpace(*path.value))
		if !filepath.IsAbs(cleaned) {
			return fmt.Errorf("%s must resolve to an absolute path: %s", path.label, cleaned)
		}
		if err := os.MkdirAll(cleaned, 0o700); err != nil {
			return fmt.Errorf("create %s %s: %w", path.label, cleaned, err)
		}
		info, err := os.Stat(cleaned)
		if err != nil {
			return fmt.Errorf("stat %s %s: %w", path.label, cleaned, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is not a directory: %s", path.label, cleaned)
		}
		if err := securepath.EnsurePrivate(cleaned); err != nil {
			return fmt.Errorf("secure %s %s: %w", path.label, cleaned, err)
		}
		*path.value = cleaned
	}
	mcpAppsMode, err := ParseMCPAppsMode(string(c.MCPAppsMode))
	if err != nil {
		return err
	}
	c.MCPAppsMode = mcpAppsMode
	if c.TraceBufferSize == 0 {
		c.TraceBufferSize = defaultTraceBufferSize
	}
	if c.TraceFlushMS == 0 {
		c.TraceFlushMS = defaultTraceFlushMS
	}
	if c.NetworkCaptureMax == 0 {
		c.NetworkCaptureMax = defaultNetworkCaptureMax
	}
	if c.NetworkCaptureMax < 1 || c.NetworkCaptureMax > maxNetworkCaptureMax {
		return fmt.Errorf("AGENTDOCK_NETWORK_CAPTURE_MAX must be between 1 and %d: %d", maxNetworkCaptureMax, c.NetworkCaptureMax)
	}
	if c.ReadMaxLines == 0 {
		c.ReadMaxLines = defaultReadMaxLines
	}
	if c.ReadMaxBytes == 0 {
		c.ReadMaxBytes = defaultReadMaxBytes
	}
	if c.ReadMaxLines < 1 || c.ReadMaxLines > maxReadMaxLines {
		return fmt.Errorf("AGENTDOCK_READ_MAX_LINES must be between 1 and %d: %d", maxReadMaxLines, c.ReadMaxLines)
	}
	if c.ReadMaxBytes < 1 || c.ReadMaxBytes > maxReadMaxBytes {
		return fmt.Errorf("AGENTDOCK_READ_MAX_BYTES must be between 1 and %d: %d", maxReadMaxBytes, c.ReadMaxBytes)
	}
	if err := c.normalizeManualLLM(); err != nil {
		return err
	}
	usageCountMode, err := ParseTokenCountMode(string(c.UsageCountMode))
	if err != nil {
		return fmt.Errorf("AGENTDOCK_USAGE_COUNT_MODE: %w", err)
	}
	c.UsageCountMode = usageCountMode
	traceMode, err := ParseTraceMode(string(c.TraceMode))
	if err != nil {
		return err
	}
	c.TraceMode = traceMode
	if c.TraceRetentionDays < 0 || c.TraceRetentionDays > maxTraceRetentionDays {
		return fmt.Errorf("AGENTDOCK_TRACE_RETENTION_DAYS must be between 0 and %d: %d", maxTraceRetentionDays, c.TraceRetentionDays)
	}
	// 0 合法且表示永久保留、不清理；不在此处改写 0，否则显式 0 会被默认值吞掉。
	if c.OutputSpillRetentionDays < 0 || c.OutputSpillRetentionDays > maxOutputSpillRetentionDays {
		return fmt.Errorf("AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS must be between 0 and %d (0 means keep forever): %d", maxOutputSpillRetentionDays, c.OutputSpillRetentionDays)
	}
	if c.TraceArchiveDays < 0 || c.TraceArchiveDays > maxTraceArchiveDays {
		return fmt.Errorf("AGENTDOCK_TRACE_ARCHIVE_DAYS must be between 0 and %d: %d", maxTraceArchiveDays, c.TraceArchiveDays)
	}
	// 归档阈值必须严格小于保留阈值：否则日文件在被压缩之前就已经被清理，
	// 配置看似生效却永远不会产生 .jsonl.zst。
	if c.TraceRetentionDays > 0 && c.TraceArchiveDays >= c.TraceRetentionDays {
		return fmt.Errorf("AGENTDOCK_TRACE_ARCHIVE_DAYS (%d) must be less than AGENTDOCK_TRACE_RETENTION_DAYS (%d)", c.TraceArchiveDays, c.TraceRetentionDays)
	}
	if c.TraceBufferSize < 1 || c.TraceBufferSize > 1024 {
		return fmt.Errorf("AGENTDOCK_TRACE_BUFFER_SIZE must be between 1 and 1024: %d", c.TraceBufferSize)
	}
	if c.TraceFlushMS < 100 || c.TraceFlushMS > 60000 {
		return fmt.Errorf("AGENTDOCK_TRACE_FLUSH_MS must be between 100 and 60000: %d", c.TraceFlushMS)
	}
	if c.TraceMaxRecords != 0 && (c.TraceMaxRecords < 100 || c.TraceMaxRecords > 50000) {
		return fmt.Errorf("AGENTDOCK_TRACE_MAX_RECORDS must be 0 or between 100 and 50000: %d", c.TraceMaxRecords)
	}
	if err := validateEnvironmentMapping(c.CommandEnvFromEnv); err != nil {
		return fmt.Errorf("AGENTDOCK_COMMAND_ENV_FROM_ENV_JSON: %w", err)
	}
	c.Host = strings.TrimSpace(c.Host)
	if c.Host == "" {
		c.Host = "127.0.0.1"
	}
	c.OAuthServerURL = strings.TrimSpace(c.OAuthServerURL)
	if c.OAuthAccessTokenNeverExpires {
		c.OAuthAccessTokenTTLSeconds = 0
	} else if c.OAuthAccessTokenTTLSeconds == 0 {
		c.OAuthAccessTokenTTLSeconds = defaultOAuthAccessTokenTTLSeconds
	}
	if !c.OAuthAccessTokenNeverExpires && (c.OAuthAccessTokenTTLSeconds < int64(time.Minute/time.Second) || c.OAuthAccessTokenTTLSeconds > maxOAuthAccessTokenTTLSeconds) {
		return fmt.Errorf(
			"AGENTDOCK_OAUTH_ACCESS_TOKEN_TTL must be between 1m and 999999d: %ds",
			c.OAuthAccessTokenTTLSeconds,
		)
	}
	c.RemoteAuthPublicURL = strings.TrimSpace(c.RemoteAuthPublicURL)
	if c.RemoteAuthSessionTTLSeconds == 0 {
		c.RemoteAuthSessionTTLSeconds = defaultRemoteAuthSessionTTLSeconds
	}
	if c.RemoteAuthSessionTTLSeconds < minRemoteAuthSessionTTLSeconds || c.RemoteAuthSessionTTLSeconds > maxRemoteAuthSessionTTLSeconds {
		return fmt.Errorf(
			"AGENTDOCK_REMOTE_AUTH_SESSION_TTL must be between 1m and 720h: %ds",
			c.RemoteAuthSessionTTLSeconds,
		)
	}
	if c.Port == 0 {
		c.Port = 8765
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535: %d", c.Port)
	}
	c.LogLevel = strings.ToLower(strings.TrimSpace(c.LogLevel))
	if c.LogLevel == "" {
		c.LogLevel = "info"
	}
	if c.LogLevel == "warning" {
		c.LogLevel = "warn"
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("unsupported log level %q; expected debug, info, warn, or error", c.LogLevel)
	}
	networks := make([]string, 0, len(c.TrustedProxyCIDRs))
	seenNetworks := map[string]struct{}{}
	for _, raw := range c.TrustedProxyCIDRs {
		_, network, err := net.ParseCIDR(strings.TrimSpace(raw))
		if err != nil {
			return fmt.Errorf("AGENTDOCK_TRUSTED_PROXY_CIDRS contains invalid CIDR %q: %w", raw, err)
		}
		canonical := network.String()
		if _, exists := seenNetworks[canonical]; exists {
			continue
		}
		seenNetworks[canonical] = struct{}{}
		networks = append(networks, canonical)
	}
	c.TrustedProxyCIDRs = networks
	return nil
}

func (c Config) AuthRequired() bool {
	return c.AuthToken != "" || c.OAuthEnabled
}

func (c Config) ValidateAuth() error {
	// stdio 不开放网络监听；HTTP 模式只允许回环地址在无认证下启动。
	// AgentDock 暴露命令和文件写入能力，非回环无认证不是可接受的默认配置。
	if !c.Stdio && !c.AuthRequired() && !isLoopbackBindHost(c.Host) {
		return fmt.Errorf("non-loopback host %q requires AGENTDOCK_AUTH_TOKEN or OAuth", c.Host)
	}
	if err := c.validateRemoteAuth(); err != nil {
		return err
	}
	if !c.OAuthEnabled {
		return nil
	}
	missing := []string{}
	if c.OAuthServerURL == "" {
		missing = append(missing, "AGENTDOCK_SERVER_URL")
	}
	if os.Getenv("AGENTDOCK_OAUTH_PASSWORD") == "" {
		missing = append(missing, "AGENTDOCK_OAUTH_PASSWORD")
	}
	if os.Getenv("AGENTDOCK_OAUTH_TOKEN_SECRET") == "" {
		missing = append(missing, "AGENTDOCK_OAUTH_TOKEN_SECRET")
	}
	if len(missing) > 0 {
		return fmt.Errorf("OAuth enabled by AGENTDOCK_OAUTH_ENABLED but missing required environment variable(s): %s", strings.Join(missing, ", "))
	}
	password := os.Getenv("AGENTDOCK_OAUTH_PASSWORD")
	if len([]rune(password)) < 12 {
		return errors.New("AGENTDOCK_OAUTH_PASSWORD must contain at least 12 characters")
	}
	tokenSecret := os.Getenv("AGENTDOCK_OAUTH_TOKEN_SECRET")
	if len(tokenSecret) < 32 {
		return errors.New("AGENTDOCK_OAUTH_TOKEN_SECRET must contain at least 32 bytes")
	}
	serverURL, err := url.Parse(strings.TrimSpace(c.OAuthServerURL))
	if err != nil || serverURL.Scheme == "" || serverURL.Host == "" {
		return fmt.Errorf("AGENTDOCK_SERVER_URL must be an absolute HTTP(S) URL: %q", c.OAuthServerURL)
	}
	if serverURL.User != nil || serverURL.RawQuery != "" || serverURL.Fragment != "" {
		return fmt.Errorf("AGENTDOCK_SERVER_URL must not contain user info, a query, or a fragment: %q", c.OAuthServerURL)
	}
	if serverURL.Path != "" && serverURL.Path != "/" {
		return fmt.Errorf("AGENTDOCK_SERVER_URL must be an origin without a path: %q", c.OAuthServerURL)
	}
	if serverURL.Scheme == "https" {
		return nil
	}
	if serverURL.Scheme != "http" {
		return fmt.Errorf("AGENTDOCK_SERVER_URL must use https, or http for a loopback host: %q", c.OAuthServerURL)
	}
	hostname := strings.ToLower(serverURL.Hostname())
	if hostname != "localhost" {
		ip := net.ParseIP(hostname)
		if ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("AGENTDOCK_SERVER_URL must use https for non-loopback hosts: %q", c.OAuthServerURL)
		}
	}
	return nil
}

// validateRemoteAuth 校验远程控制台登录的启用条件。
// 默认关闭；开启需要同时满足：足够长的登录口令、已配置的机器凭证（会话请求由
// 控制台代理注入给 runtime API，人类会话本身永远看不到它），合法且可选的公网地址。
func (c Config) validateRemoteAuth() error {
	if !c.RemoteAuthEnabled {
		if c.RemoteAuthPassword != "" {
			return errors.New("AGENTDOCK_REMOTE_AUTH_PASSWORD is set but AGENTDOCK_REMOTE_AUTH_ENABLED is false")
		}
		return nil
	}
	if c.RemoteAuthPassword == "" {
		return errors.New("AGENTDOCK_REMOTE_AUTH_ENABLED requires AGENTDOCK_REMOTE_AUTH_PASSWORD")
	}
	// 前后空白几乎总是 env 文件或 shell 引号带进来的，不会有人真想用它，
	// 而静默 trim 又会让人对着“密码明明对”的失败登录干瞪眼。
	if strings.TrimSpace(c.RemoteAuthPassword) != c.RemoteAuthPassword {
		return errors.New("AGENTDOCK_REMOTE_AUTH_PASSWORD must not begin or end with whitespace")
	}
	if len([]rune(c.RemoteAuthPassword)) < minRemoteAuthPasswordLength {
		return fmt.Errorf("AGENTDOCK_REMOTE_AUTH_PASSWORD must contain at least %d characters", minRemoteAuthPasswordLength)
	}
	if c.AuthToken == "" {
		return errors.New("AGENTDOCK_REMOTE_AUTH_ENABLED requires AGENTDOCK_AUTH_TOKEN: the console injects it into the local runtime API and never exposes it to the browser")
	}
	if c.RemoteAuthSessionTTLSeconds < minRemoteAuthSessionTTLSeconds || c.RemoteAuthSessionTTLSeconds > maxRemoteAuthSessionTTLSeconds {
		return fmt.Errorf(
			"AGENTDOCK_REMOTE_AUTH_SESSION_TTL must be between 1m and 720h: %ds",
			c.RemoteAuthSessionTTLSeconds,
		)
	}
	if c.RemoteAuthPublicURL == "" {
		return nil
	}
	// 公网地址只用于两件事：校验浏览器 Origin 是否同名，以及强制 Secure Cookie。
	publicURL, err := url.Parse(c.RemoteAuthPublicURL)
	if err != nil || publicURL.Scheme == "" || publicURL.Host == "" {
		return fmt.Errorf("AGENTDOCK_REMOTE_AUTH_PUBLIC_URL must be an absolute HTTP(S) URL: %q", c.RemoteAuthPublicURL)
	}
	if publicURL.User != nil || publicURL.RawQuery != "" || publicURL.Fragment != "" {
		return fmt.Errorf("AGENTDOCK_REMOTE_AUTH_PUBLIC_URL must not contain user info, a query, or a fragment: %q", c.RemoteAuthPublicURL)
	}
	if publicURL.Path != "" && publicURL.Path != "/" {
		return fmt.Errorf("AGENTDOCK_REMOTE_AUTH_PUBLIC_URL must be an origin without a path: %q", c.RemoteAuthPublicURL)
	}
	if publicURL.Scheme == "https" {
		return nil
	}
	if publicURL.Scheme != "http" {
		return fmt.Errorf("AGENTDOCK_REMOTE_AUTH_PUBLIC_URL must use https, or http for a loopback host: %q", c.RemoteAuthPublicURL)
	}
	if !isLoopbackBindHost(publicURL.Hostname()) {
		return fmt.Errorf("AGENTDOCK_REMOTE_AUTH_PUBLIC_URL must use https for non-loopback hosts: %q", c.RemoteAuthPublicURL)
	}
	return nil
}

func getenvRemoteAuthSessionTTL(key string, fallback int64) (int64, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	seconds, never, err := parseOAuthAccessTokenTTL(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s as duration: %w", key, err)
	}
	// 控制台会话不支持永不过期：那等于一次登录换永久访问。
	if never {
		return 0, fmt.Errorf("%s does not support \"never\"", key)
	}
	return seconds, nil
}

func isLoopbackBindHost(host string) bool {
	host = strings.TrimSpace(strings.Trim(strings.TrimSpace(host), "[]"))
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func splitCommaSeparated(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if cleaned := strings.TrimSpace(part); cleaned != "" {
			result = append(result, cleaned)
		}
	}
	return result
}

// NormalizeCommaSeparated 把逗号分隔列表归一化成运行期实际使用的形式：去掉每项
// 首尾空格、丢掉空项，再用逗号连接。env 文件保留用户原文，回显和「是否已生效」
// 的判断都要用归一化后的形式，否则重启后两者永远不相等。
func NormalizeCommaSeparated(value string) string {
	return strings.Join(splitCommaSeparated(value), ",")
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getenvInt(key string, fallback int) (int, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s as integer: %w", key, err)
	}
	return parsed, nil
}

func getenvBool(key string, fallback bool) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("parse %s as boolean: %w", key, err)
	}
	return parsed, nil
}

// getenvRTKReadLevel 读取 read_file 的 rtk 过滤档位，缺省为 minimal。
func getenvRTKReadLevel(key string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if value == "" {
		return rtk.DefaultReadLevel, nil
	}
	switch value {
	case rtk.ReadLevelNone, rtk.ReadLevelMinimal, rtk.ReadLevelAggressive:
		return value, nil
	}
	return "", fmt.Errorf("%s 必须是 none/minimal/aggressive", key)
}

func getenvOAuthAccessTokenTTL(key string, fallback int64) (seconds int64, never bool, err error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, false, nil
	}
	seconds, never, err = parseOAuthAccessTokenTTL(value)
	if err != nil {
		return 0, false, fmt.Errorf("parse %s as duration: %w", key, err)
	}
	return seconds, never, nil
}

// ValidateOAuthAccessTokenTTL validates an explicit access-token lifetime using
// the same syntax and bounds as AGENTDOCK_OAUTH_ACCESS_TOKEN_TTL.
func ValidateOAuthAccessTokenTTL(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("value is empty")
	}
	seconds, never, err := parseOAuthAccessTokenTTL(value)
	if err != nil {
		return err
	}
	if !never && (seconds < int64(time.Minute/time.Second) || seconds > maxOAuthAccessTokenTTLSeconds) {
		return fmt.Errorf("value must be between 1m and 999999d: %ds", seconds)
	}
	return nil
}

func parseOAuthAccessTokenTTL(value string) (seconds int64, never bool, err error) {
	value = strings.TrimSpace(value)
	if strings.EqualFold(value, "never") {
		return 0, true, nil
	}
	if strings.HasSuffix(strings.ToLower(value), "d") {
		days, err := strconv.ParseInt(strings.TrimSpace(value[:len(value)-1]), 10, 64)
		if err != nil || days <= 0 || days > maxOAuthAccessTokenTTLSeconds/(24*60*60) {
			return 0, false, fmt.Errorf("invalid day count %q", value)
		}
		return days * 24 * 60 * 60, false, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, false, err
	}
	if parsed%time.Second != 0 {
		return 0, false, errors.New("value must use whole seconds")
	}
	return int64(parsed / time.Second), false, nil
}

func (c *Config) normalizeManualLLM() error {
	if c.ManualLLMPreviewBytes == 0 {
		c.ManualLLMPreviewBytes = defaultManualLLMPreviewBytes
	}
	if c.ManualLLMSliceBytes == 0 {
		c.ManualLLMSliceBytes = defaultManualLLMSliceBytes
	}
	if c.ManualLLMMaxSliceBytes == 0 {
		c.ManualLLMMaxSliceBytes = max(defaultManualLLMMaxSliceBytes, c.ManualLLMSliceBytes)
	}
	if c.ManualLLMWaitMs == 0 {
		c.ManualLLMWaitMs = defaultManualLLMWaitMs
	}
	if c.ManualLLMMaxWaitMs == 0 {
		c.ManualLLMMaxWaitMs = max(defaultManualLLMMaxWaitMs, c.ManualLLMWaitMs)
	}
	if c.ManualLLMMaxPending == 0 {
		c.ManualLLMMaxPending = defaultManualLLMMaxPending
	}
	if c.ManualLLMCacheMaxResponses == 0 {
		c.ManualLLMCacheMaxResponses = defaultManualLLMCacheMaxResponses
	}
	if c.ManualLLMCacheTTLSec == 0 {
		c.ManualLLMCacheTTLSec = defaultManualLLMCacheTTLSec
	}
	if c.ManualLLMKeepaliveMS == 0 {
		c.ManualLLMKeepaliveMS = defaultManualLLMKeepaliveMS
	}
	if c.ManualLLMCacheMaxImageMB == 0 {
		c.ManualLLMCacheMaxImageMB = defaultManualLLMCacheMaxImageMB
	}

	checks := []struct {
		name     string
		val      int
		min, max int
	}{
		{"AGENTDOCK_MANUAL_LLM_PREVIEW_BYTES", c.ManualLLMPreviewBytes, minManualLLMPreviewBytes, maxManualLLMPreviewBytes},
		{"AGENTDOCK_MANUAL_LLM_SLICE_BYTES", c.ManualLLMSliceBytes, minManualLLMSliceBytes, maxManualLLMMaxSliceBytes},
		{"AGENTDOCK_MANUAL_LLM_MAX_SLICE_BYTES", c.ManualLLMMaxSliceBytes, minManualLLMSliceBytes, maxManualLLMMaxSliceBytes},
		{"AGENTDOCK_MANUAL_LLM_WAIT_MS", c.ManualLLMWaitMs, minManualLLMWaitMs, maxManualLLMMaxWaitMs},
		{"AGENTDOCK_MANUAL_LLM_MAX_WAIT_MS", c.ManualLLMMaxWaitMs, minManualLLMWaitMs, maxManualLLMMaxWaitMs},
		{"AGENTDOCK_MANUAL_LLM_MAX_PENDING", c.ManualLLMMaxPending, 1, maxManualLLMMaxPending},
		{"AGENTDOCK_MANUAL_LLM_CACHE_MAX_RESPONSES", c.ManualLLMCacheMaxResponses, minManualLLMCacheMaxResponses, maxManualLLMCacheMaxResponses},
		{"AGENTDOCK_MANUAL_LLM_CACHE_TTL_SEC", c.ManualLLMCacheTTLSec, minManualLLMCacheTTLSec, maxManualLLMCacheTTLSec},
		{"AGENTDOCK_MANUAL_LLM_KEEPALIVE_MS", c.ManualLLMKeepaliveMS, minManualLLMKeepaliveMS, maxManualLLMKeepaliveMS},
		{"AGENTDOCK_MANUAL_LLM_CACHE_MAX_IMAGE_MB", c.ManualLLMCacheMaxImageMB, minManualLLMCacheMaxImageMB, maxManualLLMCacheMaxImageMB},
	}
	for _, chk := range checks {
		if chk.val < chk.min || chk.val > chk.max {
			return fmt.Errorf("%s must be between %d and %d: %d", chk.name, chk.min, chk.max, chk.val)
		}
	}
	if c.ManualLLMSliceBytes > c.ManualLLMMaxSliceBytes {
		return fmt.Errorf("AGENTDOCK_MANUAL_LLM_SLICE_BYTES (%d) cannot exceed AGENTDOCK_MANUAL_LLM_MAX_SLICE_BYTES (%d)", c.ManualLLMSliceBytes, c.ManualLLMMaxSliceBytes)
	}
	if c.ManualLLMWaitMs > c.ManualLLMMaxWaitMs {
		return fmt.Errorf("AGENTDOCK_MANUAL_LLM_WAIT_MS (%d) cannot exceed AGENTDOCK_MANUAL_LLM_MAX_WAIT_MS (%d)", c.ManualLLMWaitMs, c.ManualLLMMaxWaitMs)
	}
	return nil
}

// ParseTokenCountMode parses AGENTDOCK_USAGE_COUNT_MODE (default tiktoken).
func ParseTokenCountMode(value string) (TokenCountMode, error) {
	mode := TokenCountMode(strings.ToLower(strings.TrimSpace(value)))
	if mode == "" {
		return TokenCountModeTiktoken, nil
	}
	switch mode {
	case TokenCountModeTiktoken, TokenCountModeChars:
		return mode, nil
	default:
		return "", fmt.Errorf("unsupported token count mode %q; expected tiktoken or chars", value)
	}
}

func usageCountModeFromEnv() (TokenCountMode, error) {
	mode, err := ParseTokenCountMode(os.Getenv("AGENTDOCK_USAGE_COUNT_MODE"))
	if err != nil {
		return "", fmt.Errorf("AGENTDOCK_USAGE_COUNT_MODE: %w", err)
	}
	return mode, nil
}

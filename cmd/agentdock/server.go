package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/uvwt/agentdock/cmd/agentdock/internal/logx"
	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/desktopcontrol"
	"github.com/uvwt/agentdock/internal/desktopruntime"
	"github.com/uvwt/agentdock/internal/envstore"
	"github.com/uvwt/agentdock/internal/httpx"
	"github.com/uvwt/agentdock/internal/mcp"
	"github.com/uvwt/agentdock/internal/nexusbridge"
	"github.com/uvwt/agentdock/internal/nexusidentity"
	"github.com/uvwt/agentdock/internal/nexusstate"
	"github.com/uvwt/agentdock/internal/publicartifacts"
	"github.com/uvwt/agentdock/internal/selfupdate"
	"github.com/uvwt/agentdock/internal/startupdiag"
)

func runServer(ctx context.Context, args []string, stderr io.Writer) error {
	serverConfigStartedAt := time.Now()
	// 旧 Nexus 环境凭据已被配对身份取代。启动前主动清除，避免废弃密钥
	// 继续留在进程环境并被后续启动的本地工具继承。
	_ = os.Unsetenv("AGENTDOCK_NEXUS_ENDPOINT")
	_ = os.Unsetenv("AGENTDOCK_NEXUS_TOKEN")
	envFilePath, err := loadConfiguredEnvFile(args)
	if err != nil {
		return err
	}
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("agentdock", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.String("env-file", envFilePath, "optional path to agentdock.env configuration file (or AGENTDOCK_ENV_FILE)")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "用法：")
		fmt.Fprintln(stderr, "  agentdock [服务参数]")
		fmt.Fprintln(stderr, "  agentdock --version")
		fmt.Fprintln(stderr, "  agentdock version [--json]")
		fmt.Fprintln(stderr, "  agentdock update [--check]")
		fmt.Fprintln(stderr, "  agentdock service <status|start|stop|restart|autostart> [--runtime-root <目录>]")
		fmt.Fprintln(stderr, "  agentdock tunnel <status|start|stop|restart|regenerate|configure|autostart> [--runtime-root <目录>]")
		fmt.Fprintln(stderr, "  agentdock skill bootstrap --bundle <目录>")
		fmt.Fprintln(stderr, "  agentdock nexus pair --endpoint <URL> --code <配对码> [--name <名称>] [--alias <昵称>] [--agentdock-home <目录>] [--runtime-root <目录>] [--no-restart] [--json]")
		fmt.Fprintln(stderr, "  agentdock nexus status [--json] [--agentdock-home <目录>] [--runtime-root <目录>]")
		fmt.Fprintln(stderr, "  agentdock nexus list [--json] [--agentdock-home <目录>] [--runtime-root <目录>]")
		fmt.Fprintln(stderr, "  agentdock nexus unpair --id <ID> [--endpoint <URL>] [--json] [--agentdock-home <目录>] [--runtime-root <目录>]")
		fmt.Fprintln(stderr, "  agentdock nexus use --id <ID> [--json] [--agentdock-home <目录>] [--runtime-root <目录>]")
		fmt.Fprintln(stderr, "  agentdock install --install-root <目录> [--payload-dir <目录>|--binary <文件>]")
		fmt.Fprintln(stderr, "  agentdock uninstall --install-root <目录>")
		fmt.Fprintln(stderr, "\n服务参数：")
		flags.PrintDefaults()
	}
	flags.StringVar(&cfg.Host, "host", cfg.Host, "HTTP bind host")
	flags.IntVar(&cfg.Port, "port", cfg.Port, "HTTP bind port")
	flags.StringVar(&cfg.LogLevel, "log-level", cfg.LogLevel, "log level: debug, info, warn, error")
	mcpAppsMode := string(cfg.MCPAppsMode)
	flags.StringVar(&mcpAppsMode, "mcp-apps-mode", mcpAppsMode, "chat card mode: full, compact, off")
	usageCountMode := string(cfg.UsageCountMode)
	flags.StringVar(&usageCountMode, "usage-count-mode", usageCountMode, "token estimation mode: tiktoken, chars")
	flags.BoolVar(&cfg.BrowserEnabled, "browser-enabled", cfg.BrowserEnabled, "expose optional browser automation tools")
	flags.BoolVar(&cfg.ManualLLMEnabled, "manual-llm-enabled", cfg.ManualLLMEnabled, "expose manual /v1/responses and /mcp/manual LLM bridge")
	flags.IntVar(&cfg.ManualLLMPreviewBytes, "manual-llm-preview-bytes", cfg.ManualLLMPreviewBytes, "inline message preview byte budget for manual llm_wait(wait)")
	flags.IntVar(&cfg.ManualLLMSliceBytes, "manual-llm-slice-bytes", cfg.ManualLLMSliceBytes, "default UTF-8 byte chunk size for manual llm_wait(history/prompt)")
	flags.IntVar(&cfg.ManualLLMMaxSliceBytes, "manual-llm-max-slice-bytes", cfg.ManualLLMMaxSliceBytes, "maximum UTF-8 byte chunk size for manual llm_wait(history/prompt)")
	flags.IntVar(&cfg.ManualLLMWaitMs, "manual-llm-wait-ms", cfg.ManualLLMWaitMs, "default long-poll milliseconds for manual llm_wait/llm_submit")
	flags.IntVar(&cfg.ManualLLMMaxWaitMs, "manual-llm-max-wait-ms", cfg.ManualLLMMaxWaitMs, "maximum long-poll milliseconds for manual llm_wait/llm_submit")
	flags.IntVar(&cfg.ManualLLMMaxPending, "manual-llm-max-pending", cfg.ManualLLMMaxPending, "maximum queued or in-flight manual /v1/responses turns")
	flags.IntVar(&cfg.ManualLLMCacheMaxResponses, "manual-llm-cache-max-responses", cfg.ManualLLMCacheMaxResponses, "maximum retained completed turns for session/history/branch cache")
	flags.IntVar(&cfg.ManualLLMCacheTTLSec, "manual-llm-cache-ttl-sec", cfg.ManualLLMCacheTTLSec, "completed turn and session cache retention seconds")
	flags.IntVar(&cfg.ManualLLMKeepaliveMS, "manual-llm-keepalive-ms", cfg.ManualLLMKeepaliveMS, "SSE keepalive frame interval milliseconds on manual /v1/responses")
	flags.IntVar(&cfg.ManualLLMCacheMaxImageMB, "manual-llm-cache-max-image-mb", cfg.ManualLLMCacheMaxImageMB, "maximum MiB of completed-turn image payloads retained in memory")
	flags.StringVar(&cfg.BrowserExecutablePath, "browser-executable-path", cfg.BrowserExecutablePath, "optional absolute Chrome, Chromium, or Edge executable path")
	flags.StringVar(&cfg.BrowserCDPURL, "browser-cdp-url", cfg.BrowserCDPURL, "optional existing Chromium CDP endpoint to attach")
	flags.BoolVar(&cfg.BrowserReuseExistingCDP, "browser-reuse-existing-cdp", cfg.BrowserReuseExistingCDP, "discover and reuse a unique local existing CDP browser before launching one")
	flags.BoolVar(&cfg.Stdio, "stdio", cfg.Stdio, "serve JSON-RPC over stdio")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("未知命令或参数：%s", flags.Arg(0))
	}
	parsedMCPAppsMode, err := config.ParseMCPAppsMode(mcpAppsMode)
	if err != nil {
		return err
	}
	cfg.MCPAppsMode = parsedMCPAppsMode
	parsedUsageCountMode, err := config.ParseTokenCountMode(usageCountMode)
	if err != nil {
		return err
	}
	cfg.UsageCountMode = parsedUsageCountMode
	if err := cfg.Normalize(); err != nil {
		return err
	}
	if err := cfg.ValidateAuth(); err != nil {
		return err
	}
	store, identityErr := nexusidentity.Load(nexusidentity.Path(cfg.AgentDockHome))
	if identityErr == nil {
		// Nexus 地址和 Device Token 只来自默认身份，避免环境变量、控制面板与
		// 配对文件形成多套凭据来源和不明确的优先级。其它已配对的 nexus 各自
		// 建立独立连接，但 recall / evolution / task transport 等单地址功能
		// 继续只认这一条默认身份。
		if active, ok := store.ActiveIdentity(); ok {
			cfg.NexusEndpoint = active.Endpoint
			cfg.NexusDeviceToken = active.DeviceToken
		}
	} else if identityErr != nil && !errors.Is(identityErr, os.ErrNotExist) {
		slog.Error("NexusDock device identity ignored", "error", identityErr)
	}
	logx.Setup(cfg.LogLevel, stderr)
	startupdiag.Log(slog.Default(), "core", "server_config", serverConfigStartedAt)

	repairStartedAt := time.Now()
	repairErr := selfupdate.RepairDesktopRuntimeIfNeeded(ctx, stderr)
	if repairErr != nil {
		startupdiag.Log(slog.Default(), "core", "desktop_runtime_repair", repairStartedAt, slog.String("result", "skipped"))
		// Windows v0.7.4 及更早版本只会替换 core。新版 core 启动时尝试补齐同版本控制面板，
		// 失败不应阻断 MCP 服务启动；保留明确日志并在下次启动继续重试。
		slog.Warn("desktop runtime repair skipped", "error", repairErr)
	} else {
		startupdiag.Log(slog.Default(), "core", "desktop_runtime_repair", repairStartedAt, slog.String("result", "ok"))
	}
	slog.Info("server starting", "agentdock_home", cfg.AgentDockHome, "agentdock_default_dir", cfg.AgentDockDefaultDir, "path_model", config.PathModel, "host", cfg.Host, "port", cfg.Port, "stdio", cfg.Stdio, "log_level", cfg.LogLevel, "recall_enabled", cfg.NexusEndpoint != "", "nexus_enabled", cfg.NexusEndpoint != "", "mcp_apps_mode", cfg.MCPAppsMode, "browser_enabled", cfg.BrowserEnabled, "manual_llm_enabled", cfg.ManualLLMEnabled)
	runtimeInitStartedAt := time.Now()
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		startupdiag.Log(slog.Default(), "core", "runtime_init", runtimeInitStartedAt, slog.String("result", "error"))
		return err
	}
	startupdiag.Log(slog.Default(), "core", "runtime_init", runtimeInitStartedAt, slog.String("result", "ok"))
	defer func() {
		if err := runtime.Close(); err != nil {
			slog.Warn("runtime close failed", "error", err)
		}
	}()
	server := mcp.NewServer(runtime, cfg)
	if cfg.Stdio {
		return serveStdio(ctx, server)
	}
	nexusRegistry := nexusstate.DefaultRegistry()
	// 桌面控制端与 `agentdock service status --json` 通过 nexus_connections
	// 读取每条 nexus 的连接状态。连接状态只存在于 Core 进程内
	//（internal/nexusstate 注册表），因此必须在这里注册读取实现。
	desktopruntime.SetNexusConnectionProvider(func() []desktopruntime.NexusConnection {
		return nexusConnections(nexusRegistry)
	})
	serviceCtx, cancelServices := context.WithCancel(ctx)
	var bridgeWG sync.WaitGroup
	defer func() {
		// Bridge 必须先停止接收远程请求并完成 drain，再允许外层 defer 关闭 Runtime。
		cancelServices()
		bridgeWG.Wait()
	}()
	if identityErr == nil && len(store.Identities) > 0 {
		// 每条已配对的 nexus 各起一条桥接连接，互不影响；
		// 连接状态统一汇入进程级注册表，供 Runtime API 与桌面控制端读取。
		artifactStore := publicartifacts.New(cfg.AgentDockHome, cfg.OAuthServerURL, cfg.Port)
		for _, identity := range store.Identities {
			bridgeWG.Add(1)
			go func(identity nexusidentity.Identity) {
				defer bridgeWG.Done()
				nexusbridge.NewClient(identity, server, runtime, artifactStore, nexusRegistry).Run(serviceCtx)
			}(identity)
		}
	}
	runtimeRoot := strings.TrimSpace(os.Getenv("AGENTDOCK_RUNTIME_ROOT"))
	if runtimeRoot == "" {
		return httpx.Serve(serviceCtx, server, runtime, cfg)
	}

	// 桌面控制端点与 HTTP/MCP 服务共享同一生命周期；任一端点异常退出时，
	// 取消另一个端点并返回明确错误，避免后台只剩半套控制面。
	done := make(chan error, 2)
	go func() { done <- httpx.Serve(serviceCtx, server, runtime, cfg) }()
	go func() {
		done <- desktopcontrol.Serve(serviceCtx, runtimeRoot, func(controlCtx context.Context, request desktopcontrol.Request) (any, error) {
			return desktopruntime.DispatchControlRequest(
				controlCtx,
				request,
				desktopruntime.ControlRuntimeStatus{NexusConnected: nexusRegistry.Connected()},
			)
		})
	}()
	err = <-done
	cancelServices()
	<-done
	return err
}
func serveStdio(ctx context.Context, server *mcp.Server) error {
	done := make(chan error, 1)
	go func() { done <- server.ServeStdio(os.Stdin, os.Stdout) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return nil
	}
}

// nexusConnections 把 nexusstate 注册表快照映射成桌面控制端的连接明细。
// 字段与 internal/nexusstate.Entry 一一对应：桌面端按 id 把连接状态映射回具体条目。
func nexusConnections(registry *nexusstate.Registry) []desktopruntime.NexusConnection {
	if registry == nil {
		return []desktopruntime.NexusConnection{}
	}
	entries := registry.Snapshot()
	connections := make([]desktopruntime.NexusConnection, 0, len(entries))
	for _, entry := range entries {
		connections = append(connections, desktopruntime.NexusConnection{
			ID:              entry.ID,
			Endpoint:        entry.Endpoint,
			Connected:       entry.Connected,
			ServerEdition:   entry.ServerEdition,
			ServerVersion:   entry.ServerVersion,
			ProtocolVersion: entry.ProtocolVersion,
			ContractVersion: entry.ContractVersion,
		})
	}
	return connections
}

func loadConfiguredEnvFile(args []string) (string, error) {
	explicit := false
	path := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			i = len(args)
		case arg == "--env-file" || arg == "-env-file":
			if i+1 < len(args) {
				path = strings.TrimSpace(args[i+1])
				explicit = true
				i++
			}
		case strings.HasPrefix(arg, "--env-file="):
			path = strings.TrimSpace(strings.TrimPrefix(arg, "--env-file="))
			explicit = true
		case strings.HasPrefix(arg, "-env-file="):
			path = strings.TrimSpace(strings.TrimPrefix(arg, "-env-file="))
			explicit = true
		}
	}
	if !explicit {
		if envPath := strings.TrimSpace(os.Getenv("AGENTDOCK_ENV_FILE")); envPath != "" {
			path = envPath
			explicit = true
		} else if root := strings.TrimSpace(os.Getenv("AGENTDOCK_RUNTIME_ROOT")); root != "" {
			path = filepath.Join(root, "agentdock.env")
		}
	}
	if path == "" {
		return "", nil
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve env file %q: %w", path, err)
	}
	values, err := envstore.ParseFile(absPath)
	if err != nil {
		if !explicit && errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("load env file %s: %w", absPath, err)
	}
	if err := applyLoadedEnv(absPath, explicit, values); err != nil {
		return "", err
	}
	return absPath, nil
}

func applyLoadedEnv(absPath string, explicit bool, values map[string]string) error {
	for key, value := range values {
		// 显式传入的进程环境优先于配置文件，不覆盖调用方临时覆盖。
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, value); err != nil {
				return fmt.Errorf("set env %s from %s: %w", key, absPath, err)
			}
		}
	}
	if explicit && strings.TrimSpace(os.Getenv("AGENTDOCK_ENV_FILE")) == "" {
		if err := os.Setenv("AGENTDOCK_ENV_FILE", absPath); err != nil {
			return fmt.Errorf("set AGENTDOCK_ENV_FILE=%s: %w", absPath, err)
		}
	}
	return nil
}

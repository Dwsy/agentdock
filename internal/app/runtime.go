package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	acpruntime "github.com/uvwt/agentdock/internal/acp"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/envstore"
	"github.com/uvwt/agentdock/internal/health"
	"github.com/uvwt/agentdock/internal/manualllm"
	mcpclient "github.com/uvwt/agentdock/internal/mcp/client"
	"github.com/uvwt/agentdock/internal/observability"
	pluginruntime "github.com/uvwt/agentdock/internal/plugin"
	"github.com/uvwt/agentdock/internal/publicartifacts"
	"github.com/uvwt/agentdock/internal/resourcelibrary"
	"github.com/uvwt/agentdock/internal/taskstate"
	toolacp "github.com/uvwt/agentdock/internal/tool/acp"
	toolbrowser "github.com/uvwt/agentdock/internal/tool/browser"
	toolcommand "github.com/uvwt/agentdock/internal/tool/command"
	toolcontract "github.com/uvwt/agentdock/internal/tool/contract"
	toolcore "github.com/uvwt/agentdock/internal/tool/core"
	toolfile "github.com/uvwt/agentdock/internal/tool/file"
	toolmcp "github.com/uvwt/agentdock/internal/tool/mcp"
	toolmedia "github.com/uvwt/agentdock/internal/tool/media"
	toolplugin "github.com/uvwt/agentdock/internal/tool/plugin"
	toolrecall "github.com/uvwt/agentdock/internal/tool/recall"
	toolskill "github.com/uvwt/agentdock/internal/tool/skill"
	tooltask "github.com/uvwt/agentdock/internal/tool/task"
	"github.com/uvwt/agentdock/internal/workspace"
)

type Result = toolcore.Result

type Runtime struct {
	cfg            config.Config
	toolNames      []string
	toolValidators map[string]*toolcontract.InputValidator
	toolProfiles   *toolProfileStore
	ws             *workspace.Workspace
	skills         *toolskill.Service
	command        *toolcommand.Service
	files          *toolfile.Service
	dynamicMCP     *toolmcp.Service
	plugins        *toolplugin.Service
	media          *toolmedia.Service
	browser        *toolbrowser.Service
	recall         *toolrecall.Service
	taskTools      *tooltask.Service
	// taskPaths 是任务 → 改过的文件 / 命令目录索引，供按文件路径反查任务。
	taskPaths         *taskstate.PathIndex
	acp               *toolacp.Service
	manualLLMMu       sync.RWMutex
	manualLLMEnabled  bool
	manualLLM         *manualllm.Broker
	onManualLLMChange func()
	// mcpClients 是出站 MCP 调用的唯一入口，隐私保护器挂在它上面。
	mcpClients     *mcpclient.Manager
	observer       *observability.Recorder
	events         *observability.EventBus
	alerts         alertTracker
	traces         *observability.TraceStore
	networkCapture *observability.CaptureStore
	artifacts      publicartifacts.Store
	tracing        *observability.Tracing
	health         *health.Collector
	resourceOnce   sync.Once
	resourceSvc    *resourcelibrary.Service
	resourceErr    error
	lifecycleMu    sync.RWMutex
	commandCtx     context.Context
	commandCancel  context.CancelFunc
	closing        bool
	closeOnce      sync.Once
	closeErr       error
}

func NewRuntime(cfg config.Config) (*Runtime, error) {
	observability.SetTokenCountMode(observability.TokenCountMode(cfg.UsageCountMode))
	toolNames, toolValidators, err := compileAvailableToolContracts(cfg)
	if err != nil {
		return nil, fmt.Errorf("initialize tool contracts: %w", err)
	}
	toolProfiles, err := newToolProfileStore(cfg.AgentDockHome)
	if err != nil {
		return nil, err
	}
	ws, err := workspace.New(cfg.AgentDockDefaultDir)
	if err != nil {
		return nil, err
	}
	envs, err := envstore.New(cfg.AgentDockHome)
	if err != nil {
		return nil, err
	}
	pluginManager, err := pluginruntime.NewManager(cfg.AgentDockHome)
	if err != nil {
		return nil, err
	}
	skills, err := toolskill.New(cfg, ws, envs, pluginManager)
	if err != nil {
		return nil, err
	}
	mcpClients, err := mcpclient.NewManager(cfg.AgentDockHome, envs)
	if err != nil {
		return nil, err
	}
	tasks, err := taskstate.New(filepath.Join(cfg.AgentDockHome, "tasks"))
	if err != nil {
		_ = mcpClients.Close()
		return nil, err
	}
	// 任务→路径索引让「按文件路径找任务」不依赖逐条解压 trace 归档。索引建
	// 不起来（比如 home 只读）时降级为只匹配 project，不阻断 Core 启动。
	taskPaths, pathErr := taskstate.OpenPathIndex(filepath.Join(cfg.AgentDockHome, "state", "task-paths.jsonl"))
	if pathErr != nil {
		slog.Warn("task path index unavailable", "error", pathErr)
		taskPaths = nil
	} else {
		tasks.SetPathIndex(taskPaths)
	}
	commandCtx, commandCancel := context.WithCancel(context.Background())
	runtime := &Runtime{
		cfg: cfg, ws: ws, skills: skills,
		toolNames: toolNames, toolValidators: toolValidators, toolProfiles: toolProfiles,
		observer:   observability.NewRecorder(observability.DefaultRecentCapacity, filepath.Join(cfg.AgentDockHome, "analytics-state.json")),
		events:     observability.NewEventBus(),
		health:     health.NewCollector(),
		taskPaths:  taskPaths,
		commandCtx: commandCtx, commandCancel: commandCancel,
	}
	runtime.command = toolcommand.New(func() config.Config { return runtime.cfg }, ws, envs, func(ctx context.Context, skillRef string) (toolcommand.SkillLease, error) {
		resolved, release, err := skills.Acquire(ctx, skillRef)
		if err != nil {
			return toolcommand.SkillLease{}, err
		}
		var envScope *envstore.Scope
		skillDataDir := ""
		runtimeEnv := map[string]string(nil)
		switch resolved.SourceType {
		case "managed":
			scope := envstore.Scope{Kind: envstore.ScopeSkill, Name: resolved.Name}
			envScope = &scope
			skillDataDir, err = config.SkillDataDir(cfg, resolved.Name)
			if err != nil {
				release()
				return toolcommand.SkillLease{}, fmt.Errorf("resolve managed Skill data directory: %w", err)
			}
		case "plugin":
			scope := envstore.Scope{Kind: envstore.ScopePluginSkill, Plugin: resolved.PluginName, Name: resolved.Name}
			envScope = &scope
			skillDataDir, err = config.PluginSkillDataDir(cfg, resolved.PluginName, resolved.Name)
			if err != nil {
				release()
				return toolcommand.SkillLease{}, fmt.Errorf("resolve Plugin Skill data directory: %w", err)
			}
			pluginDataDir, dataErr := pluginManager.EnsureDataDir(resolved.PluginName)
			if dataErr != nil {
				release()
				return toolcommand.SkillLease{}, fmt.Errorf("prepare Plugin data directory: %w", dataErr)
			}
			runtimeEnv = map[string]string{config.PluginDataDirEnvKey: pluginDataDir}
		}
		return toolcommand.SkillLease{
			Name: resolved.Name, Root: resolved.Root, EnvScope: envScope,
			SkillDataDir: skillDataDir, RuntimeEnv: runtimeEnv, Release: release,
		}, nil
	}, runtime.commandExecutionContext)
	runtime.files = toolfile.New(func() config.Config { return runtime.cfg }, ws, skills.ResolveResource, runtime.command.CommandEnv)
	traces, err := observability.NewTraceStore(observability.TraceOptions{
		Mode:          observability.TraceMode(cfg.TraceMode),
		Root:          filepath.Join(cfg.AgentDockHome, "traces"),
		Retention:     time.Duration(cfg.TraceRetentionDays) * 24 * time.Hour,
		ArchiveAfter:  time.Duration(cfg.TraceArchiveDays) * 24 * time.Hour,
		BufferSize:    cfg.TraceBufferSize,
		FlushInterval: time.Duration(cfg.TraceFlushMS) * time.Millisecond,
		MaxRecords:    cfg.TraceMaxRecords,
	})
	if err != nil {
		_ = runtime.Close()
		return nil, fmt.Errorf("initialize trace store: %w", err)
	}
	runtime.traces = traces
	// HTTP 抓包是独立开关：默认关闭时 store 为 nil，中间件直接透传，
	// 不给每条请求加一层包装。
	runtime.networkCapture = observability.NewCaptureStore(cfg.NetworkCaptureEnabled, cfg.NetworkCaptureMax)
	// 公开文件与 HTTP 服务共用同一目录与签名密钥；store 无内存状态，重复构造安全。
	runtime.artifacts = publicartifacts.New(cfg.AgentDockHome, cfg.OAuthServerURL, cfg.Port)
	if err := runtime.artifacts.EnsureSecret(); err != nil {
		_ = runtime.Close()
		return nil, fmt.Errorf("initialize public artifacts: %w", err)
	}
	runtime.mcpClients = mcpClients
	runtime.dynamicMCP = toolmcp.New(mcpClients, envs)
	if err := runtime.configureMCPOAuthCallbacks(); err != nil {
		_ = runtime.dynamicMCP.Close()
		commandCancel()
		return nil, err
	}
	runtime.plugins = toolplugin.New(cfg, pluginManager, mcpClients, envs, ws)
	if err := runtime.plugins.ReconcileMCP(); err != nil {
		_ = runtime.dynamicMCP.Close()
		commandCancel()
		return nil, fmt.Errorf("initialize Plugin MCP runtime: %w", err)
	}
	runtime.media = toolmedia.New(cfg, ws, runtime.command.InternalCommandEnv)
	runtime.browser = toolbrowser.New(
		toolbrowser.Config{AgentDockHome: cfg.AgentDockHome, ExecutablePath: cfg.BrowserExecutablePath, CDPURL: cfg.BrowserCDPURL, ReuseExistingCDP: cfg.BrowserReuseExistingCDP},
		runtime.media.PublishBrowserScreenshot,
	)
	runtime.recall = toolrecall.New(func() config.Config { return runtime.cfg })
	runtime.taskTools = tooltask.New(func() config.Config { return runtime.cfg }, tasks)
	// 任务状态迁移到事件总线：checkpoint/complete/delete 成功后发布 task 事件。
	runtime.taskTools.SetTaskEventPublisher(runtime.publishTaskEvent)
	runtime.tracing = observability.NewTracing(nil)

	if cfg.ACPEnabled {
		managers := make(map[string]*acpruntime.Manager)
		for _, profile := range cfg.EffectiveACPProfiles() {
			acpEnvironment := make(map[string]string, len(profile.EnvFromEnv))
			for childName, hostName := range profile.EnvFromEnv {
				value, exists := os.LookupEnv(hostName)
				if !exists {
					_ = toolacp.NewMulti(cfg.EffectiveACPDefaultProfile(), managers).Close()
					_ = runtime.Close()
					return nil, fmt.Errorf("required ACP environment variable %s for profile %s is missing", hostName, profile.ID)
				}
				acpEnvironment[childName] = value
			}
			manager, err := acpruntime.NewManager(acpruntime.Options{
				Home:       cfg.AgentDockHome,
				DefaultCWD: cfg.AgentDockDefaultDir,
				Agent: acpruntime.AgentSpec{
					Name: profile.ID, Command: profile.Command, Args: append([]string(nil), profile.Args...), Environment: acpEnvironment,
				},
				MaxConcurrentRuns:  cfg.ACPMaxPrompts,
				InteractionTimeout: time.Duration(cfg.ACPInteractionMS) * time.Millisecond,
			})
			if err != nil {
				_ = toolacp.NewMulti(cfg.EffectiveACPDefaultProfile(), managers).Close()
				_ = runtime.Close()
				return nil, fmt.Errorf("initialize ACP profile %s: %w", profile.ID, err)
			}
			managers[profile.ID] = manager
		}
		runtime.acp = toolacp.NewMulti(cfg.EffectiveACPDefaultProfile(), managers)
	}
	if cfg.ManualLLMEnabled {
		runtime.manualLLMEnabled = true
		runtime.manualLLM = manualllm.NewBrokerWithOptions(runtime.manualLLMOptions())
	}
	runtime.installPrivacyProtector()
	return runtime, nil
}

// installPrivacyProtector 把 broker 的出站参数保护器挂到 MCP 管理器上。隐私未
// 配置（或 broker 不在）时挂 nil，等于不脱敏——与「未启用」的语义一致。
// settings.json 由保护器每次调用时重读，所以控制台切换开关不必重启。
func (r *Runtime) installPrivacyProtector() {
	if r == nil || r.mcpClients == nil {
		return
	}
	var protector mcpclient.ArgumentProtector
	if broker := r.ManualLLM(); broker != nil {
		if live := broker.PrivacyProtector(); live != nil {
			protector = live
		}
	}
	r.mcpClients.SetArgumentProtector(protector)
}

func (r *Runtime) manualLLMOptions() manualllm.Options {
	if r == nil {
		return manualllm.DefaultOptions()
	}
	cfg := r.cfg
	// 隐私引擎随手动推理桥接一起构造：环境变量只给 settings.json 尚未
	// 存在时的初始开关，不能当成引擎是否可用的门槛，否则桥接开着也无法
	// 从控制台开启脱敏。settings.json 一旦存在就以它为准，下一次请求生效。
	privacy := &manualllm.PrivacyOptions{
		StateDir: filepath.Join(cfg.AgentDockHome, "manual-llm-privacy"),
		ModelDir: cfg.ManualLLMPrivacyModelDir,
		Enabled:  cfg.ManualLLMPrivacyEnabled,
	}
	return (manualllm.Options{
		Privacy:               privacy,
		ModelAliases:          cfg.ManualLLMModels,
		PreviewBytes:          cfg.ManualLLMPreviewBytes,
		SliceBytes:            cfg.ManualLLMSliceBytes,
		MaxSliceBytes:         cfg.ManualLLMMaxSliceBytes,
		DefaultWaitMs:         cfg.ManualLLMWaitMs,
		MaxWaitMs:             cfg.ManualLLMMaxWaitMs,
		MaxPendingQueue:       cfg.ManualLLMMaxPending,
		CacheMaxResponses:     cfg.ManualLLMCacheMaxResponses,
		CacheTTL:              time.Duration(cfg.ManualLLMCacheTTLSec) * time.Second,
		KeepaliveInterval:     time.Duration(cfg.ManualLLMKeepaliveMS) * time.Millisecond,
		MaxRetainedImageBytes: int64(cfg.ManualLLMCacheMaxImageMB) * 1024 * 1024,
		TokenCountMode:        observability.TokenCountMode(cfg.UsageCountMode),
	}).Normalized()
}

func (r *Runtime) Config() config.Config           { return r.cfg }
func (r *Runtime) Workspace() *workspace.Workspace { return r.ws }

// ManualLLM returns the live manual LLM broker when enabled, or nil.
func (r *Runtime) ManualLLM() *manualllm.Broker {
	if r == nil {
		return nil
	}
	r.manualLLMMu.RLock()
	defer r.manualLLMMu.RUnlock()
	return r.manualLLM
}

// ManualLLMEnabled reports whether manual LLM bridging is currently active.
func (r *Runtime) ManualLLMEnabled() bool {
	if r == nil {
		return false
	}
	r.manualLLMMu.RLock()
	defer r.manualLLMMu.RUnlock()
	return r.manualLLMEnabled
}

// SetManualLLMChangeHook registers a callback invoked asynchronously whenever
// manual LLM availability changes, allowing NexusBridge to re-handshake tools.
func (r *Runtime) SetManualLLMChangeHook(fn func()) {
	if r == nil {
		return
	}
	r.manualLLMMu.Lock()
	r.onManualLLMChange = fn
	r.manualLLMMu.Unlock()
}

func (r *Runtime) Close() error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		var closeErrors []error
		r.lifecycleMu.Lock()
		r.closing = true
		commandCancel := r.commandCancel
		r.lifecycleMu.Unlock()

		// 先禁止新的 command reservation，并等已经拿到 reservation 的启动流程离开
		// cmd.Start/平台进程控制器建立窗口。此处不能持有 lifecycleMu 等待，否则启动路径
		// 一旦需要读取 Runtime 生命周期状态就会形成锁顺序死锁。
		if r.command != nil {
			r.command.BeginClose()
			if err := r.command.WaitForStarts(); err != nil {
				closeErrors = append(closeErrors, err)
			}
		}
		if commandCancel != nil {
			commandCancel()
		}
		r.manualLLMMu.Lock()
		manualBroker := r.manualLLM
		r.manualLLM = nil
		r.manualLLMEnabled = false
		r.onManualLLMChange = nil
		r.manualLLMMu.Unlock()
		if manualBroker != nil {
			manualBroker.Close()
		}
		if r.acp != nil {
			if err := r.acp.Close(); err != nil {
				closeErrors = append(closeErrors, fmt.Errorf("close ACP runtime: %w", err))
			}
		}
		if r.browser != nil {
			if err := r.browser.Close(); err != nil {
				closeErrors = append(closeErrors, fmt.Errorf("close browser runtime: %w", err))
			}
		}
		if r.command != nil {
			if err := r.command.Close(); err != nil {
				closeErrors = append(closeErrors, err)
			}
		}
		if r.dynamicMCP != nil {
			if err := r.dynamicMCP.Close(); err != nil {
				closeErrors = append(closeErrors, fmt.Errorf("close dynamic MCP clients: %w", err))
			}
		}
		if r.plugins != nil {
			r.plugins.ReleaseMCPLeases()
		}
		if r.events != nil {
			r.events.Close()
		}
		// 优雅退出前补齐节流窗口内未落盘的统计增量。
		if r.observer != nil {
			r.observer.Flush()
		}
		if r.traces != nil {
			if err := r.traces.Close(); err != nil {
				closeErrors = append(closeErrors, fmt.Errorf("close trace store: %w", err))
			}
		}
		r.closeErr = errors.Join(closeErrors...)
	})
	return r.closeErr
}

func (r *Runtime) commandExecutionContext() (context.Context, error) {
	r.lifecycleMu.RLock()
	defer r.lifecycleMu.RUnlock()
	if r.closing || r.commandCtx == nil {
		return nil, toolError("RUNTIME_CLOSING", "AgentDock runtime is shutting down", "runtime")
	}
	return r.commandCtx, nil
}

func (r *Runtime) ToolNames() []string {
	state, _ := r.toolProfiles.snapshot()
	names := make([]string, 0, len(r.toolNames))
	for _, name := range r.toolNames {
		if state.enabled(name) {
			names = append(names, name)
		}
	}
	return names
}

func (r *Runtime) ToolDefinitions() []ToolDefinition {
	return r.toolDefinitions(r.ToolNames())
}

// AvailableToolDefinitions returns the config-available contracts for MCP SDK
// registration. Live profile visibility is applied when serving the list.
func (r *Runtime) AvailableToolDefinitions() []ToolDefinition {
	return r.toolDefinitions(r.toolNames)
}

func (r *Runtime) toolDefinitions(names []string) []ToolDefinition {
	definitions := make([]ToolDefinition, 0, len(names))
	for _, name := range names {
		definition, _ := toolDefinitionForConfig(name, r.cfg)
		definitions = append(definitions, definition)
	}
	return definitions
}

func (r *Runtime) ToolDefinition(name string) (ToolDefinition, bool) {
	if _, available := r.toolValidators[name]; !available {
		return ToolDefinition{}, false
	}
	state, _ := r.toolProfiles.snapshot()
	if !state.enabled(name) {
		return ToolDefinition{}, false
	}
	return toolDefinitionForConfig(name, r.cfg)
}

func (r *Runtime) Call(ctx context.Context, name string, args map[string]any) (result Result, err error) {
	name = toolcommand.CanonicalToolName(name)
	if ctx == nil {
		ctx = context.Background()
	}
	startedAt := time.Now()
	// 先归一化再注册 defer/校验：defer 参数在注册时求值，nil 参数会让 trace
	// 记录成 null，而不是真实的空对象。
	if args == nil {
		args = map[string]any{}
	}
	if rawTaskID, ok := args["task_id"].(string); ok {
		ctx = observability.WithTaskID(ctx, rawTaskID)
	}
	// 强制模式下 schema 把 task_id 列为 required，请求头带的任务 ID 必须补进参数，
	// 否则「用 X-AgentDock-Task 传任务 ID」的调用方会被参数校验挡下。
	if r.cfg.TaskIDRequired && toolAcceptsTaskID(name) {
		if _, ok := args["task_id"].(string); !ok {
			if headerTaskID := observability.TaskIDFromContext(ctx); headerTaskID != "" {
				withTaskID := make(map[string]any, len(args)+1)
				for key, value := range args {
					withTaskID[key] = value
				}
				withTaskID["task_id"] = headerTaskID
				args = withTaskID
			}
		}
	}
	r.observer.BeginTool()
	source := observability.SourceFromContext(ctx)
	parentCtx := ctx
	ctx, span := r.tracing.StartTool(ctx, source)
	defer span.End()
	ctx = observability.WithExecution(ctx, startedAt)
	var fileDiff string
	if name == "file_edit" && r.traces.Mode() != observability.TraceModeOff {
		ctx = toolfile.WithEditDiffCapture(ctx, func(diff string) { fileDiff = diff })
	}
	// observeToolCall 先拿到完整结果（含 UI 文件历史需要的 diff），
	// 再把 file_edit 精简为模型侧契约；defer 后进先出，顺序不能颠倒。
	defer r.compactToolResult(name, &result)
	defer r.observeToolCall(parentCtx, ctx, name, startedAt, args, &result, &err, &fileDiff)

	if _, available := r.toolValidators[name]; available {
		state, _ := r.toolProfiles.snapshot()
		if !state.enabled(name) {
			err = toolErrorDetails("TOOL_DISABLED", "tool is disabled by the active tool selection", "validation", map[string]any{"tool": name})
			return nil, err
		}
	}
	if err = r.requireTaskID(ctx, name, args); err != nil {
		return nil, err
	}
	if err = r.validateToolArguments(name, args); err != nil {
		return nil, err
	}
	spec, ok := toolSpecByName(name)
	if !ok || spec.Handler == nil {
		err = toolErrorDetails("UNKNOWN_TOOL", "tool has no handler", "validation", map[string]any{"tool": name})
		return nil, err
	}
	result, err = spec.Handler(ctx, r, args)
	if err == nil {
		r.attachCodeRunHint(ctx, name, &result)
	}
	return result, err
}

// compactToolResult 把 file_edit 的完整进程内结果压缩为模型侧返回：
// 成功与否 + 路径/计数，diff 正文只保留在 observeToolCall 的历史记录里。
func (r *Runtime) compactToolResult(name string, result *Result) {
	if name != "file_edit" || result == nil || *result == nil {
		return
	}
	full := *result
	if _, failed := full["error"]; failed {
		return
	}
	*result = toolfile.CompactEditResult(full)
}

// requireTaskID 在强制模式下拦截没有任务 ID 的调用。
//
// 任务 ID 缺失的调用在任务矩阵与调用追踪里都没有归属，宁可当场失败并告诉模型
// 「先 task_create 再带上 task_id」，也不要留下一条查不到来源的调用记录。
// 任务 ID 可以来自工具参数，也可以来自 X-AgentDock-Task 请求头。
func (r *Runtime) requireTaskID(ctx context.Context, name string, args map[string]any) error {
	if !r.cfg.TaskIDRequired || !toolAcceptsTaskID(name) {
		return nil
	}
	if taskID, ok := args["task_id"].(string); ok && strings.TrimSpace(taskID) != "" {
		return nil
	}
	if observability.TaskIDFromContext(ctx) != "" {
		return nil
	}
	return toolErrorDetails(
		"TASK_ID_REQUIRED",
		"task_id is required: call task_create first, then pass the returned task_id in this call",
		"validation",
		map[string]any{
			"tool": name,
			"hint": "call task_create to obtain a task_id, then repeat this call with task_id",
		},
	)
}

func (r *Runtime) validateToolArguments(name string, args map[string]any) error {
	validator, available := r.toolValidators[name]
	if !available {
		return toolErrorDetails("UNKNOWN_TOOL", "tool is not available", "validation", map[string]any{"tool": name})
	}
	if args == nil {
		args = map[string]any{}
	}
	if err := validator.Validate(args); err != nil {
		return toolErrorDetails(
			"INVALID_ARGUMENT",
			"tool arguments do not match the declared input schema",
			"validation",
			map[string]any{"tool": name, "reason": toolcontract.CompactValidationError(err)},
		)
	}
	return nil
}

package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/uvwt/agentdock/internal/buildinfo"
	"github.com/uvwt/agentdock/internal/config"
	"github.com/uvwt/agentdock/internal/health"
	mcpclient "github.com/uvwt/agentdock/internal/mcp/client"
	"github.com/uvwt/agentdock/internal/observability"
	"github.com/uvwt/agentdock/internal/taskstate"
	toolmcp "github.com/uvwt/agentdock/internal/tool/mcp"
	toolplugin "github.com/uvwt/agentdock/internal/tool/plugin"
)

const runtimeAPISource = "agentdock-api"

// RuntimeAPISource 导出给传输层：runtimeapi 需要在自己包装的响应里
// 填同一个 source 值，避免两处硬编码字符串漂移。
const RuntimeAPISource = runtimeAPISource

func (r *Runtime) RuntimeStatus() Result {
	tools := r.ToolNames()
	// Memory 能力由 Nexus 端点承载，两个开关保持同一来源，避免控制台出现
	// 互相矛盾的“Memory 开启、Nexus 关闭”。
	nexusEnabled := strings.TrimSpace(r.cfg.NexusEndpoint) != ""
	return Result{
		"ok":                    true,
		"source":                runtimeAPISource,
		"generated_at":          time.Now().UTC(),
		"service":               config.ServerName,
		"version":               buildinfo.Version,
		"agentdock_home":        r.cfg.AgentDockHome,
		"agentdock_default_dir": r.cfg.AgentDockDefaultDir,
		"path_model":            config.PathModel,
		"auth_enabled":          r.cfg.AuthRequired(),
		"browser_enabled":       r.cfg.BrowserEnabled,
		"manual_llm_enabled":    r.ManualLLMEnabled(),
		"memory_enabled":        nexusEnabled,
		"nexus_enabled":         nexusEnabled,
		"tool_count":            len(tools),
		"tools":                 tools,
	}
}

func (r *Runtime) RuntimeAnalytics() Result {
	snapshot := r.observer.Snapshot()
	return Result{
		"ok":                         true,
		"source":                     runtimeAPISource,
		"started_at":                 snapshot.StartedAt,
		"generated_at":               snapshot.GeneratedAt,
		"local_date":                 snapshot.GeneratedAt.Local().Format(time.DateOnly),
		"recent_capacity":            snapshot.RecentCapacity,
		"window_minutes":             snapshot.WindowMinutes,
		"window_history_minutes":     snapshot.WindowHistoryMinutes,
		"window_capacity":            snapshot.WindowCapacity,
		"window_limited":             snapshot.WindowLimited,
		"window_calls":               snapshot.WindowCalls,
		"total_calls":                snapshot.TotalCalls,
		"total_errors":               snapshot.TotalErrors,
		"active_calls":               snapshot.ActiveCalls,
		"total_insertions":           snapshot.TotalInsertions,
		"total_deletions":            snapshot.TotalDeletions,
		"total_input_tokens":         snapshot.TotalInputTokens,
		"total_output_tokens":        snapshot.TotalOutputTokens,
		"total_input_bytes":          snapshot.TotalInputBytes,
		"total_output_bytes":         snapshot.TotalOutputBytes,
		"byte_measurement":           "serialized_json",
		"token_window_seconds":       snapshot.TokenWindowSeconds,
		"token_segment_started_at":   snapshot.TokenSegmentStartedAt,
		"window_input_tokens":        snapshot.WindowInputTokens,
		"window_output_tokens":       snapshot.WindowOutputTokens,
		"daily_token_retention_days": snapshot.DailyTokenRetentionDays,
		"daily_tokens":               snapshot.DailyTokens,
		"totals_restored":            snapshot.TotalsRestored,
		"tool_stats":                 snapshot.ToolStats,
		"recent_calls":               snapshot.RecentCalls,
		"process":                    snapshot.Process,
	}
}

// RuntimeCallAnalytics returns call metrics and the requested page of matching calls.
func (r *Runtime) RuntimeCallAnalytics(query observability.CallAnalyticsQuery) Result {
	snapshot := r.observer.CallAnalytics(query)
	result := Result{
		"ok":                     true,
		"source":                 runtimeAPISource,
		"window":                 snapshot.Window,
		"byte_measurement":       "serialized_json",
		"stage_byte_attribution": "parent_call_once_per_stage",
		"totals":                 snapshot.Totals,
		"buckets":                snapshot.Buckets,
		"by_tool":                snapshot.ByTool,
		"by_source":              snapshot.BySource,
		"by_client":              snapshot.ByClient,
		"by_task":                snapshot.ByTask,
		"by_error":               snapshot.ByError,
		"by_stage":               snapshot.ByStage,
		"facets":                 snapshot.Facets,
		"calls":                  snapshot.Calls,
	}
	if snapshot.Page != nil {
		result["pagination"] = snapshot.Page
	}
	return result
}

// RuntimeDiagnostics 只暴露最近调用的零 Payload 投影，供 Nexus 按需远程排障。
// 本地 analytics 的进程指标与聚合统计不进入跨节点契约。
func (r *Runtime) RuntimeDiagnostics() Result {
	return Result{
		"ok":           true,
		"source":       runtimeAPISource,
		"recent_calls": observability.ProjectDiagnostics(r.observer.RecentCalls()),
	}
}

// RuntimeHealth 按需采集宿主机健康快照（10s 本地内存缓存 + singleflight 防击穿 + 2s 采样硬超时）。
// 采集失败或超时直接返回结构化错误，供控制面与前端优雅降级，不影响心跳保活链路。
func (r *Runtime) RuntimeHealth(ctx context.Context, force bool) (Result, error) {
	collector := r.health
	if collector == nil {
		collector = health.NewCollector()
	}
	snapshot, err := collector.Snapshot(ctx, force)
	if err != nil {
		if errors.Is(err, health.ErrTimeout) || errors.Is(err, context.DeadlineExceeded) {
			return nil, &ToolError{
				Code:      "HEALTH_TIMEOUT",
				Message:   "health snapshot timed out",
				Category:  "timeout",
				Retryable: true,
			}
		}
		return nil, &ToolError{
			Code:      "HEALTH_COLLECTION_FAILED",
			Message:   fmt.Sprintf("collect health snapshot: %v", err),
			Category:  "internal",
			Retryable: true,
		}
	}
	result := Result{
		"ok":             true,
		"source":         runtimeAPISource,
		"os":             snapshot.OS,
		"cpu_percent":    snapshot.CPUPercent,
		"memory":         snapshot.Memory,
		"disk":           snapshot.Disk,
		"uptime_seconds": snapshot.UptimeSeconds,
		"collected_at":   snapshot.CollectedAt.UTC().Format(time.RFC3339),
		"cached":         snapshot.Cached,
	}
	if snapshot.Load != nil {
		result["load"] = snapshot.Load
	}
	return result, nil
}

// RuntimeOverview 是 Nexus/NexusDock Cloud 的轻量控制面投影。
// 这里直接统计本地索引，不能调用 RuntimeSkills 等明细接口，否则一个概览请求
// 会重新触发 Skill 包校验、digest 和文件遍历，远程链路仍会被本地扫描拖慢。
func (r *Runtime) RuntimeOverview() (Result, error) {
	return r.RuntimeOverviewContext(context.Background())
}

func (r *Runtime) RuntimeOverviewContext(ctx context.Context) (Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tasks, err := r.taskTools.RuntimeOverviewContext(ctx)
	if err != nil {
		return nil, err
	}
	skillCount, err := r.skills.RuntimeCount()
	if err != nil {
		return nil, err
	}
	pluginCount, pluginErr := r.plugins.RuntimeCount()
	return Result{
		"ok":           true,
		"source":       runtimeAPISource,
		"generated_at": time.Now().UTC(),
		"tasks":        tasks,
		"skills":       map[string]any{"count": skillCount},
		"plugins":      map[string]any{"count": pluginCount, "available": pluginErr == nil},
		"mcp":          map[string]any{"count": r.dynamicMCP.RuntimeCount()},
	}, nil
}

func (r *Runtime) RuntimeSkills() (Result, error) {
	return r.RuntimeSkillsContext(context.Background())
}

func (r *Runtime) RuntimeSkillsContext(ctx context.Context) (Result, error) {
	return r.skills.RuntimeSkillsContext(ctx)
}

func (r *Runtime) RuntimeSkill(skill string) (Result, error) {
	return r.skills.RuntimeSkill(skill)
}

func (r *Runtime) RuntimeSkillFiles(skill string) (Result, error) {
	return r.skills.RuntimeSkillFiles(skill)
}

func (r *Runtime) RuntimeSkillFile(skill, relativePath string) (Result, error) {
	return r.skills.RuntimeSkillFile(skill, relativePath)
}

func (r *Runtime) RuntimePlugins(ctx context.Context) (Result, error) {
	result, err := r.plugins.RuntimeList()
	if err != nil {
		return nil, err
	}
	result["ok"] = true
	result["source"] = runtimeAPISource
	return result, nil
}

func (r *Runtime) RuntimePlugin(ctx context.Context, name string) (Result, error) {
	return r.runtimePluginManage(ctx, map[string]any{"action": "inspect", "name": name})
}

// RuntimePluginManage exposes the Plugin tool’s review and lifecycle operations.
func (r *Runtime) RuntimePluginManage(ctx context.Context, args map[string]any) (Result, error) {
	return r.runtimePluginManage(ctx, args)
}

func (r *Runtime) runtimePluginManage(ctx context.Context, args map[string]any) (Result, error) {
	if err := r.validateToolArguments(toolplugin.ToolManage, args); err != nil {
		return nil, err
	}
	var request toolplugin.ManageRequest
	if err := decodeToolInput(toolplugin.ToolManage, args, &request); err != nil {
		return nil, err
	}
	result, err := r.plugins.ManageFromWorkspace(ctx, request)
	if err != nil {
		return nil, err
	}
	result["ok"] = true
	result["source"] = runtimeAPISource
	return result, nil
}

func (r *Runtime) RuntimeTasks(status string, limit int) (Result, error) {
	return r.RuntimeTasksContext(context.Background(), status, limit)
}

func (r *Runtime) RuntimeTasksContext(ctx context.Context, status string, limit int) (Result, error) {
	return r.taskTools.RuntimeTasksContext(ctx, status, limit)
}

// RuntimeTaskListContext 供 Web 控制台按关键词 / 路径过滤任务列表。
func (r *Runtime) RuntimeTaskListContext(ctx context.Context, filter taskstate.ListFilter) (Result, error) {
	return r.taskTools.RuntimeTaskListContext(ctx, filter)
}

func (r *Runtime) RuntimeTask(id string) (Result, error) {
	return r.taskTools.RuntimeTask(id)
}

func (r *Runtime) RuntimeTaskDelete(id string) (Result, error) {
	return r.taskTools.RuntimeTaskDelete(id)
}

// RuntimeTaskAction 转发任务写操作到任务服务：状态机与校验只在 taskstate
// 存在一份，这里不重新解释 action 语义。
func (r *Runtime) RuntimeTaskAction(id string, body []byte) (Result, error) {
	return r.taskTools.RuntimeTaskAction(id, body)
}

func (r *Runtime) RuntimeCapabilities(ctx context.Context, refresh bool) (Result, error) {
	result, err := r.AgentDockContext(ctx)
	if err != nil {
		return nil, err
	}
	result["source"] = runtimeAPISource
	return result, nil
}

func (r *Runtime) RuntimeMCPServers(ctx context.Context) (Result, error) {
	return r.runtimeMCPManage(ctx, map[string]any{"action": "list"})
}

func (r *Runtime) RuntimeMCPServer(ctx context.Context, name string) (Result, error) {
	result, err := r.runtimeMCPManage(ctx, map[string]any{"action": "inspect", "name": name})
	if err != nil {
		return nil, err
	}
	cfg := result["config"].(mcpclient.ServerConfig)
	// These maps were validated by the registry and contain variable names only.
	// Keep header names as values so the Dashboard can keep redacting credential keys.
	result["header_bindings"] = runtimeMCPBindings(cfg.HeaderEnv)
	result["env_bindings"] = runtimeMCPBindings(cfg.EnvFromEnv)
	return result, nil
}

type runtimeMCPBinding struct {
	Target   string `json:"target"`
	Variable string `json:"variable"`
}

func runtimeMCPBindings(bindings map[string]string) []runtimeMCPBinding {
	items := make([]runtimeMCPBinding, 0, len(bindings))
	for target, variable := range bindings {
		items = append(items, runtimeMCPBinding{Target: target, Variable: variable})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Target < items[j].Target })
	return items
}

func (r *Runtime) RuntimeMCPManage(ctx context.Context, args map[string]any) (Result, error) {
	return r.runtimeMCPManage(ctx, args)
}

func (r *Runtime) runtimeMCPManage(ctx context.Context, args map[string]any) (Result, error) {
	if err := r.validateToolArguments(toolmcp.ToolManage, args); err != nil {
		return nil, err
	}
	var request toolmcp.ManageRequest
	if err := decodeToolInput("mcp_manage", args, &request); err != nil {
		return nil, err
	}
	result, err := r.dynamicMCP.Manage(ctx, request)
	if err != nil {
		return nil, err
	}
	result["ok"] = true
	result["source"] = runtimeAPISource
	return result, nil
}

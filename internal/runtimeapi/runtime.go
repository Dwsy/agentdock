package runtimeapi

import (
	"context"
	"encoding/json"
	"net/url"
	"os"

	"github.com/uvwt/agentdock/internal/app"
	"github.com/uvwt/agentdock/internal/manualllm"
	"github.com/uvwt/agentdock/internal/mcp/oauthclient"
	"github.com/uvwt/agentdock/internal/observability"
	"github.com/uvwt/agentdock/internal/publicartifacts"
	"github.com/uvwt/agentdock/internal/taskstate"
)

// Runtime 定义 Runtime API 路由真正需要的应用能力。
// HTTP、Nexus Bridge 等传输层都只依赖这份传输无关契约。
type Runtime interface {
	RuntimeStatus() app.Result
	RuntimeAnalytics() app.Result
	RuntimeOverview() (app.Result, error)
	RuntimeSkills() (app.Result, error)
	RuntimeSkill(skill string) (app.Result, error)
	RuntimeSkillFiles(skill string) (app.Result, error)
	RuntimeSkillFile(skill, path string) (app.Result, error)
	RuntimePlugins(context.Context) (app.Result, error)
	RuntimePlugin(context.Context, string) (app.Result, error)
	RuntimeTasks(status string, limit int) (app.Result, error)
	RuntimeTask(id string) (app.Result, error)
	RuntimeTaskDelete(id string) (app.Result, error)
	RuntimeCapabilities(context.Context, bool) (app.Result, error)
	RuntimeMCPServers(context.Context) (app.Result, error)
	RuntimeMCPServer(context.Context, string) (app.Result, error)
	RuntimeMCPManage(context.Context, map[string]any) (app.Result, error)
}

// CallAnalyticsRuntime is an optional read-only capability for windowed call analytics.
type CallAnalyticsRuntime interface {
	RuntimeCallAnalytics(observability.CallAnalyticsQuery) app.Result
}

// CallAnalyticsPath is the Runtime API route used by the call analytics dashboard.
const CallAnalyticsPath = "/internal/runtime/analytics/calls"

// MCPOAuthRuntime 是可选能力：只有支持 Remote MCP OAuth 的 Runtime 才实现。
// 保持它独立于 Runtime 主接口，避免 callback relay 把所有测试替身和只读调用方一起扩展。
// DiagnosticsRuntime 是增量只读能力。保持它独立于 Runtime 主接口，
// 让旧实现或测试替身能明确返回“不支持”，而不是被迫实现空方法。
type DiagnosticsRuntime interface {
	RuntimeDiagnostics() app.Result
}

// HealthRuntime 是增量只读能力：按需返回节点健康快照。
// 保持它独立于 Runtime 主接口，让旧实现或测试替身明确返回“不支持”，避免强迫所有替身实现空方法。
type HealthRuntime interface {
	RuntimeHealth(ctx context.Context, force bool) (app.Result, error)
}

// CatalogRuntime 是桌面控制面板的只读能力：工具定义与规则扫描结果。
// 它不参与 MCP 工具契约，也不从 Nexus 暴露。
type CatalogRuntime interface {
	RuntimeCatalog(context.Context) (app.Result, error)
}

// TraceRuntime 是可选的可观测能力；trace 关闭时实现仍返回 mode=off。
// 查询条件用 observability.TraceQuery 结构携带，让 list 摘要视图和后续过滤
// 条件可以增量扩展，不再给每个传输层重复改一遍参数列表。
type TraceRuntime interface {
	RuntimeTraces(observability.TraceQuery) (app.Result, error)
}

// TraceDetailRuntime 是 trace 详情能力：列表只带摘要，选中记录后按 ID 拉取
// 完整预览；full=true 时再附带旁路全文副本。独立于 TraceRuntime，旧实现可以
// 明确报“不支持”而不是返回空记录。
type TraceDetailRuntime interface {
	RuntimeTraceDetail(id uint64, full bool) (app.Result, error)
}

// TraceImageRuntime 是按需读取 trace 图片 sidecar 的只读能力，独立于文本详情接口。
type TraceImageRuntime interface {
	RuntimeTraceImage(id uint64) (app.Result, error)
}

// FileChangeRuntime 是 trace 之上的文件历史投影，供控制面板构建目录树。
type FileChangeRuntime interface {
	RuntimeFileChanges(query string, limit int) (app.Result, error)
}

// FileChangeSummaryRuntime is the optional file-change metadata view for the Web dashboard.
type FileChangeSummaryRuntime interface {
	RuntimeFileChangeSummaries(query string) (app.Result, error)
}

// CaptureSource 是网络抓包环的持有者。采集器（HTTP 中间件、Nexus 桥接）与
// 查询 API 必须共用同一实例，否则面板看到的不是自己抓到的流量。
type CaptureSource interface {
	NetworkCapture() *observability.CaptureStore
}

// NetworkRuntime 是网络抓包面板的只读列表能力；采集关闭时实现仍返回
// enabled=false。过滤条件沿用 observability.CaptureQuery，与 trace 同理：
// 不给每个传输层重复改一遍参数列表。
type NetworkRuntime interface {
	RuntimeNetwork(observability.CaptureQuery) (app.Result, error)
}

// NetworkDetailRuntime 是抓包详情能力：列表只带摘要，选中记录后按 ID 拉取
// 完整 header 与 body。独立于列表能力，旧实现可以明确报“不支持”。
type NetworkDetailRuntime interface {
	RuntimeNetworkDetail(id uint64) (app.Result, error)
}

// NetworkClearRuntime 是抓包清空能力：只清内存环。
type NetworkClearRuntime interface {
	RuntimeNetworkClear() (app.Result, error)
}

// ArtifactRuntime 是公开文件发布记录的只读列表。
type ArtifactRuntime interface {
	RuntimeArtifacts(context.Context) (app.Result, error)
}

// ArtifactManageRuntime 是发布物写操作能力：撤销与延期。
// 与只读的 ArtifactRuntime 分开，让旧实现明确不支持写操作，
// 而不是被迫实现空方法把删除解释成空操作。
type ArtifactManageRuntime interface {
	RuntimeArtifactRevoke(id string) (app.Result, error)
	RuntimeArtifactExtend(id string, hours int) (app.Result, error)
}

// ArtifactPublishRuntime 是从控制面主动发布文件的可选写能力。
type ArtifactPublishRuntime interface {
	RuntimeArtifactPublish(context.Context, app.ArtifactPublishInput) (app.Result, error)
}

// ArtifactNexusLinkRuntime makes a share link without exposing the Core HTTP origin.
type ArtifactNexusLinkRuntime interface {
	RuntimeArtifactNexusLink(context.Context, string) (app.Result, error)
}

// ArtifactContentRuntime 按只读文件流打开未过期的发布物，供本机控制台预览与下载。
type ArtifactContentRuntime interface {
	RuntimeArtifactOpen(id string) (publicartifacts.Metadata, *os.File, error)
}

// TraceExportRuntime 是 trace 导出能力：按与查询相同的过滤语义输出
// JSON/CSV 文本，附带内容类型与建议文件名。
type TraceExportRuntime interface {
	RuntimeTracesExport(format, query, tool, source, status string, limit int) (body []byte, contentType string, filename string, err error)
}

// TraceClearRuntime 是 trace 清空能力：清内存索引与磁盘保留文件。
type TraceClearRuntime interface {
	RuntimeTracesClear() (app.Result, error)
}

type MCPOAuthRuntime interface {
	RuntimeMCPOAuthCallback(context.Context, oauthclient.CallbackResult) error
}

// TaskActivityRuntime 是任务活动聚合能力：从 trace 投影单个任务的调用与文件变更。
// trace 关闭时实现仍返回 mode=off，不视为错误。
type TaskActivityRuntime interface {
	RuntimeTaskActivity(id string) (app.Result, error)
}

// TaskActionRuntime 是任务写操作能力。正文保持为原始 JSON，与
// ResourceLibraryRuntime 同理由：避免 app 为了实现接口反过来导入 runtimeapi。
type TaskActionRuntime interface {
	RuntimeTaskAction(id string, body []byte) (app.Result, error)
}

// AlertRuntime 是阈值告警能力：惰性评估当前活跃告警与进程内去重表。
type AlertRuntime interface {
	RuntimeAlerts() (app.Result, error)
}

// ContextAlertRuntime, ContextOverviewRuntime, ContextTasksRuntime, and ContextSkillsRuntime
// allow handlers to propagate request cancellation without breaking existing stub implementations.
type ContextAlertRuntime interface {
	RuntimeAlertsContext(context.Context) (app.Result, error)
}

type ContextOverviewRuntime interface {
	RuntimeOverviewContext(context.Context) (app.Result, error)
}

type ContextTasksRuntime interface {
	RuntimeTasksContext(context.Context, string, int) (app.Result, error)
}

// TaskSearchRuntime 让任务列表支持关键词 / 路径过滤。未实现时退回
// ContextTasksRuntime 的 status + limit 行为。
type TaskSearchRuntime interface {
	RuntimeTaskListContext(context.Context, taskstate.ListFilter) (app.Result, error)
}

type ContextSkillsRuntime interface {
	RuntimeSkillsContext(context.Context) (app.Result, error)
}

// EventStreamRuntime 是 SSE 事件流能力：返回进程内事件订阅通道。
// 流式响应无法装进 Dispatch 的 map 返回值，由 HTTP 传输直接写流；
// 其它传输拿不到该能力时应明确报“不支持”。
type EventStreamRuntime interface {
	RuntimeEventsSubscribe(ctx context.Context) <-chan observability.Event
}

// NexusOAuthCallbackRuntime 由节点 Bridge 在握手后提供 Nexus 公网 callback origin。
type NexusOAuthCallbackRuntime interface {
	SetNexusOAuthCallback(publicURL, nodeID string) error
}

// ResourceLibraryRuntime 是可选能力。旧 Runtime 不实现它时，资源库路由失败关闭，
// 不能把“未声明”解释成允许远程安装。
// 参数保持为方法和正文，避免 app 为了实现接口反过来导入 runtimeapi。
type ResourceLibraryRuntime interface {
	RuntimeResourceLibrary(context.Context, string, []byte) (app.Result, error)
}

const ResourceLibraryPath = "/internal/runtime/resource-library"
const HealthPath = "/internal/runtime/health"

// PluginManageRuntime is the optional Plugin management capability.
type PluginManageRuntime interface {
	RuntimePluginManage(context.Context, map[string]any) (app.Result, error)
}

// ToolProfilesPath is the configuration endpoint for built-in MCP tool selection.
const ToolProfilesPath = "/internal/runtime/config/tool-profiles"

// ToolProfilesRuntime is the optional built-in tool profile management capability.
type ToolProfilesRuntime interface {
	RuntimeToolProfiles(ctx context.Context, body []byte, update bool) (app.Result, error)
}

// ConfigRuntime 是可选的只读 Web 控制台配置能力。独立于 Runtime 主接口，
// 避免所有测试替身被迫实现配置读写（含重启这种副作用操作）。
type ConfigRuntime interface {
	RuntimeConfig() app.Result
	RuntimeConfigUpdate(map[string]string) (app.Result, error)
	RuntimeConfigRestart(context.Context) (app.Result, error)
}

// RemoteAccessRuntime 是可选的远程访问管理能力（token 轮换、Nexus 配对、
// Cloudflare Tunnel 配置）。与 ConfigRuntime 同样独立成接口：密钥类写入是
// 显式契约，不进 editableConfigKeys 白名单；状态读取永不回显密钥值。
// Nexus 相关能力覆盖可链接多个 nexus：配对新增、解绑移除、设为默认切换 active。
type RemoteAccessRuntime interface {
	RuntimeRemoteAccess(context.Context) app.Result
	RuntimeRemoteTokenUpdate(token string) (app.Result, error)
	RuntimeNexusPair(ctx context.Context, endpoint, code, name, alias string) (app.Result, error)
	RuntimeNexusUnpair(ctx context.Context, id string) (app.Result, error)
	RuntimeNexusSetActive(ctx context.Context, id string) (app.Result, error)
	RuntimeTunnelConfigure(ctx context.Context, mode, serverURL, tunnelToken string) (app.Result, error)
}

// ManualLLMRuntime is an optional Runtime capability exposing the manual LLM queue,
// live enable/disable toggle, and cancellation actions to the runtime API and dashboard.
type ManualLLMRuntime interface {
	RuntimeManualLLMQueue() app.Result
	RuntimeManualLLMCancel(requestID, reason string) (app.Result, error)
	RuntimeManualLLMToggle(enabled, persist bool) (app.Result, error)
}

// PrivacyRuntime 是可选的隐私脱敏控制能力：总览、设置更新、遮罩预览、密钥
// 轮换和脱敏记录。与 ManualLLMRuntime 一样独立成接口，让只读替身不必实现
// 密钥轮换这种副作用操作。正文解析留在 dispatch，应用层只接收已解析的参数。
type PrivacyRuntime interface {
	RuntimePrivacy(context.Context) app.Result
	RuntimePrivacyUpdate(context.Context, app.PrivacyUpdateRequest) (app.Result, error)
	RuntimePrivacyPreview(ctx context.Context, action, text string, persist bool) (app.Result, error)
	RuntimePrivacyDownload(ctx context.Context, action string) (app.Result, error)
	RuntimePrivacyRotate(context.Context) (app.Result, error)
	RuntimePrivacyRecords(limit int) (app.Result, error)
	RuntimePrivacyClearRecords() (app.Result, error)
}

// TmpFilesRuntime 是 tmp 文件柜能力：列目录直下普通文件、文本预览、
// 单删与过期外挂批量清理。独立于 Runtime 主接口：文件柜是控制面运维
// 动作，旧实现/测试替身明确报「不支持」即可。
type TmpFilesRuntime interface {
	RuntimeTmpFiles(context.Context) (app.Result, error)
	RuntimeTmpFilePreview(name string) (app.Result, error)
	RuntimeTmpFileDelete(name string) (app.Result, error)
	RuntimeTmpFileCleanupExpired(context.Context) (app.Result, error)
}

const (
	// TmpFilesPath 是文件柜列表（GET）与单删（DELETE ?name=）的共用路由。
	TmpFilesPath = "/internal/runtime/tmp-files"
	// TmpFilePreviewPath 是文本预览（GET ?name=）。
	TmpFilePreviewPath = "/internal/runtime/tmp-files/preview"
	// TmpFileCleanupExpiredPath 是「删除已过期命令外挂」批量动作（POST）。
	TmpFileCleanupExpiredPath = "/internal/runtime/tmp-files/cleanup-expired"
)

const (
	// PrivacyPath 是隐私总览（GET）与设置更新（POST）的共用路由。
	PrivacyPath = "/internal/runtime/privacy"
	// PrivacyPreviewPath 只算不落盘的遮罩/还原预览。
	PrivacyPreviewPath = "/internal/runtime/privacy/preview"
	// PrivacyRotatePath 立即轮换全局密钥。
	PrivacyRotatePath = "/internal/runtime/privacy/rotate"
	// PrivacyRecordsPath 读取脱敏记录台账。
	PrivacyRecordsPath = "/internal/runtime/privacy/records"
	// PrivacyDownloadPath 下载 AstrLink Guard（POST 开始，DELETE 取消，GET 看进度）。
	PrivacyDownloadPath = "/internal/runtime/privacy/download"
	// PrivacyRecordsClearPath 清空脱敏记录台账。
	PrivacyRecordsClearPath = "/internal/runtime/privacy/records/clear"
)

// ManualLLMSource is an optional Runtime capability exposing the live manual LLM broker
// for /v1/responses, /mcp/manual HTTP routing, and NexusBridge tool bridging.
type ManualLLMSource interface {
	ManualLLM() *manualllm.Broker
	SetManualLLMChangeHook(func())
}

// Request 是 HTTP 与 Nexus Bridge 共用的 Runtime API 请求表示。
type Request struct {
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Query  url.Values      `json:"query,omitempty"`
	Body   json.RawMessage `json:"body,omitempty"`
	// Headers 是 Nexus 转发来的「上游客户端请求头」（全小写键），属于协议扩展：
	// v0.9.0 只定义了 method/path/query/body。它描述的是最初发起请求的客户端，
	// 不是本地 HTTP 连接的头；老 Nexus 不带该字段，缺席时行为与之前完全一致。
	Headers map[string]string `json:"headers,omitempty"`
}

func (r Request) queryValue(key string) string {
	if r.Query == nil {
		return ""
	}
	return r.Query.Get(key)
}

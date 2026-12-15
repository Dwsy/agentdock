export type Status = {
  ok: boolean;
  source?: string;
  /** 服务端生成该响应的时间；缺失表示接口未提供，不能回退成页面刷新时间。 */
  generated_at?: string;
  service: string;
  version: string;
  agentdock_home: string;
  agentdock_default_dir: string;
  path_model: string;
  auth_enabled: boolean;
  manual_llm_enabled?: boolean;
  memory_enabled: boolean;
  nexus_enabled: boolean;
  tool_count: number;
  tools: string[];
};

export type Overview = {
  ok: boolean;
  source: string;
  /** 服务端统计生成时间。 */
  generated_at?: string;
  tasks: {
    active: number;
    completed: number;
    blocked: number;
    active_recent_24h: number;
    archived?: number;
    /** 取样范围：扫描到的任务总数、统计上限与「近期活跃」窗口。 */
    scope?: {
      limit?: number;
      matched?: number;
      truncated?: boolean;
      recent_window_hours?: number;
    };
  };
  skills: { count: number };
  plugins: { count: number; available: boolean };
  mcp: { count: number };
};

export type ToolStat = {
  tool: string;
  count: number;
  error_count: number;
  error_rate: number;
  p50_duration_ms: number;
  p95_duration_ms: number;
  p99_duration_ms: number;
  input_tokens: number;
  output_tokens: number;
};

export type RecentCall = {
  id: number | string;
  tool: string;
  source: string;
  user_agent?: string;
  started_at: string;
  duration_ms: number;
  success: boolean;
  input_tokens?: number;
  output_tokens?: number;
  input_bytes?: number;
  output_bytes?: number;
  error_code?: string;
};

export type CallRange = '5m' | '1h' | '24h' | '7d' | '30d' | 'all';
export type CallFilterKey = 'tool' | 'source' | 'status' | 'user_agent' | 'task_id' | 'error_code' | 'error_category' | 'stage';
export type CallFilters = Partial<Record<CallFilterKey, string>>;

export type CallMetrics = {
  count: number;
  error_count: number;
  avg_duration_ms: number;
  p50_duration_ms: number;
  p95_duration_ms: number;
  p99_duration_ms: number;
  max_duration_ms: number;
  input_bytes?: number;
  output_bytes?: number;
  duration_percentiles_approximate?: boolean;
  input_tokens: number;
  output_tokens: number;
  insertions: number;
  deletions: number;
};

export type CallBucket = CallMetrics & { start: string; end: string };
export type CallGroup = CallMetrics & { key: string; category?: string };
export type CallStage = { name: string; started_offset_ms: number; duration_ms: number; success: boolean };
export type AnalyticsCall = RecentCall & {
  completed_at: string;
  task_id?: string;
  trace_id?: string;
  span_id?: string;
  error_category?: string;
  insertions?: number;
  deletions?: number;
  stages?: CallStage[];
};

export type CallAnalytics = {
  ok: true;
  source: 'agentdock-api';
  window: { from: string; to: string; covered_from: string; limited_by?: string; bucket_seconds?: number };
  stage_byte_attribution?: string;
  pagination?: { page: number; page_size: number };
  totals: CallMetrics;
  buckets: CallBucket[];
  by_tool: CallGroup[];
  by_source: CallGroup[];
  by_client: CallGroup[];
  by_task: CallGroup[];
  by_error: CallGroup[];
  by_stage: CallGroup[];
  facets: { tools: string[]; sources: string[] };
  calls: AnalyticsCall[];
};

export type DailyToken = { date: string; input_tokens: number; output_tokens: number };

export type ProcessSnapshot = {
  goroutines: number;
  heap_alloc_bytes: number;
  heap_inuse_bytes: number;
  heap_sys_bytes: number;
  gc_cycles: number;
  uptime_ms: number;
};

export type Analytics = {
  ok: boolean;
  source: string;
  /** 进程启动时间，不是本快照的计算时间。 */
  started_at: string;
  /** 本快照的计算时间；与窗口起点、页面刷新时间都不同。 */
  generated_at?: string;
  /** 本快照对应的 Core 本机自然日，和按日 Token 桶使用相同时区。 */
  local_date?: string;
  total_calls: number;
  total_errors: number;
  window_calls: number;
  active_calls: number;
  total_input_tokens: number;
  total_output_tokens: number;
  total_input_bytes?: number;
  total_output_bytes?: number;
  /** 窗口调用与工具聚合使用的滚动窗口长度（分钟），由后端下发。 */
  window_minutes?: number;
  /** 窗口明细环保留的历史长度（分钟）。 */
  window_history_minutes?: number;
  /** 窗口明细环的条数上限；超限时窗口统计可能偏低。 */
  window_capacity?: number;
  window_limited?: boolean;
  /** 自然日 token 桶的保留天数，0 表示无固定期限。 */
  daily_token_retention_days?: number;
  /** 累计值是否从本地状态文件恢复（包含此前进程的累计）。 */
  totals_restored?: boolean;
  process?: ProcessSnapshot;
  tool_stats?: ToolStat[];
  recent_calls?: RecentCall[];
  daily_tokens?: DailyToken[];
};

export type Alert = {
  id: string;
  severity: string;
  kind: string;
  message: string;
  detail: string;
  first_seen: string;
  last_seen: string;
  active: boolean;
};

export type AlertRule = { kind?: string; threshold?: number; enabled?: boolean; min_calls?: number };

export type Alerts = {
  ok: boolean;
  source: string;
  /** 本次惰性评估的生成时间；resolved_count 只统计本次 Core 进程内的恢复。 */
  generated_at?: string;
  alerts: Alert[];
  resolved_count: number;
  rules: AlertRule[];
};

export type TaskStepRef = { id: string; title: string; status: string };

/** 直接子任务进度（只数直接儿子，与后端 SubtaskProgress 同口径）。 */
export type SubtaskProgress = {
  total: number;
  completed: number;
  active: number;
  blocked: number;
  archived?: number;
  has_subtasks: boolean;
};

export type TaskArchive = {
  previous_status: string;
  archived_at: string;
  summary: string;
};

export type Task = {
  id: string;
  title: string;
  goal: string;
  status: string;
  phase: string;
  review_status: string;
  // 后端列表项按任务自身字段裁剪，以下字段可能缺省（omitempty）。
  project?: string;
  device?: string;
  /** 父任务 ID；根任务不出现。看板卡片据此显示子任务徽标。 */
  parent_id?: string;
  /** 直接子任务进度；无子任务时不出现（后端只在 total>0 时下发）。 */
  subtask_progress?: SubtaskProgress;
  blocker?: string;
  current_step?: TaskStepRef;
  created_at: string;
  updated_at: string;
  completed_at?: string;
  archive?: TaskArchive;
  step_count: number;
  completed_step_count: number;
  event_count: number;
  summary?: string;
};

export type Tasks = {
  ok: boolean;
  source: string;
  action: string;
  /** 本次列表载入的服务端时间。 */
  generated_at?: string;
  /** 本次请求生效的条数上限；count === limit 表示可能还有更早任务未载入。 */
  limit?: number;
  count: number;
  /** 过滤条件下服务端的命中总数（可能大于 count，表示被 limit 截断）。 */
  matched_count?: number;
  tasks: Task[];
};

export type TaskCondition = { id: string; text: string; created_at: string };
export type TaskStep = { id: string; title: string; phase?: string; status: string; updated_at: string };
export type TaskEvent = { type: string; summary: string; created_at: string };

export type TaskDetail = {
  ok: boolean;
  source: string;
  action: string;
  task: {
    schema_version?: number;
    id: string;
    title: string;
    goal: string;
    project?: string;
    status: string;
    phase: string;
    review_status?: string;
    blocker?: string;
    conditions: TaskCondition[];
    steps: TaskStep[];
    events: TaskEvent[];
    summary: string;
    created_at: string;
    updated_at: string;
    completed_at?: string;
    archive?: TaskArchive;
  };
};

/** 任务活动的逐文件投影，旧版 Core 可能没有数字调用 ID。 */
export type TaskActivityChange = {
  call_id?: number;
  trace_id: string;
  tool: string;
  started_at: string;
  path: string;
  action: string;
  /** 活动契约固定下发完整键集合，move 之外为空串。 */
  move_to: string;
  insertions: number;
  deletions: number;
  diff: string;
  /** 调用级标记：同一次调用的所有文件共享一个 diff 预览上限。 */
  truncated: boolean;
};

export type TaskActivity = {
  ok: boolean;
  source: string;
  task_id: string;
  mode: string;
  call_count: number;
  calls: TraceRecord[];
  change_count: number;
  file_changes: TaskActivityChange[];
};

export type TraceDetail = {
  ok: boolean;
  source: string;
  record: TraceRecord;
  full?: {
    arguments?: string;
    result?: string;
    error?: string;
    command?: { command?: string; stdout?: string; stderr?: string };
    /** 整次文件编辑的 diff，文件详情再按路径选出对应分节。 */
    file_diff?: string;
    file_diff_truncated?: boolean;
    /** 全文旁路本身也到 256 KiB/侧上限时置位。 */
    full_truncated?: boolean;
  } | null;
  full_available?: boolean;
};

/** trace 保留窗口状态：旧 Core 可能只给 mode 字符串，调用方需兼容两种形态。 */
export type TraceStatus = {
  mode: string;
  root?: string;
  retention_days?: number;
  max_records: number;
  count: number;
  buffered: number;
  write_failed?: boolean;
};

/** 私有图片 sidecar：data 是标准 base64，前端拼 data URL 直接渲染。 */
export type TraceImage = { ok: boolean; mime_type: string; data: string };

export type TraceRecord = {
  id: number;
  tool: string;
  source: string;
  user_agent?: string;
  task_id?: string;
  // 上游客户端请求头（Nexus 转发而来，键全小写）；不是本机连接的头。
  // 老版本 Core 不下发这个字段，此处必须按可选处理。
  upstream_headers?: Record<string, string>;
  // 图片 sidecar 索引：只有 view_image 一类返回内联图像的工具才有。
  // 字节不在这里，要点开详情时通过 /traces/image 单独拉。
  image_preview?: { mime_type: string; size_bytes: number };
  started_at: string;
  duration_ms: number;
  success: boolean;
  error_code?: string;
  error_category?: string;
  /** 记录级截断标记：任一侧预览被截到 8 KiB 时为 true（summary 视图保留）。 */
  truncated?: boolean;
  /**
   * 模型为本次调用写的一句话说明（为什么调这个工具）。只有 bash / file_edit /
   * run_code 支持，且字段始终可选；老版本 Core 完全不下发。
   */
  intent?: string;
  /**
   * 列表页入参摘要（动作 + 关键字段），summary 投影保留。老 Core 不下发，
   * 此时只能等点开详情才看得到入参。
   */
  args_summary?: string;
  arguments?: string;
  result?: string;
  command?: {
    summary?: string;
    command?: string;
    workdir?: string;
    execution_mode?: string;
    timeout_ms?: number;
    session_id?: string;
    status?: string;
    elapsed_ms?: number;
    stdout?: string;
    stdout_bytes?: number;
    stderr?: string;
    stderr_bytes?: number;
    exit_code?: number;
    command_ok?: boolean;
    timed_out?: boolean;
    stdout_truncated?: boolean;
    stderr_truncated?: boolean;
    /** 输出超限被裁剪时，完整输出外挂文件的路径 */
    full_output_path?: string;
    command_preview_truncated?: boolean;
    stdout_preview_truncated?: boolean;
    stderr_preview_truncated?: boolean;
  };
  // file_edit 的结构化文件变更（与 /file-changes 同源），有 diff 可直接渲染。
  file_changes?: FileChange[];
};

export type Traces = {
  ok: boolean;
  source: string;
  count: number;
  /** 新 Core 返回 TraceStatus；旧 Core 的 mode=off 响应只有 mode 字符串。 */
  status?: TraceStatus | string;
  mode?: string;
  view: string;
  tools: string[];
  records: TraceRecord[];
  /** Web 摘要的项目归属，按追踪 ID 索引。 */
  project_paths?: Record<string, string>;
  /** 为 true 时，带 task_id 的路径仅来自任务，空缺代表未分类。 */
  project_paths_task_first?: boolean;
  /** 读写文件调用的文件名，按追踪 ID 索引。 */
  file_names?: Record<string, string[]>;
  /** 是否还有更早的匹配记录；旧 Core 不提供时为 undefined。 */
  has_more?: boolean;
};

export type TraceQueryOptions = {
  limit?: number;
  query?: string;
  tool?: string;
  taskId?: string;
  status?: 'success' | 'error';
  outcome?: 'success' | 'error';
  projects?: boolean;
  /**
   * opt-in ID 游标：0 表示游标第一页（无上界，仍按 ID 降序），正数表示
   * 只取更早记录；缺省（undefined）保持旧列表行为。
   */
  beforeId?: number;
  view?: 'summary' | 'full';
};

/** /file-changes 与 trace 记录里的文件变更：后端用 omitempty，空字段可能缺席。 */
export type FileChange = {
  id: number;
  trace_id?: string;
  task_id?: string;
  tool: string;
  source: string;
  user_agent?: string;
  started_at: string;
  success: boolean;
  path: string;
  action: string;
  /** move 的目标路径；其他动作为空。 */
  move_to?: string;
  project_root?: string;
  insertions?: number;
  deletions?: number;
  diff?: string;
  /** 调用级标记：同一次调用的所有文件共享一个 diff 预览上限。 */
  truncated?: boolean;
};

export type FileChanges = {
  ok: boolean;
  source: string;
  count: number;
  status?: TraceStatus | string;
  mode?: string;
  view?: 'summary';
  has_more?: boolean;
  changes: FileChange[];
};

export type ArtifactItem = {
  artifact_id: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  sha256: string;
  created_at: string;
  expires_at: string;
  archive: boolean;
  width?: number;
  height?: number;
  url: string;
};

export type Artifacts = {
  ok: boolean;
  source: string;
  public_base_url: string;
  configured: boolean;
  nexus_paired?: boolean;
  artifacts: ArtifactItem[];
  count: number;
};

export type ArtifactPublishPayload = {
  path?: string;
  filename?: string;
  mime_type?: string;
  data_base64?: string;
  retention_seconds?: number;
};

export type ArtifactMutationResult = {
  ok: boolean;
  source: string;
  action: 'publish' | 'extend' | 'revoke' | string;
  artifact_id?: string;
  artifact?: ArtifactItem;
};

export type SkillItem = {
  name: string;
  skill?: string;
  description: string;
  source_type: string;
  skill_ref: string;
  file_count?: number;
  content_digest?: string;
};

export type Skills = { ok: boolean; source: string; action: string; count: number; skills: SkillItem[] };

export type PluginProvenance = { origin: string; ref?: string; revision?: string; subdir?: string };
export type PluginItem = {
  name: string;
  version: string;
  enabled: boolean;
  package_digest: string;
  format: string;
  skill_count: number;
  mcp_count: number;
  provenance?: PluginProvenance | null;
};
export type Plugins = { ok: boolean; source: string; count: number; plugins: PluginItem[] };

export type PluginSkill = { name: string; description: string; path: string; content_digest: string };
export type PluginMCP = {
  name: string;
  description: string;
  transport: MCPTransport;
  url?: string;
  command?: string;
  cwd?: string;
  environment_names?: string[];
  header_names?: string[];
  runtime_name: string;
};
type PluginContents = {
  description?: string;
  format: string;
  provenance?: PluginProvenance | null;
  skills: PluginSkill[] | null;
  mcp: PluginMCP[] | null;
  executables: string[] | null;
  warnings: string[] | null;
};
export type PluginDetail = PluginContents & {
  name: string;
  version: string;
  enabled: boolean;
  package_digest: string;
  installed_at?: string;
};
export type PluginReview = PluginContents & {
  valid: boolean;
  name?: string;
  version?: string;
  package_digest?: string;
  review_token?: string;
  issues: string[] | null;
};
export type PluginAction =
  | { action: 'validate'; source: string }
  | { action: 'install'; source: string; review_token: string; enabled: boolean }
  | { action: 'update'; source: string; review_token: string }
  | { action: 'enable' | 'disable'; name: string }
  | { action: 'remove'; name: string; data_policy: 'keep' | 'purge' };
export type PluginManageResult = {
  ok: boolean;
  action: PluginAction['action'];
  name?: string;
  version?: string;
  enabled?: boolean;
  changed?: boolean;
  review?: PluginReview;
};

export type MCPTransport = 'streamable_http' | 'stdio';
export type MCPServer = {
  name: string;
  display_name?: string;
  description: string;
  transport: MCPTransport;
  source_type: string;
  plugin_name?: string;
  enabled: boolean;
  status: string;
  tool_count: number;
  last_error?: string;
  last_error_code?: string;
  refreshed_at?: string;
};
export type MCPs = { ok: boolean; source: string; action: string; count: number; servers: MCPServer[] };
export type MCPBinding = { target: string; variable: string };
export type MCPServerConfig = {
  name: string;
  description: string;
  transport: MCPTransport;
  url?: string;
  command?: string;
  args?: string[];
  cwd?: string;
  header_env?: Record<string, string>;
  env_from_env?: Record<string, string>;
  enabled: boolean;
  timeout_ms?: number;
};
export type MCPServerDetail = {
  ok: boolean;
  server: MCPServer;
  config: MCPServerConfig;
  header_bindings?: MCPBinding[];
  env_bindings?: MCPBinding[];
};
export type MCPCallbackOption = { id: 'local' | 'agentdock' | 'nexus'; label: string };
export type MCPEnvItem = { key: string; configured: boolean };
export type MCPToolSummary = {
  name: string;
  qualified_name: string;
  title?: string;
  description?: string;
};
export type MCPConfigAction = Omit<MCPServerConfig, 'enabled'> & { action: 'add' | 'update'; enabled?: boolean };
export type MCPAction =
  | MCPConfigAction
  | { action: 'enable' | 'disable' | 'remove' | 'refresh' | 'env_list' | 'auth_clear'; name: string }
  | { action: 'env_set'; name: string; key: string; value: string }
  | { action: 'env_unset'; name: string; key: string }
  | { action: 'authorize'; name: string; callback_id?: MCPCallbackOption['id'] };
export type MCPManageResult = {
  ok: boolean;
  action: MCPAction['action'];
  server?: MCPServer;
  tools?: MCPToolSummary[];
  tool_count?: number;
  items?: MCPEnvItem[];
  authorization_url?: string;
  callback_options?: MCPCallbackOption[];
  callback_id?: MCPCallbackOption['id'];
  expires_at?: string;
};

export type Catalog = {
  ok: boolean;
  source: string;
  tool_count: number;
  workdir: string;
  workspace_root: string;
  tools: { name: string; title?: string; description: string; read_only_hint?: boolean }[];
  rules: { scope: string; path: string; status: string; size_bytes?: number }[];
  common_skills: { root: string; total: number; truncated: boolean; items: SkillItem[] };
};

export class DashboardRequestError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  // 超时覆盖响应体。外部取消用于停止已经离开或隐藏的页面请求。
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), 25_000);
  const abort = () => ctrl.abort();
  if (signal?.aborted) abort();
  signal?.addEventListener('abort', abort, { once: true });
  try {
    const res = await fetch(`/dashboard/api${path}`, { cache: 'no-store', signal: ctrl.signal });
    let data;
    try {
      data = await res.json();
    } catch (error) {
      if (ctrl.signal.aborted) throw error;
      throw new DashboardRequestError(`HTTP ${res.status} · 响应不是 JSON`, res.status);
    }
    if (!res.ok || (data && data.ok === false)) {
      throw new DashboardRequestError(data?.error || data?.code || `HTTP ${res.status}`, res.status);
    }
    return data as T;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener('abort', abort);
  }
}

export type AppConfig = {
  ok: boolean;
  source: string;
  values: Record<string, string>;
  keys: string[];
  /** 已落盘但尚未生效的配置键（需重启 Core 才生效） */
  pending?: string[];
  restartable: boolean;
  config_file: string;
  restart_hint: string;
};

export type ConfigUpdateResult = { ok: boolean; source: string; updated: number; hint: string };
export type ConfigRestartResult = { ok: boolean; source: string; message: string };

/** tmp 文件柜里一项：字段名与后端契约一致（snake_case），不要在前端改名。 */
export type TmpFileItem = {
  name: string;
  size: number;
  mod_time: string;
  /** command-output = 命令溢出外挂（自动过期清理只认这类）；other = 其它文件，只能逐个手动删。 */
  kind: 'command-output' | 'other';
};

export type TmpFiles = {
  ok: boolean;
  source: string;
  action: string;
  files: TmpFileItem[];
  /** 目录直下普通文件总数（截断前口径）。 */
  total_count: number;
  /** 上述文件总字节。 */
  total_bytes: number;
  /** 文件数超过 500 时为 true，只返回最大的前 500 个。 */
  truncated: boolean;
};

/** 单文件文本预览：content 上限 64 KiB，truncated 表示源文件更长。 */
export type TmpFilePreview = {
  ok: boolean;
  source: string;
  action: string;
  name: string;
  size: number;
  mod_time: string;
  kind: 'command-output' | 'other';
  content: string;
  truncated: boolean;
};

export type TmpFileDeleteResult = {
  ok: boolean;
  source: string;
  action: string;
  name: string;
  size: number;
  kind: 'command-output' | 'other';
  freed_bytes: number;
};

export type TmpFileCleanupResult = {
  ok: boolean;
  source: string;
  action: string;
  deleted: number;
  freed_bytes: number;
  retention_days: number;
  hint?: string;
};

export type ToolProfilesState = {
  ok: true;
  active_profile: string;
  profiles: string[];
  tools: { name: string; title: string; available: boolean; enabled: boolean }[];
};

export type ToolProfileAction =
  | { action: 'toggle'; name: string; enabled: boolean }
  | { action: 'save'; name: string; replace?: true }
  | { action: 'activate'; name: string };

const toolProfilesPath = '/config/tool-profiles';

function parseToolProfiles(data: unknown): ToolProfilesState {
  if (data && typeof data === 'object' &&
      'ok' in data && data.ok === true &&
      'active_profile' in data && typeof data.active_profile === 'string' &&
      'profiles' in data && Array.isArray(data.profiles) &&
      data.profiles.every((profile: unknown) => typeof profile === 'string') &&
      'tools' in data && Array.isArray(data.tools) &&
      data.tools.every((tool: unknown): tool is ToolProfilesState['tools'][number] =>
        !!tool && typeof tool === 'object' &&
        'name' in tool && typeof tool.name === 'string' &&
        'title' in tool && typeof tool.title === 'string' &&
        'available' in tool && typeof tool.available === 'boolean' &&
        'enabled' in tool && typeof tool.enabled === 'boolean')) {
    return { ok: true, active_profile: data.active_profile, profiles: data.profiles, tools: data.tools };
  }
  throw new DashboardRequestError('MCP 工具配置响应格式不兼容', 200);
}

async function post<T>(path: string, body: unknown, timeoutMs = 40_000, signal?: AbortSignal): Promise<T> {
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), timeoutMs);
  const abort = () => ctrl.abort();
  if (signal?.aborted) abort();
  signal?.addEventListener('abort', abort, { once: true });
  let res: Response;
  try {
    res = await fetch(`/dashboard/api${path}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      cache: 'no-store',
      signal: ctrl.signal,
    });
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener('abort', abort);
  }
  let data: any;
  try { data = await res.json(); } catch { throw new Error(`HTTP ${res.status} · 响应不是 JSON`); }
  if (!res.ok || (data && data.ok === false)) throw new Error(data?.error || data?.code || `HTTP ${res.status}`);
  return data as T;
}

async function del<T>(path: string): Promise<T> {
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), 25_000);
  let res: Response;
  try {
    res = await fetch(`/dashboard/api${path}`, {
      method: 'DELETE',
      cache: 'no-store',
      signal: ctrl.signal,
    });
  } finally {
    clearTimeout(timer);
  }
  let data: any;
  try { data = await res.json(); } catch { throw new Error(`HTTP ${res.status} · 响应不是 JSON`); }
  if (!res.ok || (data && data.ok === false)) throw new Error(data?.error || data?.code || `HTTP ${res.status}`);
  return data as T;
}

export type ManualLLMQueueEntry = {
  request_id: string;
  response_id: string;
  session_id: string;
  model: string;
  status: 'queued' | 'claimed' | 'streaming' | 'completed' | 'failed' | 'cancelled' | string;
  turn: number;
  created_at: string;
  claimed_at?: string;
  completed_at?: string;
  message_count: number;
  new_message_count: number;
  tool_count: number;
  preview?: string;
  copy_prompt: string;
  error_message?: string;
};

export type ManualLLMTuning = {
  preview_bytes: number;
  slice_bytes: number;
  max_slice_bytes: number;
  wait_ms: number;
  max_wait_ms: number;
  max_pending: number;
  cache_max_responses: number;
  cache_ttl_sec: number;
  keepalive_ms: number;
  cache_max_image_mb: number;
  token_count_mode?: 'tiktoken' | 'chars' | string;
};

export type ManualLLMQueue = {
  ok: boolean;
  enabled: boolean;
  responses_path: string;
  mcp_endpoint: string;
  idle_prompt: string;
  tuning?: ManualLLMTuning;
  stats: {
    queued_count: number;
    active_count: number;
    completed_count: number;
    sessions_count: number;
  };
  requests: ManualLLMQueueEntry[];
  /** 实际观测到的模型名（桥接无供应商目录，仅由请求体 model 字段自报推导）。 */
  models?: ModelUsage[];
};

/** 一条已观测模型记录，与 GET /v1/models 的 data 条目同源。 */
export type ModelUsage = {
  id: string;
  requests: number;
  /** 首次出现时间（Unix 秒）。 */
  created: number;
  /** 最后出现时间（RFC3339）。 */
  last_seen: string;
};

export type ManualLLMCancelResult = {
  ok: boolean;
  request: ManualLLMQueueEntry;
};

export type ManualLLMToggleResult = {
  ok: boolean;
  enabled: boolean;
  changed: boolean;
  persisted: boolean;
  persist_note?: string;
};

export type RemoteNexusStatus = {
  paired: boolean;
  error?: string;
  endpoint?: string;
  node_id?: string;
  device_id?: string;
  device_token_stored?: boolean;
  server_edition?: string;
  server_version?: string;
  protocol_version?: string;
  contract_version?: string;
  is_workers?: boolean;
};

export type RemoteTunnelStatus = {
  mode: string;
  running?: boolean;
  ready?: boolean;
  startup_enabled?: boolean;
  public_url?: string;
  dependency_state?: string;
  component_version?: string;
  connection_state?: string;
  recovery_count?: number;
};

/**
 * 一条已配对的 Nexus 连接。可同时配对多个，其中一条是默认 nexus。
 * 字段名与后端契约一致（snake_case），不要在前端改名。
 */
export type NexusLink = {
  /** 'nx_' + 12 位小写 hex。 */
  id: string;
  /** 本地昵称，可空；为空时页面回退显示 endpoint。 */
  alias: string;
  endpoint: string;
  node_id: string;
  device_id: string;
  device_token_stored: boolean;
  server_edition: string;
  server_version: string;
  protocol_version: string;
  contract_version: string;
  is_workers: boolean;
  /** 是否为默认 nexus：承担统一 MCP 接入、跨设备路由与产物（artifact）传输。 */
  active: boolean;
  /** 该 nexus 的桥接是否已握手成功。 */
  connected: boolean;
};

export type RemoteAccess = {
  ok: boolean;
  source: string;
  auth_token_configured: boolean;
  configurable: boolean;
  /** 默认（active）那条 nexus 的单对象，向后兼容保留，不要删。 */
  nexus: RemoteNexusStatus;
  /** 全部已配对的 nexus；旧 Core 不下发此字段，按空数组兜底。 */
  nexus_list?: NexusLink[];
  nexus_endpoint_env: string;
  nexus_device_identity: string;
  agentdock_home: string;
  tunnel?: RemoteTunnelStatus | null;
  tunnel_error?: string;
};

export type RemoteMutationResult = {
  ok: boolean;
  source: string;
  restart_hint?: string;
  mode?: string;
  paired?: boolean;
  endpoint?: string;
  node_id?: string;
};

/** Nexus 写接口（pair / unpair / use）的返回：最新列表 + 当前默认 nexus 的 id。 */
export type RemoteNexusMutationResult = RemoteMutationResult & {
  /** 写操作之后的完整 nexus 列表。 */
  nexus_list?: NexusLink[];
  /** 当前默认 nexus 的 id。 */
  active?: string;
  /** pair 额外回显的新条目。 */
  id?: string;
  alias?: string;
};

/**
 * 归一化 nexus 列表。新 Core 下发 nexus_list；旧 Core 只有顶层单条 nexus，
 * 这时用顶层对象补一条（id 为空，页面标为「状态未知」），避免旧后端出现空列表。
 */
export function nexusLinks(remote: RemoteAccess | null | undefined): NexusLink[] {
  if (!remote) return [];
  const list = remote.nexus_list;
  if (Array.isArray(list)) return list;
  const legacy = remote.nexus;
  if (!legacy?.paired) return [];
  return [{
    id: '',
    alias: '',
    endpoint: legacy.endpoint ?? '',
    node_id: legacy.node_id ?? '',
    device_id: legacy.device_id ?? '',
    device_token_stored: !!legacy.device_token_stored,
    server_edition: legacy.server_edition ?? '',
    server_version: legacy.server_version ?? '',
    protocol_version: legacy.protocol_version ?? '',
    contract_version: legacy.contract_version ?? '',
    is_workers: !!legacy.is_workers,
    active: true,
    connected: false,
  }];
}

/* ---------- 隐私脱敏 ---------- */

/**
 * 响应字段是 snake_case：Go 侧把 manualllm 的视图结构体直接塞进 Result，
 * 结构体标签就是 snake_case，控制台代理只做路径改写、不转换键名。
 * 请求体则是 camelCase，由 PrivacyUpdateRequest 解码。两者不要混用。
 */
export type PrivacyKind = {
  name: string;
  /** 中文标签由服务端下发，页面不自己写死。 */
  label: string;
  group: string;
  enabled: boolean;
};

export type PrivacyKeyView = {
  id: string;
  created_at: string;
  retired_at?: string;
  expires_at?: string;
  current: boolean;
};

export type PrivacyKeyring = {
  current_id: string;
  created_at: string;
  expires_at: string;
  days_left: number;
  expired: boolean;
  retained: number;
  max_keys: number;
  lifetime: string;
  keys?: PrivacyKeyView[];
};

export type PrivacyModelStatus = {
  dir: string;
  installed: boolean;
  threshold: number;
  revision: string;
  missing?: string[];
  error?: string;
};

export type PrivacySettingsView = {
  enabled: boolean;
  kinds: PrivacyKind[];
  kind_map: Record<string, boolean>;
  ignore_terms: string[];
  threshold: number;
  server_opt_out: Record<string, boolean>;
  model_dir: string;
};

/** GET /privacy 的完整状态；available=false 表示手动推理未启用，脱敏随之不可用。 */
export type PrivacyState = {
  ok: boolean;
  source: string;
  available: boolean;
  hint?: string;
  enabled?: boolean;
  keyring?: PrivacyKeyring;
  keyring_error?: string;
  settings?: PrivacySettingsView;
  model?: PrivacyModelStatus;
  records?: number;
  download?: PrivacyDownloadState;
};

/** 模型下载的进度。total 为三份文件大小之和。 */
export type PrivacyDownloadState = {
  running: boolean;
  done: number;
  total: number;
  dir?: string;
  error?: string;
};

export type PrivacyDownloadResult = {
  ok: boolean;
  source: string;
  action: string;
  download: PrivacyDownloadState;
  model?: PrivacyModelStatus;
};

export type PrivacyPreviewSpan = {
  kind: string;
  placeholder: string;
  /** 命中的原文，仅用户主动预览时返回，用于展示与加入白名单。 */
  original?: string;
  head: string;
  start: number;
  end: number;
};

export type PrivacyMaskResult = {
  ok: boolean;
  source: string;
  action: 'mask';
  text: string;
  spans: PrivacyPreviewSpan[] | null;
};

export type PrivacyUnmaskResult = {
  ok: boolean;
  source: string;
  action: 'unmask';
  text: string;
  restored: number;
};

/** 一条脱敏记录：台账本身只有种类计数与占位符前缀；originals 在读取时
 * 从本机加密会话映射按占位符查得，查不到的占位符不会出现在里面。 */
export type PrivacyRecord = {
  at: string;
  agent: string;
  session?: string;
  server?: string;
  tool?: string;
  kinds: Record<string, number>;
  placeholders?: string[];
  originals?: Record<string, string>;
  total: number;
};

export type PrivacyRecordsResult = {
  ok: boolean;
  source: string;
  records: PrivacyRecord[];
  count: number;
};

export type PrivacyRotateResult = {
  ok: boolean;
  source: string;
  action: 'rotate';
  enabled?: boolean;
  keyring?: PrivacyKeyring;
};

export type PrivacyUpdateResult = {
  ok: boolean;
  source: string;
  action: 'update';
  enabled: boolean;
  settings: PrivacySettingsView;
  model: PrivacyModelStatus;
};

/** 局部更新：只带要改的字段，未出现的字段保持不变。 */
export type PrivacyUpdatePayload = {
  enabled?: boolean;
  kinds?: Record<string, boolean>;
  ignoreTerms?: string[];
  threshold?: number;
  serverOptOut?: Record<string, boolean>;
  modelDir?: string;
};

export const api = {
  status: () => get<Status>('/status'),
  config: () => get<AppConfig>('/config'),
  configUpdate: (updates: Record<string, string>) => post<ConfigUpdateResult>('/config', updates),
  configRestart: () => post<ConfigRestartResult>('/config/restart', {}),
  toolProfiles: async (signal?: AbortSignal) => parseToolProfiles(await get<unknown>(toolProfilesPath, signal)),
  updateToolProfiles: async (action: ToolProfileAction) => parseToolProfiles(await post<unknown>(toolProfilesPath, action)),
  overview: () => get<Overview>('/overview'),
  analytics: () => get<Analytics>('/analytics'),
  callAnalytics: async (query: string, signal: AbortSignal) => {
    const data = await get<CallAnalytics>(`/analytics/calls?${query}`, signal);
    if (data?.ok !== true || data.source !== 'agentdock-api' || !data.window || !data.totals || !data.facets ||
        ![data.buckets, data.by_tool, data.by_source, data.by_client, data.by_task, data.by_error, data.by_stage,
          data.facets.tools, data.facets.sources, data.calls].every(Array.isArray)) {
      throw new DashboardRequestError('调用分析响应格式不兼容', 200);
    }
    return data;
  },
  alerts: () => get<Alerts>('/alerts'),
  // q 是服务端宽搜索：关键词、project 路径与任务改过的文件路径任一命中。
  tasks: (limit = 10000, q?: string) => {
    const needle = (q ?? '').trim();
    const search = needle ? `&q=${encodeURIComponent(needle)}` : '';
    return get<Tasks>(`/tasks?limit=${limit}${search}`);
  },
  taskDetail: async (id: string, signal?: AbortSignal): Promise<TaskDetail> => {
    const result = await get<TaskDetail>(`/tasks/${encodeURIComponent(id)}`, signal);
    // Older Core builds can omit empty steps. Keep this compatible with both APIs.
    const task = result.task;
    if (!task || task.id !== id) throw new Error('任务详情缺失或与请求不一致');
    return {
      ...result,
      task: {
        ...task,
        steps: Array.isArray(task.steps) ? task.steps : [],
        conditions: Array.isArray(task.conditions) ? task.conditions : [],
        events: Array.isArray(task.events) ? task.events : [],
        summary: typeof task.summary === 'string' ? task.summary : '',
      },
    };
  },
  taskActivity: (id: string, view: "summary" | "full", signal?: AbortSignal) =>
    get<TaskActivity>(`/tasks/${encodeURIComponent(id)}/activity?view=${view}`, signal),
  // 看板拖拽：complete 仍受 final_review 门禁；block/resume 复用既有状态机。
  taskAction: (id: string, action: 'complete' | 'block' | 'resume') =>
    post<{ ok: boolean; task_id: string; action: string; task: unknown }>(`/tasks/${encodeURIComponent(id)}/actions`, { action }),
  traces: (options: TraceQueryOptions = {}, signal?: AbortSignal) => {
    const params = new URLSearchParams({ limit: String(options.limit ?? 80), view: options.view ?? 'summary' });
    if (options.beforeId !== undefined) params.set('before_id', String(options.beforeId));
    if (options.query) params.set('q', options.query);
    if (options.tool) params.set('tool', options.tool);
    if (options.taskId) params.set('task_id', options.taskId);
    if (options.status) params.set('status', options.status);
    if (options.outcome) params.set('outcome', options.outcome);
    if (options.projects) params.set('projects', '1');
    return get<Traces>(`/traces?${params.toString()}`, signal);
  },
  traceDetail: (id: number, full = false, signal?: AbortSignal) => get<TraceDetail>(`/traces/detail?id=${id}&full=${full ? 1 : 0}`, signal),
  traceImage: (id: number) => get<TraceImage>(`/traces/image?id=${id}`),
  fileChanges: () => get<FileChanges>('/file-changes?view=summary'),
  artifacts: () => get<Artifacts>('/artifacts'),
  artifactPublish: (payload: ArtifactPublishPayload) => post<ArtifactMutationResult>('/artifacts', payload),
  artifactNexusLink: (id: string) => post<{ ok: boolean; url: string }>(`/artifacts/${encodeURIComponent(id)}/nexus-link`, {}),
  artifactExtend: (id: string, hours: number) => post<ArtifactMutationResult>(`/artifacts/${encodeURIComponent(id)}/extend`, { hours }),
  artifactRevoke: (id: string) => del<ArtifactMutationResult>(`/artifacts/${encodeURIComponent(id)}`),
  artifactContentUrl: (id: string, download = false) =>
    `/dashboard/api/artifacts/${encodeURIComponent(id)}/content${download ? '?download=1' : ''}`,
  skills: () => get<Skills>('/skills'),
  plugins: (signal?: AbortSignal) => get<Plugins>('/plugins', signal),
  plugin: (name: string, signal?: AbortSignal) =>
    get<{ ok: boolean; plugin: PluginDetail }>(`/plugins/${encodeURIComponent(name)}`, signal),
  managePlugin: (request: PluginAction) => post<PluginManageResult>('/plugins', request),
  mcp: (signal?: AbortSignal) => get<MCPs>('/mcp', signal),
  mcpServer: (name: string, signal?: AbortSignal) =>
    get<MCPServerDetail>(`/mcp/${encodeURIComponent(name)}`, signal),
  manageMCP: (request: MCPAction, signal?: AbortSignal) => post<MCPManageResult>('/mcp', request, 40_000, signal),
  catalog: () => get<Catalog>('/catalog'),
  manualLLM: () => get<ManualLLMQueue>('/manual-llm'),
  manualLLMCancel: (request_id: string, reason = 'cancelled from dashboard') =>
    post<ManualLLMCancelResult>('/manual-llm/cancel', { request_id, reason }),
  manualLLMToggle: (enabled: boolean, persist = true) =>
    post<ManualLLMToggleResult>('/manual-llm/toggle', { enabled, persist }),
  // 隐私脱敏：GET 总览、POST 局部更新、预览、轮换与记录台账。
  // 遮罩预览要跑本地模型，超时放宽到 90 秒。
  privacy: (signal?: AbortSignal) => get<PrivacyState>('/privacy', signal),
  privacyUpdate: (payload: PrivacyUpdatePayload) => post<PrivacyUpdateResult>('/privacy', payload),
  // persist 只对 mask 有意义：真 => 手动加密，映射写进本机加密存储可还原。
  privacyPreview: (action: 'mask' | 'unmask', text: string, signal?: AbortSignal, persist = false) =>
    post<PrivacyMaskResult | PrivacyUnmaskResult>('/privacy/preview', { action, text, persist }, 90_000, signal),
  privacyRotate: () => post<PrivacyRotateResult>('/privacy/rotate', {}),
  // 模型下载：POST 开始、DELETE 取消；GET 只是看进度，轮询用。
  privacyDownload: () => post<PrivacyDownloadResult>('/privacy/download', {}),
  privacyDownloadCancel: () => del<PrivacyDownloadResult>('/privacy/download'),
  privacyRecords: (limit = 200, signal?: AbortSignal) =>
    get<PrivacyRecordsResult>(`/privacy/records?limit=${limit}`, signal),
  privacyClearRecords: () => post<{ ok: boolean; source: string; action: string; cleared: boolean }>('/privacy/records/clear', {}),
  remoteAccess: (signal?: AbortSignal) => get<RemoteAccess>('/remote', signal),
  remoteTokenUpdate: (token: string) => post<RemoteMutationResult>('/remote/token', { token }),
  // Nexus 可配对多个：pair 新增或覆盖同地址条目并自动成为默认，
  // unpair 解绑指定条目，use 把指定条目设为默认。
  nexusPair: (endpoint: string, code: string, name?: string, alias?: string) =>
    post<RemoteNexusMutationResult>('/remote/nexus/pair', { endpoint, code, name, alias }),
  nexusUnpair: (id: string) => post<RemoteNexusMutationResult>('/remote/nexus/unpair', { id }),
  nexusUse: (id: string) => post<RemoteNexusMutationResult>('/remote/nexus/use', { id }),
  // quick/named 首次配置可能下载 cloudflared 组件，预算放宽到 150 秒。
  tunnelConfigure: (mode: string, serverURL?: string, tunnelToken?: string) =>
    post<RemoteMutationResult>('/remote/tunnel', { mode, server_url: serverURL, tunnel_token: tunnelToken }, 150_000),
  // tmp 文件柜：列表 / 预览走 GET，单删走 DELETE ?name=（name 只接受纯文件名），
  // 过期清理走 POST。删除确认在页面上做，接口本身不做二次确认。
  tmpFiles: (signal?: AbortSignal) => get<TmpFiles>('/tmp-files', signal),
  tmpFilePreview: (name: string, signal?: AbortSignal) =>
    get<TmpFilePreview>(`/tmp-files/preview?name=${encodeURIComponent(name)}`, signal),
  tmpFileDelete: (name: string) =>
    del<TmpFileDeleteResult>(`/tmp-files?name=${encodeURIComponent(name)}`),
  tmpFileCleanupExpired: () => post<TmpFileCleanupResult>('/tmp-files/cleanup-expired', {}),
};

export type EventKind = 'call' | 'task' | 'artifact' | 'ping';
export type RuntimeEvent = {
  kind: EventKind;
  at: string;
  payload: Record<string, unknown>;
};

/** 订阅 SSE 事件流。返回取消订阅函数。onError 在连接出错时触发（浏览器会自动重连）。 */
export function subscribeEvents(
  onEvent: (e: RuntimeEvent) => void,
  onStatus: (connected: boolean) => void,
): () => void {
  const source = new EventSource('/dashboard/api/events');
  const kinds: EventKind[] = ['call', 'task', 'artifact'];
  const handlers = kinds.map((kind) => {
    const handler = (ev: MessageEvent) => {
      try {
        onEvent({ kind, at: new Date().toISOString(), payload: JSON.parse(ev.data) });
      } catch {
        /* ignore malformed frame */
      }
    };
    source.addEventListener(kind, handler as EventListener);
    return { kind, handler };
  });
  source.onopen = () => onStatus(true);
  source.onerror = () => onStatus(false);
  return () => {
    handlers.forEach(({ kind, handler }) => source.removeEventListener(kind, handler));
    source.close();
  };
}

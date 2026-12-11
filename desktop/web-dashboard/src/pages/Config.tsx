import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import {
  Settings2, Save, RotateCw, AlertTriangle, CheckCircle2, Server,
  Monitor, Bug, FileClock, FileText, RefreshCw, Info, Terminal, Puzzle, Plug,
  SlidersHorizontal, ChevronDown, Wrench,
} from 'lucide-react';
import { api, type AppConfig } from '../api';
import CodeHighlightSettings from '../components/CodeHighlightSettings';
import TraceListSettings from '../components/TraceListSettings';
import TmpFilesSettings from '../components/TmpFilesSettings';
import Dropdown from '../components/Dropdown';
import ToolProfiles from '../components/ToolProfiles';
import { Panel, SectionTitle } from '../ui';

const MCPSettings = lazy(() => import('../components/MCPSettings'));
const PluginSettings = lazy(() => import('../components/PluginSettings'));

type FieldKind = 'bool' | 'int' | 'enum' | 'text';

type Field = {
  key: string;
  label: string;
  kind: FieldKind;
  options?: { value: string; label: string }[];
  hint?: string;
  min?: number;
  max?: number;
};

type FieldGroup = {
  group: string;
  icon: any;
  fields: Field[];
};

const SERVICE_GROUP: FieldGroup = {
  group: '服务',
  icon: Server,
  fields: [
    { key: 'AGENTDOCK_HOST', label: '监听地址', kind: 'text', hint: '0.0.0.0 允许局域网访问，需配合鉴权' },
    { key: 'AGENTDOCK_PORT', label: '端口', kind: 'int', min: 1, max: 65535 },
    { key: 'AGENTDOCK_LOG_LEVEL', label: '日志级别', kind: 'enum', options: ['debug', 'info', 'warn', 'error'].map((v) => ({ value: v, label: v })) },
  ],
};

const COMMAND_GROUP: FieldGroup = {
  group: '命令执行',
  icon: Terminal,
  fields: [
    { key: 'AGENTDOCK_SHELL', label: 'Shell 解释器', kind: 'text', hint: 'bash 工具使用的 Shell，默认 /bin/bash，可指定 /bin/zsh 等路径' },
    { key: 'AGENTDOCK_RTK_ENABLED', label: 'RTK 输出压缩', kind: 'bool', hint: '开启后 git/rg/go test/ls/cat 等白名单命令自动经 rtk 压缩输出（仅 bash/sh，需已安装 rtk）' },
    { key: 'AGENTDOCK_RTK_READ_ENABLED', label: 'RTK 读取压缩', kind: 'bool', hint: '开启后 read_file 返回的内容经 rtk 过滤（默认关闭，需已安装 rtk）。过滤后的内容不是逐字节原文，不要当作精确补丁源' },
    { key: 'AGENTDOCK_RTK_READ_LEVEL', label: 'RTK 读取过滤档位', kind: 'enum', options: [{ value: 'minimal', label: 'minimal（去注释，保留函数体）' }, { value: 'aggressive', label: 'aggressive（只留签名骨架）' }, { value: 'none', label: 'none（不过滤）' }], hint: 'rtk read 的过滤强度，默认 minimal。aggressive 会折叠函数体，改代码前请谨慎使用' },
  ],
};

const CAPABILITY_GROUP: FieldGroup = {
  group: '能力',
  icon: Monitor,
  fields: [
    { key: 'AGENTDOCK_MCP_APPS_MODE', label: 'MCP Apps 模式', kind: 'enum', options: [{ value: 'full', label: '完整' }, { value: 'compact', label: '紧凑' }, { value: 'off', label: '关闭' }] },
    { key: 'AGENTDOCK_BROWSER_ENABLED', label: '浏览器自动化', kind: 'bool' },
    { key: 'AGENTDOCK_BROWSER_CDP_URL', label: 'CDP 地址', kind: 'text', hint: '留空则自动发现或新启浏览器' },
    { key: 'AGENTDOCK_BROWSER_REUSE_EXISTING_CDP', label: '复用已有浏览器', kind: 'bool' },
    { key: 'AGENTDOCK_ACP_ENABLED', label: 'ACP 编码代理', kind: 'bool' },
    { key: 'AGENTDOCK_ACP_DEFAULT_PROFILE', label: '默认 ACP Profile', kind: 'text' },
    { key: 'AGENTDOCK_MANUAL_LLM_ENABLED', label: '手动推理桥接', kind: 'bool', hint: '开放 /v1/responses（SSE）与精简 2 工具 /mcp/manual；支持热切换，其余调优参数重启生效' },
  ],
};

const OBSERVABILITY_GROUP: FieldGroup = {
  group: '可观测性',
  icon: FileClock,
  fields: [
    { key: 'AGENTDOCK_USAGE_COUNT_MODE', label: 'Token 估算方式', kind: 'enum', options: [{ value: 'tiktoken', label: 'tiktoken (cl100k_base 默认)' }, { value: 'chars', label: 'chars (按字符数 / 4)' }], hint: '用于工具调用统计与手动推理的 Token 估算' },
    { key: 'AGENTDOCK_TRACE_MODE', label: '调用追踪', kind: 'enum', options: [{ value: 'disk', label: '磁盘' }, { value: 'memory', label: '内存' }, { value: 'off', label: '关闭' }], hint: '磁盘模式额外保存追踪文件。内存模式只保留本次进程的记录。默认使用磁盘，两种模式默认不限记录条数' },
    { key: 'AGENTDOCK_TRACE_RETENTION_DAYS', label: '磁盘追踪保留天数', kind: 'int', min: 0, max: 30, hint: '默认 0，磁盘追踪记录永久保留；也可设置 1–30 天' },
    { key: 'AGENTDOCK_TRACE_ARCHIVE_DAYS', label: '磁盘追踪归档天数', kind: 'int', min: 0, max: 3650, hint: '默认 0，不压缩。设置 N 后，超过 N 天的追踪文件自动用 zstd 最高压缩率转成 .jsonl.zst，仍可在「调用追踪」页查询；必须小于保留天数' },
    { key: 'AGENTDOCK_TRACE_COMMAND_REDACT_ENABLED', label: '命令预览脱敏', kind: 'bool', hint: '开启（默认）时，调用追踪中命令/stdout/stderr 与错误、diff 预览会遮蔽 password/token 等凭据样值。关闭时这些内容原样展示并落盘到 ~/.agentdock/traces，请谨慎在本机以外使用。' },
    { key: 'AGENTDOCK_OUTPUT_SPILL_RETENTION_DAYS', label: '命令溢出文件保留天数', kind: 'int', min: 0, max: 365, hint: '默认 7 天；只清理 ~/.agentdock/tmp 下的 command-output-* 外挂文件（命令输出截断时写出的完整输出）。设为 0 表示永久保留、不自动清理，与「磁盘追踪保留天数」的 0 语义一致。范围 0–365 天' },
    { key: 'AGENTDOCK_NETWORK_CAPTURE_ENABLED', label: '网络抓包', kind: 'bool', hint: '抓包记录在内存中按条数保留，Core 重启后清空' },
    { key: 'AGENTDOCK_NETWORK_CAPTURE_MAX', label: '抓包记录上限', kind: 'int', min: 1, max: 2000, hint: '范围 1–2,000 条，达到上限后淘汰最早的记录' },
    { key: 'AGENTDOCK_TASK_ID_REQUIRED', label: '强制任务 ID', kind: 'bool', hint: '默认关闭。开启后除 task_create / task_manage 外，每次工具调用都必须带 task_id，缺失会被拒绝并提示先建任务；模型需先调 task_create 拿到 task_id' },
  ],
};

const FILE_GROUP: FieldGroup = {
  group: '文件读取',
  icon: FileText,
  fields: [
    { key: 'AGENTDOCK_READ_MAX_LINES', label: '读文件默认行数上限', kind: 'int', min: 1, max: 20000, hint: 'read_file 单次最多返回多少行（默认 2000，对齐 pi read）。超出部分用 start_line 续读' },
    { key: 'AGENTDOCK_READ_MAX_BYTES', label: '读文件默认字节上限 (B)', kind: 'int', min: 1, max: 4194304, hint: 'read_file 单次最多返回多少字节（默认 51200，即 50KB）。行数与字节先到为准' },
  ],
};

const MANUAL_LLM_GROUP: FieldGroup = {
  group: '手动推理调优',
  icon: SlidersHorizontal,
  fields: [
    { key: 'AGENTDOCK_MANUAL_LLM_MODELS', label: '手动推理模型别名', kind: 'text', hint: '逗号分隔，例如 gemini4neon。重启 Core 后，启用桥接时 /v1/models 会列出这些别名；留空则只列出从请求中观测到的模型。' },
    { key: 'AGENTDOCK_MANUAL_LLM_PREVIEW_BYTES', label: '摘要预览上限 (B)', kind: 'int', min: 256, max: 32768, hint: 'wait 单条消息内联预览字节阈值（默认 1800），超出需按需切片' },
    { key: 'AGENTDOCK_MANUAL_LLM_SLICE_BYTES', label: '默认切片大小 (B)', kind: 'int', min: 512, max: 131072, hint: 'history/prompt 默认单次 UTF-8 分片字节数（默认 4096）' },
    { key: 'AGENTDOCK_MANUAL_LLM_MAX_SLICE_BYTES', label: '最大切片上限 (B)', kind: 'int', min: 512, max: 131072, hint: 'history/prompt 单次 max_bytes 允许上限（默认 16384）' },
    { key: 'AGENTDOCK_MANUAL_LLM_WAIT_MS', label: '默认长轮询 (ms)', kind: 'int', min: 1000, max: 120000, hint: 'llm_wait 默认等待与提示词默认 wait_ms（默认 30000）' },
    { key: 'AGENTDOCK_MANUAL_LLM_MAX_WAIT_MS', label: '最大长轮询上限 (ms)', kind: 'int', min: 1000, max: 120000, hint: 'wait_ms 硬上限，建议低于反向代理/Workers 超时（默认 55000）' },
    { key: 'AGENTDOCK_MANUAL_LLM_MAX_PENDING', label: '待处理队列上限', kind: 'int', min: 1, max: 512, hint: '同时排队或进行中的 /v1/responses 请求数上限（默认 32）' },
    { key: 'AGENTDOCK_MANUAL_LLM_CACHE_MAX_RESPONSES', label: '完成轮次缓存上限', kind: 'int', min: 16, max: 4096, hint: '保留历史切片、previous_response_id 与增量去重缓存（默认 256）' },
    { key: 'AGENTDOCK_MANUAL_LLM_CACHE_TTL_SEC', label: '会话缓存保留 (s)', kind: 'int', min: 60, max: 86400, hint: '已完成请求与会话上下文缓存有效期（默认 1800 秒）' },
    { key: 'AGENTDOCK_MANUAL_LLM_KEEPALIVE_MS', label: 'SSE 心跳间隔 (ms)', kind: 'int', min: 1000, max: 60000, hint: '人工推理期间 /v1/responses 保活帧间隔（默认 15000）' },
    { key: 'AGENTDOCK_MANUAL_LLM_CACHE_MAX_IMAGE_MB', label: '历史图片内存上限 (MB)', kind: 'int', min: 1, max: 512, hint: '已完结轮次在内存中保留的图片二进制字节预算（默认 32 MB）' },
  ],
};

const LEFT_COLUMN_GROUPS: FieldGroup[] = [SERVICE_GROUP, COMMAND_GROUP, FILE_GROUP];
const RIGHT_COLUMN_GROUPS: FieldGroup[] = [CAPABILITY_GROUP, OBSERVABILITY_GROUP];

/** 所有带整数上下界的字段，用于保存前的范围校验（不限分组）。 */
const ALL_INT_FIELDS: Field[] = [
  ...LEFT_COLUMN_GROUPS,
  ...RIGHT_COLUMN_GROUPS,
  MANUAL_LLM_GROUP,
].flatMap((group) => group.fields);

/**
 * 轮询等待 Core 重新应答。
 *
 * 重启 Core 会杀掉正在处理本请求的进程，所以接口必须先返回「正在重启」、
 * 再由后台真正重启。Core 重新初始化要十几秒（加载追踪归档、恢复索引），
 * 期间所有接口都连不上——这里按秒轮询，直到它真的回来。
 */
async function waitForCore(timeoutMs = 90_000): Promise<boolean> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 1000));
    try {
      await api.status();
      return true;
    } catch {
      // Core 还没起来，继续等。
    }
  }
  return false;
}

function FieldRow({ field, value, onChange, pending, dirty }: {
  field: Field;
  value: string;
  onChange: (v: string) => void;
  /** 该项已保存但尚未生效（需重启 Core） */
  pending?: boolean;
  /** 当前草稿已修改但未保存 */
  dirty?: boolean;
}) {
  return (
    <div className={`flex flex-col gap-2 rounded-lg border px-3 py-2.5 sm:flex-row sm:items-center sm:justify-between sm:gap-4 ${dirty ? 'border-sky-500/40 bg-sky-500/5' : 'border-border/50 bg-card/40'}`}>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-xs font-medium">{field.label}</span>
          <code className="rounded bg-muted/50 px-1 py-0.5 font-mono text-[10px] text-muted-foreground/75">{field.key}</code>
          {dirty && (
            <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-600 dark:text-sky-400">
              未保存
            </span>
          )}
          {pending && (
            <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-500" title="已保存到配置文件，重启 Core 后生效">
              待重启生效
            </span>
          )}
        </div>
        {field.hint && <div className="mt-1 text-[11px] leading-relaxed text-muted-foreground">{field.hint}</div>}
      </div>
      <div className="flex shrink-0 items-center justify-end">
        {field.kind === 'bool' ? (
          <button
            onClick={() => onChange(value === 'true' ? 'false' : 'true')}
            className={`relative h-6 w-11 shrink-0 rounded-full transition-colors ${value === 'true' ? 'bg-emerald-500/80' : 'bg-muted'}`}
            role="switch"
            aria-checked={value === 'true'}
            aria-label={field.label}
          >
            <span className={`absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-all ${value === 'true' ? 'left-[22px]' : 'left-0.5'}`} />
          </button>
        ) : field.kind === 'enum' ? (
          <Dropdown
            ariaLabel={field.label}
            value={value}
            onChange={onChange}
            options={(field.options ?? []).map((o) => ({ value: o.value, label: o.label }))}
            className="w-full px-2 py-1.5 text-xs sm:w-52"
          />
        ) : (
          <input
            type={field.kind === 'int' ? 'number' : 'text'}
            value={value}
            min={field.min}
            max={field.max}
            onChange={(e) => onChange(e.target.value)}
            className="glass-control w-full rounded-md px-2.5 py-1.5 font-mono text-xs outline-none sm:w-52"
          />
        )}
      </div>
    </div>
  );
}

const CONFIG_SECTIONS = [
  { id: 'runtime', label: '运行配置', icon: Settings2 },
  { id: 'preferences', label: '工具与高亮', icon: Wrench },
  { id: 'plugins', label: '插件', icon: Puzzle },
  { id: 'mcp', label: 'MCP 服务器', icon: Plug },
] as const;

export default function ConfigPage() {
  const [section, setSection] = useState<(typeof CONFIG_SECTIONS)[number]['id']>('runtime');

  return (
    <div className="space-y-4">
      <nav aria-label="配置类别" className="flex flex-wrap gap-1.5">
        {CONFIG_SECTIONS.map(({ id, label, icon: Icon }) => (
          <button
            key={id}
            type="button"
            aria-pressed={section === id}
            onClick={() => setSection(id)}
            className={`inline-flex min-h-8 items-center gap-1.5 rounded-[10px] px-3 text-xs font-medium ${section === id ? 'glass-primary text-primary-foreground' : 'glass-control text-muted-foreground hover:text-foreground'}`}
          >
            <Icon size={14} aria-hidden="true" /> {label}
          </button>
        ))}
      </nav>
      <Suspense fallback={<Panel className="p-5 text-sm text-muted-foreground"><span role="status">正在加载配置…</span></Panel>}>
        {section === 'plugins' && <PluginSettings />}
        {section === 'mcp' && <MCPSettings />}
      </Suspense>
      {section === 'preferences' && (
        <div className="space-y-4">
          <ToolProfiles />
          <CodeHighlightSettings />
          <TraceListSettings />
          <TmpFilesSettings />
        </div>
      )}
      {section === 'runtime' && <RuntimeConfig />}
    </div>
  );
}

function RuntimeConfig() {
  const [config, setConfig] = useState<AppConfig | null>(null);
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [restarting, setRestarting] = useState(false);
  const [showAdvanced, setShowAdvanced] = useState(false);
  const [msg, setMsg] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);

  const load = () => {
    setLoading(true);
    api.config()
      .then((c) => { setConfig(c); setDraft({ ...c.values }); })
      .catch((e) => setMsg({ type: 'err', text: `加载配置失败：${e?.message || e}` }))
      .finally(() => setLoading(false));
  };
  useEffect(() => { load(); }, []);

  const changed = useMemo(() => {
    if (!config) return [] as string[];
    return Object.keys(draft).filter((k) => draft[k] !== config.values[k]);
  }, [config, draft]);

  const changedSet = useMemo(() => new Set(changed), [changed]);

  // 已落盘但尚未生效的项（需重启 Core）。保存成功后这些项的值已经进了配置文件，
  // 但运行中的 Core 仍用旧值，所以要把「待重启生效」显式标出来。
  const pendingKeys = useMemo(
    () => new Set(config?.pending ?? []),
    [config],
  );

  const advancedDirtyCount = useMemo(
    () => MANUAL_LLM_GROUP.fields.filter((f) => changedSet.has(f.key)).length,
    [changedSet],
  );
  const advancedPendingCount = useMemo(
    () => MANUAL_LLM_GROUP.fields.filter((f) => pendingKeys.has(f.key)).length,
    [pendingKeys],
  );

  const setField = (key: string, value: string) => setDraft((d) => ({ ...d, [key]: value }));

  const save = async () => {
    if (!changed.length) return;
    for (const { key, label, min, max } of ALL_INT_FIELDS) {
      if (min === undefined || max === undefined || !changed.includes(key)) continue;
      const raw = draft[key].trim();
      const value = Number(raw);
      if (!/^\d+$/.test(raw) || value < min || value > max) {
        setMsg({ type: 'err', text: `${label}须为 ${min}–${max} 的整数。` });
        return;
      }
    }
    setSaving(true);
    setMsg(null);
    const updates: Record<string, string> = {};
    changed.forEach((k) => (updates[k] = draft[k]));
    try {
      const r = await api.configUpdate(updates);
      setMsg({ type: 'ok', text: `已保存 ${r.updated} 项。${r.hint}` });
      setConfig((c) => (c
        ? { ...c, values: { ...c.values, ...updates }, pending: [...new Set([...(c.pending ?? []), ...Object.keys(updates)])] }
        : c));
    } catch (e: any) {
      setMsg({ type: 'err', text: `保存失败：${e?.message || e}` });
    } finally {
      setSaving(false);
    }
  };

  const restart = async () => {
    if (!window.confirm('重启 Core 会中断当前正在运行的任务，确定继续？')) return;
    setRestarting(true);
    setMsg(null);
    try {
      const r = await api.configRestart();
      setMsg({ type: 'ok', text: r.message || 'Core 正在重启…' });
      // Core 重启要重新初始化（加载追踪归档、恢复索引），实测要十几秒。
      // 固定等 1.5 秒就刷新必然落在 Core 还没起来的窗口里，配置页会一直挂
      // 「加载配置失败」且不会自愈——全局轮询能恢复，这一页不能。改成轮询等它回来。
      if (await waitForCore()) {
        await load();
        setMsg({ type: 'ok', text: 'Core 已重启，配置已重新载入。' });
      } else {
        setMsg({ type: 'err', text: 'Core 重启后未在预期时间内恢复，请刷新页面重试。' });
      }
    } catch (e: any) {
      setMsg({ type: 'err', text: `重启失败：${e?.message || e}` });
    } finally {
      setRestarting(false);
    }
  };

  if (loading && !config) {
    return <div className="flex items-center justify-center py-24 text-muted-foreground"><RefreshCw size={18} className="mr-3 animate-spin" /> 加载配置…</div>;
  }
  if (!config) {
    return (
      <Panel className="p-8 text-center">
        <AlertTriangle size={28} className="mx-auto text-red-500" />
        <div className="mt-3 text-sm">{msg?.text || '配置不可用'}</div>
        <button onClick={load} className="glass-control mt-4 rounded-lg px-4 py-2 text-sm">重试</button>
      </Panel>
    );
  }

  const renderGroup = (group: FieldGroup) => (
    <Panel key={group.group} className="p-4 sm:p-5">
      <SectionTitle icon={group.icon} title={group.group} hint={`${group.fields.length} 项`} />
      <div className="space-y-2">
        {group.fields.map((f) => (
          <FieldRow
            key={f.key}
            field={f}
            value={draft[f.key] ?? ''}
            onChange={(v) => setField(f.key, v)}
            dirty={changedSet.has(f.key)}
            pending={pendingKeys.has(f.key)}
          />
        ))}
      </div>
    </Panel>
  );

  return (
    <div className="space-y-4">
      <Panel className="sticky top-3 z-10 p-4 sm:p-5">
        <div className="flex flex-wrap items-center gap-3">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-sm font-semibold">环境变量与运行时配置</h2>
              {changed.length > 0 && <span className="rounded bg-sky-500/15 px-2 py-0.5 text-[11px] font-medium text-sky-600 dark:text-sky-400">{changed.length} 项未保存</span>}
              {pendingKeys.size > 0 && <span className="rounded bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-500">{pendingKeys.size} 项待重启生效</span>}
            </div>
            <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-muted-foreground">
              <span className="flex items-center gap-1"><Info size={12} /> {config.restart_hint}</span>
              {config.config_file && <span className="truncate font-mono text-muted-foreground/75">{config.config_file}</span>}
            </div>
          </div>
          <div className="flex shrink-0 flex-wrap gap-2">
            <button onClick={load} className="glass-control flex items-center gap-1.5 rounded-[10px] px-3 py-1.5 text-xs text-muted-foreground hover:text-foreground">
              <RefreshCw size={13} /> 重新加载
            </button>
            <button onClick={save} disabled={!changed.length || saving} className="glass-primary flex items-center gap-1.5 rounded-[10px] px-3 py-1.5 text-xs font-medium text-primary-foreground disabled:opacity-40">
              <Save size={13} /> {saving ? '保存中…' : '保存'}
            </button>
            <button onClick={restart} disabled={!config.restartable || restarting} className="glass-control flex items-center gap-1.5 rounded-[10px] px-3 py-1.5 text-xs text-amber-500 disabled:opacity-40" title={config.restartable ? '重启 Core' : 'Core 未由 launchd 管理，无法从这里重启'}>
              <RotateCw size={13} /> {restarting ? '重启中…' : '重启 Core'}
            </button>
          </div>
        </div>
        {msg && (
          <div className={`mt-3 flex items-center gap-2 rounded-lg px-3 py-2 text-xs ${msg.type === 'ok' ? 'bg-emerald-500/10 text-emerald-500' : 'bg-red-500/10 text-red-500'}`}>
            {msg.type === 'ok' ? <CheckCircle2 size={13} /> : <AlertTriangle size={13} />} {msg.text}
          </div>
        )}
        {!config.restartable && (
          <div className="mt-2.5 flex items-center gap-2 rounded-lg bg-amber-500/10 px-3 py-2 text-xs text-amber-500">
            <AlertTriangle size={13} /> 当前 Core 不是由 launchd 管理，自动重启不可用；保存后请手动重启 Core 生效。
          </div>
        )}
        {pendingKeys.size > 0 && (
          <div className="mt-2.5 flex flex-wrap items-center gap-2 rounded-lg bg-amber-500/10 px-3 py-2 text-xs text-amber-500">
            <AlertTriangle size={13} />
            <span>
              有 {pendingKeys.size} 项已保存到配置文件，但运行中的 Core 仍在用旧值，重启 Core 后才生效：
            </span>
            <span className="font-mono text-[11px] text-amber-500/80">{[...pendingKeys].join('、')}</span>
          </div>
        )}
      </Panel>

      {/* 左右两列各自独立纵向堆叠，避免跨列高度差产生大块留白 */}
      <div className="grid items-start gap-4 lg:grid-cols-2">
        <div className="space-y-4">
          {LEFT_COLUMN_GROUPS.map(renderGroup)}
        </div>
        <div className="space-y-4">
          {RIGHT_COLUMN_GROUPS.map(renderGroup)}
        </div>
      </div>

      {/* 高级调优参数默认折叠，避免撑长主配置网格 */}
      <Panel className="p-4 sm:p-5">
        <button
          type="button"
          onClick={() => setShowAdvanced((v) => !v)}
          aria-expanded={showAdvanced}
          className="flex w-full items-center gap-2 text-left"
        >
          <SlidersHorizontal size={16} className="shrink-0 text-muted-foreground" />
          <span className="text-sm font-semibold tracking-wide">高级：手动推理调优</span>
          <span className="text-xs text-muted-foreground">{MANUAL_LLM_GROUP.fields.length} 项（长轮询 / 分片 / 缓存预算）</span>
          {advancedDirtyCount > 0 && (
            <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-600 dark:text-sky-400">
              {advancedDirtyCount} 项未保存
            </span>
          )}
          {advancedPendingCount > 0 && (
            <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-500">
              {advancedPendingCount} 项待重启
            </span>
          )}
          <ChevronDown size={15} className={`ml-auto shrink-0 text-muted-foreground transition-transform ${showAdvanced ? 'rotate-180' : ''}`} />
        </button>
        {showAdvanced && (
          <div className="mt-4 grid gap-2 lg:grid-cols-2">
            {MANUAL_LLM_GROUP.fields.map((f) => (
              <FieldRow
                key={f.key}
                field={f}
                value={draft[f.key] ?? ''}
                onChange={(v) => setField(f.key, v)}
                dirty={changedSet.has(f.key)}
                pending={pendingKeys.has(f.key)}
              />
            ))}
          </div>
        )}
      </Panel>

      <Panel className="flex items-start gap-2.5 p-4 text-xs text-muted-foreground">
        <Bug size={15} className="mt-0.5 shrink-0" />
        <div>
          访问令牌、Nexus 配对与 Cloudflare 隧道在「远程访问」页管理；本页与该页都不回显密钥值。配置写入 <code className="rounded bg-muted/40 px-1">agentdock.env</code>，保留其它原有键，文件权限 0600。
        </div>
      </Panel>
    </div>
  );
}

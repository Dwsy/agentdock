import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { Search, ScrollText, CheckCircle2, XCircle, TriangleAlert, Clock3, Terminal, ListFilter, CheckCircle, Info, Wrench, FilePenLine, Tag, X, FolderGit2, ChevronDown, ChevronRight, ChevronLeft, ChevronsLeft, ListChecks, ArrowUpRight, Diff } from 'lucide-react';
import { api, type Traces as TracesData, type TraceRecord, type Task, type FileChange } from '../api';
import { Panel, SectionTitle, fmt, ms, relTime, shortPath } from '../ui';
import TraceDetail from '../components/TraceDetail';
import CopyButton from '../components/CopyButton';
import Dropdown from '../components/Dropdown';
import { recordDateTime } from '../lib/recordTime';
import { groupTracesByProject, type TraceProjectGroup } from '../lib/traceProjects';
import { TRACE_PAGE_SIZES, clampTracePageSize, pageTimeRange, nextBeforeId } from '../lib/tracePaging';
import { useTracePageSizePreference } from '../lib/tracePageSizePreference';
import { traceToolGroupLabel } from '../lib/traceToolGroups';
import { traceDisplayLabels, traceDisplayOutcome, traceOutcome } from '../lib/traceOutcome';
import { buildTraceRowModel, shouldShowTaskRow } from '../lib/traceRowModel';
import { usePersistedState } from '../lib/usePersistedState';
import { useStatusIconPreference } from '../lib/statusIconPreference';
import { moveListSelection } from '../lib/listKeyboard';
import { getDashboardHash, useDashboardHash, writeDashboardHash } from '../lib/useHashRoute';
import { readTraceFilters, traceFilterParams, traceHeaderToken, type TraceFilters } from '../lib/traceFilterUrl';

type StatusFilter = 'all' | 'ok' | 'fail';

function traceModeLabel(mode: string): string {
  switch (mode) {
    case 'off': return '未开启';
    case 'memory': return '内存';
    case 'disk': return '磁盘';
    default: return mode || '未知';
  }
}

/** 分组维度：内置「本地 UA」读 user_agent，其余读 upstream_headers 里同名的头。 */
type HeaderDimension = { key: string; label: string; read: (r: TraceRecord) => string };

/** 没有该头的记录归到这一组，避免它们从统计里静默消失。 */
const MISSING_VALUE = '未提供';
const LOCAL_UA_DIMENSION = '__local_ua';

/** 左侧列表的两种视图：按时间平铺，或按调用路径分组。 */
type ListMode = 'time' | 'project';

/**
 * 一条调用在左侧列表里的行：两种视图共用，避免两处渲染漂移。
 * 展示决策全部收进 buildTraceRowModel（纯函数、可单测），本组件只负责布局：
 * - 左侧状态色条（选中指示）+ 行内标题一行截断
 * - 次级行只放真正有区分度的信息：动作角标 / diff / 退出码 / 工具名
 * - 文件路径压成一行「主路径 + 其余计数」，完整列表在详情里
 * - 任务标题只在同批次同任务多行时才占位（shouldShowTaskRow）
 */
function TraceRow({ record, project, taskTitle, taskCountById, fileNames, selected, showStatusIcon, onSelect }: {
  record: TraceRecord;
  project?: Pick<TraceProjectGroup, 'name' | 'full'>;
  taskTitle?: string;
  taskCountById?: ReadonlyMap<string, number>;
  fileNames?: string[];
  selected: boolean;
  showStatusIcon: boolean;
  onSelect: () => void;
}) {
  const outcome = traceDisplayOutcome(record);
  const model = buildTraceRowModel({ record, taskCountById, relTime });
  const changes = record.file_changes ?? [];
  // 无 file_changes 时退回 file_names（只读文件名的调用只有文件名，这时路径本身即信息）。
  const fallbackPaths = changes.length === 0 && fileNames?.length ? [...new Set(fileNames)] : [];
  const displayTitle = model.titleIsPath ? shortPath(model.title) : model.title;
  const primaryDisplay = model.primaryPath ? shortPath(model.primaryPath) : fallbackPaths[0];
  const extraCount = model.titleIsPath
    ? model.extraPaths.length
    : [...new Set(changes.map((c) => c.path).filter(Boolean))].length - (model.primaryPath ? 1 : 0) + (model.primaryPath ? 0 : fallbackPaths.length);
  const showTask = shouldShowTaskRow(model);
  const metaText = model.meta.join(' · ');
  return (
    <div className={`trace-row relative rounded-[10px] ${selected ? 'is-selected' : ''} ${outcome === 'error' ? 'is-error' : ''}`}>
      {selected && <span aria-hidden="true" className="pointer-events-none absolute inset-y-2 left-0 w-0.5 rounded-full bg-primary" />}
      <button
        data-trace-id={record.id}
        data-selection-key={record.id}
        onClick={(event) => {
          event.currentTarget.focus({ preventScroll: true });
          onSelect();
        }}
        aria-current={selected ? true : undefined}
        aria-keyshortcuts="ArrowUp ArrowDown"
        className="flex w-full items-start gap-2 rounded-[10px] px-2.5 py-2 text-left outline-none"
      >
        {showStatusIcon && (outcome === 'error' ? <XCircle size={14} aria-hidden="true" className="mt-0.5 shrink-0 text-red-500" />
          : outcome === 'warning' ? <TriangleAlert size={14} aria-hidden="true" className="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400" />
          : outcome === 'running' ? <Clock3 size={14} aria-hidden="true" className="mt-0.5 shrink-0 text-amber-500" />
          : <CheckCircle2 size={14} aria-hidden="true" className="mt-0.5 shrink-0 text-emerald-500" />)}
        <span className="sr-only">{traceDisplayLabels[outcome]}</span>
        <div className="min-w-0 flex-1">
          {/* 主信息行：标题截断一行（完整文本在 title）；右侧是相对时间（时长 ≥1s 才并排，理由见 traceRowModel） */}
          <div className="flex items-start gap-2">
            <p className="min-w-0 flex-1 truncate text-xs font-medium leading-snug text-foreground" title={model.title}>
              {displayTitle}
            </p>
            {metaText && (
              <span className="flex shrink-0 items-center gap-1 pt-px text-[10px] tabular text-muted-foreground" title={model.titleIsPath ? model.title : undefined}>
                {metaText}
              </span>
            )}
          </div>
          {/* 次级行：只放能一眼区分的角标，不平铺所有身份字段 */}
          <div className="mt-1 flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[10px] text-muted-foreground">
            {model.badges.map((badge) => (
              <span
                key={badge.kind}
                className={
                  badge.kind === 'error'
                    ? 'shrink-0 rounded bg-red-500/10 px-1 font-medium text-red-600 dark:text-red-400'
                    : badge.kind === 'running' || badge.kind === 'warning'
                      ? 'shrink-0 rounded bg-amber-500/10 px-1 font-medium text-amber-600 dark:text-amber-400'
                      : 'shrink-0 rounded bg-muted/60 px-1 font-mono text-foreground/70'
                }
              >
                {badge.label}
              </span>
            ))}
            {model.actionLabel && <span className="shrink-0 rounded bg-muted/60 px-1 text-foreground/70">{model.actionLabel}</span>}
            {changes.length > 1 && <span className="shrink-0">{changes.length} 个文件</span>}
            {model.diffCounts && (
              <span className="flex shrink-0 items-center gap-1 tabular" title={`本次改动：新增 ${model.diffCounts.insertions} 行，删除 ${model.diffCounts.deletions} 行`}>
                <span className="sr-only">记录新增 {fmt.format(model.diffCounts.insertions)} 行，删除 {fmt.format(model.diffCounts.deletions)} 行</span>
                {model.diffCounts.insertions > 0 && <span aria-hidden="true" className="text-emerald-500">+{fmt.format(model.diffCounts.insertions)}</span>}
                {model.diffCounts.deletions > 0 && <span aria-hidden="true" className="text-red-500">−{fmt.format(model.diffCounts.deletions)}</span>}
              </span>
            )}
            {model.toolLabel && <span className="shrink-0 font-mono text-muted-foreground/70">{model.toolLabel}</span>}
            {record.command && <span title="命令"><Terminal size={11} className="shrink-0 text-amber-500" /></span>}
            {changes.length > 0 && <span title="文件变更"><FilePenLine size={11} className="shrink-0 text-violet-500" /></span>}
            {project && (
              <span className="flex min-w-0 max-w-32 items-center gap-1" title={project.full || project.name}>
                <FolderGit2 size={11} className="shrink-0" />
                <span className="truncate">{project.name}</span>
              </span>
            )}
            <span className="ml-auto flex shrink-0 items-center gap-2">
              <span className="font-mono text-muted-foreground/70">#{record.id}</span>
            </span>
          </div>
        </div>
      </button>
      {/* 文件行（压成一行）：主路径截断 + 其余文件计数；完整路径在 tooltip 与详情 */}
      {(primaryDisplay || extraCount > 0) && (
        <div className="flex min-w-0 items-center gap-1.5 px-2.5 pb-2 pl-8 pr-2 text-[11px] text-muted-foreground">
          <FilePenLine size={11} aria-hidden="true" className="shrink-0 text-muted-foreground/60" />
          {primaryDisplay && (
            <CopyButton text={model.primaryPath ?? primaryDisplay} label={`复制路径 ${model.primaryPath ?? primaryDisplay}`} className="glass-control inline-flex min-w-0 max-w-full items-center gap-1 rounded px-1.5 py-0.5 hover:text-foreground">
              <span className="min-w-0 truncate font-mono" title={model.primaryPath ?? primaryDisplay}>{primaryDisplay}</span>
            </CopyButton>
          )}
          {extraCount > 0 && <span className="shrink-0 text-muted-foreground/80">+{extraCount} 个文件</span>}
        </div>
      )}
      {/* 任务行：只在同批次同任务多行时值得占位（model 策略） */}
      {showTask && record.task_id && (
        <div className="flex min-w-0 items-center gap-1 px-2.5 pb-2 pl-8 pr-2 text-[11px] text-sky-600 dark:text-sky-400" title={taskTitle ? `${taskTitle} (${record.task_id})` : record.task_id}>
          <ListChecks size={11} className="shrink-0" />
          <span className="min-w-0 truncate font-mono">{taskTitle || record.task_id}</span>
        </div>
      )}
    </div>
  );
}

/** 一个项目分组：头可折叠，下面是该项目下的调用。 */
function ProjectBlock({
  group,
  taskTitleById,
  taskCountById,
  fileNames,
  selectedId,
  showStatusIcon,
  onSelect,
}: {
  group: TraceProjectGroup;
  taskTitleById?: Map<string, string>;
  taskCountById?: ReadonlyMap<string, number>;
  fileNames?: TracesData['file_names'];
  selectedId: number | null;
  showStatusIcon: boolean;
  onSelect: (record: TraceRecord) => void;
}) {
  const [open, setOpen] = useState(true);
  return (
    <div className="mb-1">
      <button
        onClick={(event) => {
          event.currentTarget.focus({ preventScroll: true });
          setOpen((v) => !v);
        }}
        aria-expanded={open}
        aria-keyshortcuts="ArrowUp ArrowDown"
        className="flex w-full items-center gap-1 rounded-md px-1.5 py-1 text-left text-[11px] text-muted-foreground hover:bg-muted/40 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
        title={group.full || group.name}
      >
        {open ? <ChevronDown size={13} className="shrink-0" /> : <ChevronRight size={13} className="shrink-0" />}
        <FolderGit2 size={13} className={`shrink-0 ${group.unclassified ? 'text-muted-foreground/50' : 'text-amber-400/80'}`} />
        <span className={`min-w-0 truncate font-medium ${group.unclassified ? 'italic' : ''}`}>{group.name}</span>
        <span className="ml-auto flex shrink-0 items-center gap-1.5 tabular text-[10px] text-muted-foreground/60">
          <span>{group.count}</span>
          {group.errors > 0 && <span className="text-red-500">{group.errors} 失败</span>}
          <span>{ms(group.avgMs)}</span>
        </span>
      </button>
      {open && group.records.map((record) => (
        <TraceRow key={record.id} record={record} taskTitle={record.task_id ? taskTitleById?.get(record.task_id) : undefined} taskCountById={taskCountById} fileNames={fileNames?.[record.id]} selected={selectedId === record.id} showStatusIcon={showStatusIcon} onSelect={() => onSelect(record)} />
      ))}
    </div>
  );
}

type History = { scope: string; index: number; pages: TracesData[] };
type LatestPage = { scope: string; data?: TracesData; error?: string };
const emptyRecords: TraceRecord[] = [];

export default function Traces({
  refreshKey,
  tasks,
  initialTraceId,
  onConsumedInitial,
  onOpenTask,
}: {
  refreshKey: number;
  tasks?: Task[];
  initialTraceId?: number;
  onConsumedInitial?: () => void;
  onOpenTask?: (taskId: string) => void;
}) {
  const hash = useDashboardHash();
  const filters = useMemo(() => readTraceFilters(hash), [hash]);
  const { tool: traceTool, task: traceTaskId, header: dimKey, headerToken } = filters;
  const tool = traceTool ?? 'all';
  const taskFilter = traceTaskId ?? '';
  const status = filters.status ?? 'all';
  const query = filters.query ?? '';
  // Draft only controls the input during the debounce. Page queries read the URL.
  const [draft, setDraft] = useState<{ hash: string; value: string }>();
  const q = draft?.hash === hash ? draft.value : query;
  const searchTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  // 列表行首状态图标默认隐藏：颜色文字已能表达状态。
  const [showStatusIcon] = useStatusIconPreference();
  const [selectedId, setSelectedId] = useState<number | null>(null);
  // 左侧列表视图切换：时间平铺 / 按项目分组（分组是展示投影，筛选轴不变）。
  const [listMode, setListMode] = usePersistedState<ListMode>('traces-list-mode', 'time');
  // 页大小偏好（档位/默认见 tracePaging）：实际请求以此为准，TRACE_PAGE_SIZE 仅兜底。
  const [pageSize, setPageSize] = useTracePageSizePreference();
  const [openFilter, setOpenFilter] = useState<'window' | 'headers'>();
  const windowId = useId();
  const headersId = useId();
  const [latest, setLatest] = useState<LatestPage>();
  const [savedHistory, setHistory] = useState<History>();
  const [paging, setPaging] = useState(false);
  const [pageError, setPageError] = useState<string>();
  const [retry, setRetry] = useState(0);
  const pageRequest = useRef<AbortController>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const headersToggle = useRef<HTMLButtonElement>(null);

  const outcome = status === 'ok' ? 'success' : status === 'fail' ? 'error' : undefined;
  const scope = JSON.stringify([traceTool, traceTaskId, outcome, query, pageSize, dimKey, headerToken]);
  const history = savedHistory?.scope === scope ? savedHistory : undefined;
  const browsing = history !== undefined;
  const refresh = browsing ? 0 : refreshKey;

  // A history traversal must reset pagination and cancel the previous page request
  // exactly as a filter change from the controls does.
  useEffect(() => {
    setHistory(undefined);
    setPaging(false);
    setPageError(undefined);
    setSelectedId(null);
    listRef.current?.scrollTo(0, 0);
    return () => {
      pageRequest.current?.abort();
      pageRequest.current = null;
    };
  }, [scope]);

  useEffect(() => {
    if (!initialTraceId) return;
    setSelectedId(initialTraceId);
    onConsumedInitial?.();
  }, [initialTraceId, onConsumedInitial, scope]);

  useEffect(() => {
    setDraft(undefined);
    return () => clearTimeout(searchTimer.current);
  }, [hash]);

  // 未切换条件时复用在途查询，避免轮询不断中断慢请求。
  const latestRequest = useRef<{ controller: AbortController; promise: Promise<TracesData> }>(null);
  useEffect(() => () => {
    latestRequest.current?.controller.abort();
    latestRequest.current = null;
  }, [browsing, scope, retry, pageSize]);

  useEffect(() => {
    if (browsing) return;
    if (!latestRequest.current) {
      const controller = new AbortController();
      const promise = api.traces({ limit: pageSize, beforeId: 0, tool: traceTool, taskId: traceTaskId, outcome, query, projects: true }, controller.signal)
        .finally(() => {
          if (latestRequest.current?.controller === controller) latestRequest.current = null;
        });
      latestRequest.current = { controller, promise };
    }
    let active = true;
    latestRequest.current.promise.then(
      (data) => {
        if (active) setLatest({ scope, data });
      },
      (error: unknown) => {
        if (active) setLatest((previous) => ({ scope, data: previous?.scope === scope ? previous.data : undefined, error: String(error) }));
      },
    );
    return () => { active = false; };
  }, [browsing, refresh, retry, scope, pageSize, traceTool, traceTaskId, outcome, query]);

  const index = history?.index ?? 0;
  const data = history?.pages[index] ?? (latest?.scope === scope ? latest.data : undefined);
  const pageRecords = data?.records ?? emptyRecords;
  const canNext = (history !== undefined && index + 1 < history.pages.length) ||
    (data?.has_more ?? pageRecords.length === pageSize);
  const pageTime = useMemo(() => pageTimeRange(pageRecords), [pageRecords]);
  const statusInfo = typeof data?.status === 'object' && data.status ? data.status : null;
  const mode = statusInfo?.mode ?? data?.mode ?? (typeof data?.status === 'string' ? data.status : '');
  const retained = statusInfo?.count ?? (mode === 'off' ? 0 : undefined);
  const retentionDays = statusInfo?.retention_days;
  const maxRecords = statusInfo?.max_records;
  const tools = [...new Set([...(data?.tools ?? latest?.data?.tools ?? []), ...(traceTool ? [traceTool] : [])])];
  const loadError = !browsing && latest?.scope === scope ? latest.error : undefined;

  // 维度列表按当前这批记录里真实出现过的头上发现，避免给空维度造死按钮。
  const headerDims = useMemo<HeaderDimension[]>(() => {
    const seen = new Set<string>();
    pageRecords.forEach((r) => Object.keys(r.upstream_headers || {}).forEach((k) => seen.add(k)));
    if (dimKey && dimKey !== LOCAL_UA_DIMENSION) seen.add(dimKey);
    return [
      { key: LOCAL_UA_DIMENSION, label: '本地 UA', read: (r: TraceRecord) => r.user_agent || '' },
      ...[...seen].sort().map((k) => ({ key: k, label: `上游 ${k}`, read: (r: TraceRecord) => r.upstream_headers?.[k] || '' })),
    ];
  }, [pageRecords, dimKey]);

  const dim = dimKey ? headerDims.find((d) => d.key === dimKey) : undefined;

  // 每组给次数、失败数与平均耗时；按次数降序，最吵的来源排最前。
  const groups = useMemo(() => {
    if (!dim) return [];
    const buckets = new Map<string, { count: number; errors: number; totalMs: number }>();
    pageRecords.forEach((r) => {
      const value = dim.read(r) || MISSING_VALUE;
      const bucket = buckets.get(value) || { count: 0, errors: 0, totalMs: 0 };
      bucket.count += 1;
      if (traceOutcome(r) === 'error') bucket.errors += 1;
      bucket.totalMs += r.duration_ms;
      buckets.set(value, bucket);
    });
    return [...buckets.entries()]
      .map(([value, b]) => ({ value, count: b.count, errors: b.errors, avgMs: b.totalMs / b.count }))
      .sort((a, b) => b.count - a.count || a.value.localeCompare(b.value));
  }, [pageRecords, dim]);

  const headerValue = headerToken && dimKey
    ? groups.find((group) => traceHeaderToken(dimKey, group.value) === headerToken)?.value
    : undefined;

  const taskById = useMemo(() => {
    const map = new Map<string, Task>();
    for (const t of tasks ?? []) {
      if (t.id) map.set(t.id, t);
    }
    return map;
  }, [tasks]);

  const taskTitleById = useMemo(() => {
    const map = new Map<string, string>();
    for (const [id, t] of taskById) {
      if (t.title) map.set(id, t.title);
    }
    return map;
  }, [taskById]);

  const taskOptions = useMemo(() => {
    const seen = new Map<string, { id: string; title: string; project?: string; updatedAt?: string }>();
    const add = (id: string) => {
      if (!id || seen.has(id)) return;
      const task = taskById.get(id);
      seen.set(id, {
        id,
        title: task?.title || id,
        project: task?.project,
        updatedAt: task?.updated_at,
      });
    };
    for (const r of pageRecords) {
      if (r.task_id) add(r.task_id);
    }
    for (const t of tasks ?? []) {
      if (t.id) add(t.id);
    }
    if (traceTaskId) add(traceTaskId);
    return [...seen.values()];
  }, [pageRecords, tasks, taskById, traceTaskId]);

  const rows = useMemo(
    () =>
      pageRecords.filter((r) => {
        if (tool !== 'all' && r.tool !== tool) return false;
        if (traceTaskId && r.task_id !== traceTaskId) return false;
        if (outcome && traceOutcome(r) !== outcome) return false;
        if (dim && headerToken && (headerValue === undefined || (dim.read(r) || MISSING_VALUE) !== headerValue)) return false;
        return true;
      }),
    [pageRecords, tool, traceTaskId, outcome, dim, headerToken, headerValue],
  );

  // 项目分组只对已筛选的行做投影：先走工具/状态/搜索/头值，再分项目。
  const projectPaths = data?.project_paths;
  const taskFirstProjection = data?.project_paths_task_first;
  const projectGroups = useMemo(
    () => groupTracesByProject(rows, projectPaths, { taskById, taskFirstProjection }),
    [rows, projectPaths, taskById, taskFirstProjection],
  );
  const projectByTraceId = useMemo(() => {
    const projects = new Map<number, TraceProjectGroup>();
    for (const group of projectGroups) {
      for (const record of group.records) projects.set(record.id, group);
    }
    return projects;
  }, [projectGroups]);

  const selected = rows.find((r) => r.id === selectedId) || rows[0];
  const errCount = rows.filter((r) => traceOutcome(r) === 'error').length;

  // 本页每个 task_id 出现几次：TraceRow 据此决定任务标题行是否值得占位
  // （同任务挤满整页时任务名没有区分度，反而挡住真正不同的信息）。
  const taskCountById = useMemo(() => {
    const counts = new Map<string, number>();
    for (const r of rows) {
      if (r.task_id) counts.set(r.task_id, (counts.get(r.task_id) ?? 0) + 1);
    }
    return counts;
  }, [rows]);

  const moveSelection = (event: KeyboardEvent<HTMLDivElement>) => {
    const key = moveListSelection(event);
    if (key !== undefined) setSelectedId(Number(key));
  };

  const resetSelection = () => {
    setSelectedId(null);
    listRef.current?.scrollTo(0, 0);
  };

  const loadNext = async () => {
    if (!data || !canNext || pageRequest.current) return;
    if (history && index + 1 < history.pages.length) {
      setHistory({ ...history, index: index + 1 });
      setPageError(undefined);
      resetSelection();
      return;
    }
    const beforeId = nextBeforeId(pageRecords);
    if (beforeId === undefined) return;
    const pages = history?.pages ?? [data];
    const controller = new AbortController();
    pageRequest.current = controller;
    setHistory({ scope, index, pages });
    setPaging(true);
    setPageError(undefined);
    try {
      const response = await api.traces({ limit: pageSize, beforeId, tool: traceTool, taskId: traceTaskId, outcome, query, projects: true }, controller.signal);
      if (controller.signal.aborted) return;
      const records = response.records ?? emptyRecords;
      const repeated = records.some((record) => record.id >= beforeId);
      if (repeated || records.length === 0) {
        setHistory({ scope, index, pages: [...pages.slice(0, index), { ...data, has_more: false }] });
        if (repeated) setPageError('当前 Core 不支持追踪游标，更新 Core 后可翻页。');
        return;
      }
      setHistory({ scope, index: index + 1, pages: [...pages, response] });
      resetSelection();
    } catch (error) {
      if (!controller.signal.aborted) setPageError(`翻页失败。${String(error)}`);
    } finally {
      if (pageRequest.current === controller) {
        pageRequest.current = null;
        setPaging(false);
      }
    }
  };

  const loadPrevious = () => {
    if (!history || index <= 0) return;
    setHistory({ ...history, index: index - 1 });
    setPageError(undefined);
    resetSelection();
  };

  const returnLatest = () => {
    pageRequest.current?.abort();
    pageRequest.current = null;
    setHistory(undefined);
    setPaging(false);
    setPageError(undefined);
    setRetry((value) => value + 1);
    resetSelection();
  };

  const updateFilters = (patch: Partial<TraceFilters>) => {
    const currentHash = getDashboardHash();
    if (currentHash !== hash) return;
    clearTimeout(searchTimer.current);
    writeDashboardHash('traces', traceFilterParams({ ...filters, query: q, ...patch }));
  };

  const changeSearch = (value: string) => {
    setDraft({ hash, value });
    clearTimeout(searchTimer.current);
    searchTimer.current = setTimeout(() => {
      if (value.trim() !== query) updateFilters({ query: value });
    }, 250);
  };

  const changeTool = (value: string) => updateFilters({ tool: value });
  const changeTaskFilter = (value: string) => updateFilters({ task: value });
  const changeStatus = (value: StatusFilter) => updateFilters({ status: value === 'all' ? undefined : value });

  const changePageSize = (value: string) => {
    const next = clampTracePageSize(value);
    if (next === pageSize) return;
    setPageSize(next);
    // 与 scope 变化一致：清 history/browsing 栈并以新 limit 重新拉最新一页。
    returnLatest();
  };

  const pageCount = history && history.pages.at(-1)?.has_more === false ? history.pages.length : undefined;
  const pagerButton = 'glass-control inline-flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 disabled:opacity-40';

  return (
    <Panel className="trace-workspace p-3 sm:p-5">
      <SectionTitle
        icon={ScrollText}
        title="调用追踪"
        hint={`本页匹配 ${fmt.format(rows.length)} 条 · ${fmt.format(errCount)} 条失败`}
        action={
          <div className="flex shrink-0 gap-1">
            {([['all', '全部', ListFilter], ['ok', '成功', CheckCircle], ['fail', '失败', XCircle]] as const).map(([k, label, Icon]) => (
              <button key={k} onClick={() => changeStatus(k)} aria-pressed={status === k} className={`glass-control flex items-center gap-1 rounded-md px-2 py-1 text-[11px] ${status === k ? 'text-foreground' : 'text-muted-foreground'}`}>
                <Icon size={12} /> {label}
              </button>
            ))}
          </div>
        }
      />

      <div className="mb-2 flex flex-wrap items-center gap-1.5" role="group" aria-label="工具与请求头筛选">
        <div className={`flex min-w-0 items-center rounded-md ${tool !== 'all' ? 'glass-chosen' : 'glass-control'}`}>
          <Wrench size={12} aria-hidden="true" className="ml-2 shrink-0 text-muted-foreground" />
          <Dropdown
            bare
            ariaLabel="按工具筛选"
            value={tool}
            onChange={changeTool}
            options={[
              { value: 'all', label: '全部工具' },
              ...tools.map((name) => ({
                value: name,
                label: name,
                group: traceToolGroupLabel(name),
                keywords: traceToolGroupLabel(name),
              })),
            ]}
            className="min-w-28 max-w-48 flex-1 px-1.5 py-1 text-[11px]"
          />
          {tool !== 'all' && (
            <button
              type="button"
              onClick={() => changeTool('all')}
              aria-label="清除工具筛选"
              title="清除工具筛选"
              className="shrink-0 rounded-md px-1.5 py-1 text-muted-foreground hover:text-foreground"
            >
              <X size={12} aria-hidden="true" />
            </button>
          )}
        </div>
        {(taskOptions.length > 0 || traceTaskId) && (
          <div className={`flex min-w-0 items-center rounded-md ${traceTaskId ? 'glass-chosen' : 'glass-control'}`}>
            <ListChecks size={12} aria-hidden="true" className="ml-2 shrink-0 text-sky-500" />
            <Dropdown
              bare
              searchable
              searchPlaceholder="搜索任务标题、ID 或项目…"
              ariaLabel="按任务筛选"
              value={taskFilter}
              onChange={changeTaskFilter}
              options={[
                { value: '', label: '全部任务' },
                ...taskOptions.map((item) => ({
                  value: item.id,
                  label: item.title !== item.id ? item.title : item.id,
                  hint: item.title !== item.id ? item.id : undefined,
                  meta: item.project || undefined,
                  time: item.updatedAt ? relTime(item.updatedAt) : undefined,
                  keywords: [item.id, item.title, item.project].filter(Boolean).join(' '),
                })),
              ]}
              className="max-w-44 flex-1 px-1.5 py-1 text-[11px]"
            />
            {traceTaskId && (
              <>
                {onOpenTask && (
                  <button
                    type="button"
                    onClick={() => onOpenTask(traceTaskId)}
                    title="查看任务详情"
                    className="inline-flex shrink-0 items-center gap-0.5 px-1.5 py-1 text-[11px] text-sky-600 hover:underline dark:text-sky-400"
                  >
                    详情 <ArrowUpRight size={11} aria-hidden="true" />
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => changeTaskFilter('')}
                  aria-label="清除任务筛选"
                  title="清除任务筛选"
                  className="shrink-0 rounded-md px-1.5 py-1 text-muted-foreground hover:text-foreground"
                >
                  <X size={12} aria-hidden="true" />
                </button>
              </>
            )}
          </div>
        )}
        <div className="ml-auto flex min-w-0 flex-wrap items-center gap-1.5">
          <button type="button" aria-expanded={openFilter === 'window'} aria-controls={windowId}
            onClick={() => setOpenFilter(openFilter === 'window' ? undefined : 'window')}
            className="glass-control flex items-center gap-1 rounded-md px-2 py-1 text-[11px] text-muted-foreground hover:text-foreground">
            <Info size={12} aria-hidden="true" />{statusInfo?.write_failed ? '追踪写盘异常' : mode === 'off' ? '追踪未开启' : '追踪信息'}
            <ChevronDown size={11} aria-hidden="true" className={openFilter === 'window' ? 'rotate-180' : ''} />
          </button>
          <div className={`flex min-w-0 items-center rounded-md ${dim && headerToken ? 'glass-chosen' : 'glass-control'}`}>
            <button ref={headersToggle} type="button" aria-expanded={openFilter === 'headers'} aria-controls={headersId}
              onClick={() => setOpenFilter(openFilter === 'headers' ? undefined : 'headers')}
              className="flex min-w-0 items-center gap-1 rounded-md px-2 py-1 text-[11px] text-muted-foreground hover:text-foreground">
              <Tag size={12} aria-hidden="true" className="shrink-0" />
              <span className="shrink-0">请求头分组</span>
              {dim && headerToken && (
                <span className="max-w-14 truncate sm:max-w-28 font-mono text-foreground" title={`${dim.label} · ${headerValue ?? '已筛选'}`}>
                  <span className="sr-only">{dim.label} · </span>{headerValue ?? '已筛选'}
                </span>
              )}
              <ChevronDown size={11} aria-hidden="true" className={`shrink-0 ${openFilter === 'headers' ? 'rotate-180' : ''}`} />
            </button>
            {dim && headerToken && (
              <button type="button" onClick={() => {
                updateFilters({ headerToken: undefined });
                headersToggle.current?.focus();
              }} className="shrink-0 rounded-md px-1.5 py-1 text-muted-foreground hover:text-foreground"
                aria-label="清除请求头值筛选" title="清除请求头值筛选">
                <X size={12} aria-hidden="true" />
              </button>
            )}
          </div>
        </div>
      </div>

      <div id={windowId} hidden={openFilter !== 'window'}>
        <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border border-border/50 bg-muted/10 px-3 py-2 text-xs text-muted-foreground">
          {mode && <span>追踪模式 <b className="text-foreground">{traceModeLabel(mode)}</b></span>}
          {retained !== undefined && <span>可查询索引 <b className="tabular text-foreground">{fmt.format(retained)}{maxRecords ? ` / ${fmt.format(maxRecords)}` : ''} 条</b></span>}
          {mode === 'disk' && statusInfo && <span>{retentionDays ? `磁盘保留 ${retentionDays} 天` : '磁盘永久保留'}</span>}
          {mode !== 'off' && maxRecords === 0 && <span>记录条数不限</span>}
          {!!maxRecords && retained === maxRecords && <span>索引已达条数上限</span>}
          {pageTime && <span>本页开始时间 {recordDateTime(pageTime.from)} 至 {recordDateTime(pageTime.to)}</span>}
          {statusInfo?.write_failed && <span role="status" className="text-amber-600 dark:text-amber-400">部分追踪待写入，Core 会重试</span>}
          {mode === 'off' && <span>可在配置页开启调用追踪</span>}
          {!mode && !pageTime && <span>暂无追踪信息</span>}
        </div>
      </div>

      {/* 请求头分组：选一个维度看聚合数字，点某组按该值筛选 */}
      <div id={headersId} hidden={openFilter !== 'headers'} className="mb-3 space-y-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[11px] text-muted-foreground">本页请求头</span>
          <Dropdown
            ariaLabel="选择请求头分组维度"
            value={dimKey ?? ''}
            onChange={(value) => updateFilters({ header: value, headerToken: undefined })}
            options={[
              { value: '', label: '不分组' },
              ...headerDims.map((d) => ({ value: d.key, label: d.label })),
            ]}
            className="min-w-36 max-w-64 px-2 py-1 text-[11px]"
          />
        </div>
        {dim && (
          <div className="scrollbar-thin relative max-h-44 overflow-y-auto rounded-xl border border-border/60 bg-muted/10 p-1.5">
            <div className="flex items-center gap-2 px-2 py-1 text-[10px] text-muted-foreground">
              <span className="min-w-0 flex-1 font-mono">{dim.label}</span>
              <span className="w-12 text-right">次数</span>
              <span className="w-12 text-right">失败</span>
              <span className="w-16 text-right">平均耗时</span>
            </div>
            {groups.map((g) => (
              <button
                key={g.value}
                aria-pressed={headerValue === g.value}
                onClick={() => updateFilters({ headerToken: headerValue === g.value ? undefined : traceHeaderToken(dim.key, g.value) })}
                className={`flex w-full items-center gap-2 rounded-lg px-2 py-1 text-left text-[11px] ${headerValue === g.value ? 'glass-chosen' : 'hover:bg-card/60'}`}
              >
                <span className="min-w-0 flex-1 truncate font-mono" title={g.value}>{g.value}</span>
                <span className="tabular w-12 text-right">{g.count}</span>
                <span className={`tabular w-12 text-right ${g.errors ? 'text-red-500' : 'text-muted-foreground/60'}`}>{g.errors}</span>
                <span className="tabular w-16 text-right text-muted-foreground">{ms(g.avgMs)}</span>
              </button>
            ))}
          </div>
        )}
      </div>

      <div className="trace-columns grid gap-3 lg:grid-cols-[minmax(15rem,32%)_minmax(0,1fr)]">
        {/* 左：列表（时间平铺 / 按项目分组） */}
        <div className="trace-list-pane min-w-0 rounded-xl border border-border/60 bg-muted/10 p-1.5">
          <div className="mb-1.5 space-y-1.5 border-b border-border/50 px-1 pb-1.5">
            <div className="glass-control flex min-w-0 items-center gap-1.5 rounded-lg px-2 py-1">
              <Search size={13} className="shrink-0 text-muted-foreground" />
              <input value={q} onChange={(e) => changeSearch(e.target.value)} aria-label="搜索调用历史" placeholder="搜索调用历史…" className="min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-muted-foreground" />
            </div>
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <div className="flex items-center gap-1" role="group" aria-label="列表排序">
                {([['time', '按时间', Clock3], ['project', '按项目', FolderGit2]] as const).map(([key, label, Icon]) => (
                  <button
                    key={key}
                    onClick={() => setListMode(key)}
                    aria-pressed={listMode === key}
                    className={`glass-control flex items-center gap-1 rounded-md px-2 py-1 text-[11px] ${listMode === key ? 'text-foreground' : 'text-muted-foreground'}`}
                  >
                    <Icon size={12} /> {label}
                  </button>
                ))}
              </div>
              {loadError && (
                <div role="alert" className="basis-full break-words text-xs text-muted-foreground">
                  查询失败。{loadError} <button type="button" className="text-primary underline" onClick={returnLatest}>重试</button>
                </div>
              )}
            </div>
          </div>
          {/* 让列表内绝对定位的 sr-only 标签也受滚动容器裁剪。 */}
          <div ref={listRef} role="group" aria-label="调用记录" onKeyDown={moveSelection}
            className="trace-list scrollbar-thin relative max-h-80 space-y-1 overflow-y-auto pr-1 sm:max-h-[645px]">
            {listMode === 'time'
              ? rows.map((r) => (
                <TraceRow key={r.id} record={r} project={projectByTraceId.get(r.id)} taskTitle={r.task_id ? taskTitleById.get(r.task_id) : undefined} taskCountById={taskCountById} fileNames={data?.file_names?.[r.id]} selected={selected?.id === r.id} showStatusIcon={showStatusIcon} onSelect={() => setSelectedId(r.id)} />
              ))
              : projectGroups.map((group) => (
                <ProjectBlock key={group.key || '__no_project__'} group={group} taskTitleById={taskTitleById} taskCountById={taskCountById} fileNames={data?.file_names} selectedId={selected?.id ?? null} showStatusIcon={showStatusIcon} onSelect={(record) => setSelectedId(record.id)} />
              ))}
            {!data && !loadError && <div role="status" className="py-8 text-center text-sm text-muted-foreground">正在查询调用追踪…</div>}
            {data && rows.length === 0 && (
              <div className="py-8 text-center text-sm text-muted-foreground">
                {mode === 'off' ? '可在配置页开启调用追踪' : '没有匹配的调用'}
              </div>
            )}
          </div>
          <footer className="mt-1.5 shrink-0 space-y-1 border-t border-border/50 px-1 pt-1.5">
            <nav aria-label="调用追踪分页" className="flex min-w-0 items-center justify-between gap-2">
              <Dropdown
                bare
                ariaLabel="每页条数"
                value={String(pageSize)}
                onChange={changePageSize}
                options={TRACE_PAGE_SIZES.map((size) => ({ value: String(size), label: `每页 ${size} 条` }))}
                className="glass-control inline-flex h-7 shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-2 text-[11px] tabular text-muted-foreground hover:text-foreground focus-visible:outline-2"
              />
              <div className="flex shrink-0 items-center gap-1">
                {browsing && (
                  <button type="button" onClick={returnLatest} aria-label="返回最新" title="返回最新并恢复自动刷新" className={pagerButton}>
                    <ChevronsLeft size={14} aria-hidden="true" />
                  </button>
                )}
                <button type="button" disabled={paging || index <= 0} onClick={loadPrevious} aria-label="上一页" title="上一页" className={pagerButton}>
                  <ChevronLeft size={14} aria-hidden="true" />
                </button>
                <span role="status" aria-atomic="true" className="tabular whitespace-nowrap px-0.5 text-[11px] text-muted-foreground">
                  第 {index + 1} 页
                  {pageCount !== undefined && <span className="sr-only">，共 {pageCount} 页</span>}
                </span>
                <button type="button" disabled={paging || !canNext} onClick={() => void loadNext()} aria-label="下一页" title="下一页" className={pagerButton}>
                  <ChevronRight size={14} aria-hidden="true" />
                </button>
              </div>
            </nav>
            {paging && <div role="status" className="text-[11px] text-muted-foreground">正在查询第 {index + 2} 页…</div>}
            {pageError && (
              <div role="alert" className="break-words text-[11px] text-muted-foreground">
                {pageError}{canNext && <button type="button" className="ml-1 text-primary underline" onClick={() => void loadNext()}>重试</button>}
              </div>
            )}
          </footer>
        </div>

        {/* 右：详情 */}
        <div className="trace-detail-pane bg-trace-reading scrollbar-thin relative max-h-[680px] min-w-0 overflow-y-auto rounded-xl border border-border/60 p-3.5">
          {selected ? (
            <TraceDetail
              record={selected}
              taskTitle={selected.task_id ? taskTitleById.get(selected.task_id) : undefined}
              onOpenTask={onOpenTask}
              taskFilterActive={!!traceTaskId && traceTaskId === selected.task_id}
              onFilterTask={(id) => changeTaskFilter(id === traceTaskId ? '' : id)}
            />
          ) : (
            <div className="flex h-64 flex-col items-center justify-center gap-2 text-center">
              <ScrollText size={28} className="text-muted-foreground" />
              <div className="text-sm font-medium">选择一条调用</div>
              <div className="text-xs text-muted-foreground">左侧点开任意调用，查看完整命令、参数与结果</div>
            </div>
          )}
        </div>
      </div>
    </Panel>
  );
}

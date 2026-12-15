import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  Archive,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Circle,
  CircleAlert,
  CircleOff,
  FolderGit2,
  GitBranch,
  Inbox,
  ListChecks,
  ListOrdered,
  Search,
  ShieldAlert,
  X,
} from 'lucide-react';
import type { DragEvent } from 'react';
import { api, type Tasks as TasksData, type Alerts as AlertsData, type Task } from '../api';
import { Badge, Panel, fmt, relTime } from '../ui';
import { usePersistedState } from '../lib/usePersistedState';
import Dropdown from '../components/Dropdown';
import {
  ALL_PROJECTS,
  UNCLASSIFIED_PROJECT,
  buildProjectGroups,
  classifyStatus,
  normalizeProject,
  projectBasename,
  resolveSelectedProjectKey,
  scopeTasks,
  type StatusFilter,
  type TaskStatusKind,
} from '../lib/taskProjects';

/** 服务端搜索的返回上限，与 /internal/runtime/tasks 的 limit 上限一致。 */
const TASK_SEARCH_LIMIT = 200;

const STATUS_UI: Record<TaskStatusKind, { badge: string; dot: string }> = {
  active: { badge: 'bg-sky-500/10 text-sky-500', dot: 'bg-sky-500' },
  blocked: { badge: 'bg-amber-500/10 text-amber-500', dot: 'bg-amber-500' },
  pending: { badge: 'bg-violet-500/10 text-violet-500', dot: 'bg-violet-500' },
  completed: { badge: 'bg-emerald-500/10 text-emerald-500', dot: 'bg-emerald-500' },
  archived: { badge: 'bg-slate-500/10 text-slate-500', dot: 'bg-slate-500' },
  unknown: { badge: 'bg-muted/20 text-muted-foreground', dot: 'bg-muted-foreground/60' },
};

/** 常驻分段；待处理与其他只在有任务（或正被筛选）时出现。 */
const BASE_SEGMENTS: { kind: StatusFilter; label: string }[] = [
  { kind: 'all', label: '全部' },
  { kind: 'active', label: '进行中' },
  { kind: 'blocked', label: '阻塞' },
  { kind: 'completed', label: '已完成' },
  { kind: 'archived', label: '已归档' },
];

function fullTime(iso: string): string {
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? '-' : date.toLocaleString('zh-CN');
}

function updatedLabel(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '-';
  return `${relTime(iso)} · ${date.toLocaleDateString('zh-CN', { month: '2-digit', day: '2-digit' })}`;
}

function TaskCard({
  task,
  projectName,
  onOpen,
  draggable,
  onDragStart,
  onDragEnd,
  subtasks,
  subtasksOpen,
  onToggleSubtasks,
}: {
  task: Task;
  projectName: string | null;
  onOpen: (task: Task) => void;
  draggable?: boolean;
  onDragStart?: (event: DragEvent, task: Task) => void;
  onDragEnd?: () => void;
  /** 直接子任务（仅父卡传入，来自当前全量数据按 parent_id 过滤）。 */
  subtasks?: Task[];
  subtasksOpen?: boolean;
  onToggleSubtasks?: (task: Task) => void;
}) {
  const status = classifyStatus(task.status);
  const ui = STATUS_UI[status.kind];
  const total = Math.max(task.step_count, 0);
  const done = Math.min(Math.max(task.completed_step_count, 0), total || task.completed_step_count);
  const percent = total > 0 ? Math.round((done / total) * 100) : null;
  const stepLabel = task.current_step?.title
    ? `当前：${task.current_step.title}`
    : total > 0
      ? `步骤 ${done}/${total}`
      : '未拆步骤';
  const subs = task.subtask_progress;
  const subLabel = subs && subs.total > 0 ? `子任务 ${subs.completed}/${subs.total}` : null;
  const isChild = Boolean(task.parent_id);

  function handleClick() {
    onOpen(task);
  }

  return (
    <div
      role="button"
      tabIndex={0}
      draggable={draggable}
      onDragStart={draggable && onDragStart ? (event) => onDragStart(event, task) : undefined}
      onDragEnd={onDragEnd}
      onClick={handleClick}
      onKeyDown={(event) => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          handleClick();
        }
      }}
      className={`group w-full cursor-pointer rounded-xl border border-border/60 bg-card/60 p-3 text-left shadow-sm transition-colors hover:bg-card/80 focus-visible:outline-2 focus-visible:outline-offset-2 ${
        draggable ? 'cursor-grab active:cursor-grabbing' : ''
      }`}
    >
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
            <span className="min-w-0 truncate text-[13px] font-medium leading-snug" title={task.title}>{task.title}</span>
            <Badge className={ui.badge}>{status.label}</Badge>
            {isChild && (
              <span title="子任务" aria-label="子任务" className="inline-flex items-center gap-0.5 rounded bg-muted/30 px-1 py-0.5 text-[10px] text-muted-foreground">
                <GitBranch size={10} />
                子
              </span>
            )}
          </div>
          <div className="mt-1.5 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[11px] text-muted-foreground">
            {projectName && (
              <span className="inline-flex min-w-0 items-center gap-1" title={normalizeProject(task.project)}>
                <FolderGit2 size={11} className="shrink-0" />
                <span className="truncate">{projectName}</span>
              </span>
            )}
            <span className="inline-flex min-w-0 items-center gap-1">
              <ListOrdered size={11} className="shrink-0" />
              <span className="truncate">{stepLabel}</span>
            </span>
            {task.phase && <span>阶段 {task.phase}</span>}
          </div>
          {subLabel && (
            onToggleSubtasks ? (
              <button
                type="button"
                onClick={(event) => {
                  event.stopPropagation();
                  onToggleSubtasks(task);
                }}
                aria-expanded={Boolean(subtasksOpen)}
                aria-label={subtasksOpen ? '收起子任务' : '展开子任务'}
                title="展开子任务"
                className="mt-1.5 flex w-full items-center gap-2 rounded text-left hover:bg-card/60"
              >
                <GitBranch size={11} className="shrink-0 text-muted-foreground" />
                <span
                  className="h-1 flex-1 overflow-hidden rounded-full bg-muted/30"
                  role="progressbar"
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={subs ? Math.round((subs.completed / subs.total) * 100) : 0}
                  aria-label="子任务进度"
                >
                  <span
                    className="block h-full rounded-full bg-violet-500/70"
                    style={{ width: `${subs ? Math.round((subs.completed / subs.total) * 100) : 0}%` }}
                  />
                </span>
                <span className="text-[11px] text-muted-foreground">{subLabel}</span>
                <ChevronDown
                  size={12}
                  className={`shrink-0 text-muted-foreground transition-transform ${subtasksOpen ? '' : '-rotate-90'}`}
                />
              </button>
            ) : (
              <div className="mt-1.5 flex items-center gap-2">
                <GitBranch size={11} className="shrink-0 text-muted-foreground" />
                <div
                  className="h-1 flex-1 overflow-hidden rounded-full bg-muted/30"
                  role="progressbar"
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={subs ? Math.round((subs.completed / subs.total) * 100) : 0}
                  aria-label="子任务进度"
                >
                  <div
                    className="h-full rounded-full bg-violet-500/70"
                    style={{ width: `${subs ? Math.round((subs.completed / subs.total) * 100) : 0}%` }}
                  />
                </div>
                <span className="text-[11px] text-muted-foreground">{subLabel}</span>
              </div>
            )
          )}
          {task.summary && (
            <p className="mt-1.5 line-clamp-2 text-[11px] leading-relaxed text-muted-foreground">{task.summary}</p>
          )}
          {task.blocker && status.kind === 'blocked' && (
            <p className="mt-1.5 line-clamp-2 text-[11px] leading-relaxed text-amber-500/90" title={task.blocker}>
              阻塞：{task.blocker}
            </p>
          )}
        </div>
        <div className="flex shrink-0 flex-col items-end gap-1">
          <span className="whitespace-nowrap text-[11px] text-muted-foreground" title={fullTime(task.updated_at)}>
            {updatedLabel(task.updated_at)}
          </span>
          <ChevronRight size={14} className="text-muted-foreground transition-transform group-hover:translate-x-0.5" />
        </div>
      </div>
      {percent !== null && (
        <div className="mt-2 flex items-center gap-2">
          <div
            className="h-1 flex-1 overflow-hidden rounded-full bg-muted/30"
            role="progressbar"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={percent}
            aria-label="步骤进度"
          >
            <div className="h-full rounded-full bg-sky-500/70" style={{ width: `${percent}%` }} />
          </div>
          <span className="tabular w-9 text-right text-[11px] text-muted-foreground">{percent}%</span>
        </div>
      )}
      {subtasksOpen && subtasks !== undefined && (
        <div className="mt-2 space-y-1 border-t border-border/50 pt-2">
          {subtasks.length === 0 && (
            <p className="text-[11px] text-muted-foreground">没有直接子任务</p>
          )}
          {subtasks.map((child) => {
            const childStatus = classifyStatus(child.status);
            const childTotal = Math.max(child.step_count, 0);
            const childDone = Math.min(Math.max(child.completed_step_count, 0), childTotal || child.completed_step_count);
            return (
              <button
                key={child.id}
                type="button"
                onClick={(event) => {
                  event.stopPropagation();
                  onOpen(child);
                }}
                className="u-press flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left hover:bg-card/70"
              >
                <GitBranch size={11} className="shrink-0 text-muted-foreground" />
                <span className="min-w-0 flex-1 truncate text-[11px]" title={child.title}>{child.title}</span>
                <span className="tabular shrink-0 text-[10px] text-muted-foreground">{childDone}/{childTotal} 步</span>
                <Badge className={STATUS_UI[childStatus.kind].badge}>{childStatus.label}</Badge>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

type BoardColumn = {
  kind: TaskStatusKind;
  label: string;
  icon: typeof Circle;
  dotClass: string;
};

const BOARD_COLUMNS: BoardColumn[] = [
  { kind: 'active', label: '进行中', icon: Circle, dotClass: 'bg-sky-500' },
  { kind: 'blocked', label: '阻塞', icon: CircleAlert, dotClass: 'bg-amber-500' },
  { kind: 'pending', label: '待处理', icon: CircleOff, dotClass: 'bg-violet-500' },
  { kind: 'completed', label: '已完成', icon: CheckCircle2, dotClass: 'bg-emerald-500' },
  { kind: 'archived', label: '已归档', icon: Archive, dotClass: 'bg-slate-500' },
  { kind: 'unknown', label: '其他', icon: Circle, dotClass: 'bg-muted-foreground/60' },
];

export default function Tasks({
  data,
  alerts,
  onOpenTraces,
  onOpenTaskDetail,
  onRefresh,
}: {
  data: TasksData;
  alerts: AlertsData;
  onOpenTraces?: (taskId: string, traceId?: number) => void;
  /** 打开任务详情（应用层的弹窗，追踪页等处复用同一套）。 */
  onOpenTaskDetail?: (taskId: string) => void;
  /** 看板拖拽完成成功后立即刷新全量（与文件发布页同一套 onRefresh）。 */
  onRefresh?: () => void;
}) {
  const [q, setQ] = useState('');
  const [status, setStatus] = usePersistedState<StatusFilter>('tasks-status', 'all');
  const [projectKey, setProjectKey] = usePersistedState<string>('tasks-project-key', ALL_PROJECTS);
  const [doneOpen, setDoneOpen] = usePersistedState<boolean>('tasks-board-done-open', false);
  const [archiveOpen, setArchiveOpen] = usePersistedState<boolean>('tasks-board-archive-open', false);
  const [alertsOpen, setAlertsOpen] = useState(false);
  // 拖拽中的任务（仅本页内存态）与拖拽结果提示：提示是短命的，不必持久化。
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dragOverKind, setDragOverKind] = useState<TaskStatusKind | null>(null);
  const [boardHint, setBoardHint] = useState<{ kind: 'ok' | 'error' | 'info'; text: string } | null>(null);
  // 展开的父任务卡（卡片内一层子任务）；仅本页内存态，不必持久化。
  const [openSubtasksFor, setOpenSubtasksFor] = useState<string | null>(null);

  // 详情弹窗统一放在应用层：这里点开任务与追踪页点开是同一个弹窗。
  const openDetail = useCallback((task: Task) => {
    onOpenTaskDetail?.(task.id);
  }, [onOpenTaskDetail]);

  // 搜索走服务端：任务量上来后（本机已 678 条）本地过滤要靠一次拉全量，
  // 而服务端还能顺带匹配「任务改过的文件路径」，这是前端拿不到的数据。
  const [remote, setRemote] = useState<{ key: string; tasks: Task[]; matched: number } | null>(null);
  const needle = q.trim();
  useEffect(() => {
    if (!needle) {
      setRemote(null);
      return;
    }
    let cancelled = false;
    const timer = setTimeout(() => {
      api.tasks(TASK_SEARCH_LIMIT, needle)
        .then((result) => {
          if (cancelled) return;
          setRemote({
            key: needle,
            tasks: Array.isArray(result.tasks) ? result.tasks : [],
            matched: typeof result.matched_count === 'number' ? result.matched_count : result.count,
          });
        })
        .catch(() => {
          // 服务端搜索失败时退回本地过滤：输入框仍然可用，只是没有路径匹配。
          if (!cancelled) setRemote(null);
        });
    }, 250);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [needle]);

  const serverSearch = needle !== '' && remote?.key === needle;
  const groups = useMemo(() => buildProjectGroups(data.tasks), [data.tasks]);
  const searchGroups = useMemo(() => buildProjectGroups(remote?.tasks ?? []), [remote]);
  // 看板模式下 status 分段只做“滚到对应列 + 展开已完成列”的快捷定位，
  // 不再裁剪数据：scope 始终按 'all' 算，分列渲染看板，计数口径不变。
  const scope = useMemo(
    () => (serverSearch
      ? scopeTasks(searchGroups, { projectKey, query: '', status: 'all' })
      : scopeTasks(groups, { projectKey, query: q, status: 'all' })),
    [serverSearch, searchGroups, groups, projectKey, q],
  );
  const activeAlerts = alerts.alerts.filter((alert) => alert.active);
  const selectedGroup = groups.find((group) => group.key === projectKey) ?? null;
  const showProjectName = projectKey === ALL_PROJECTS;

  useEffect(() => {
    // 刷新后选择要跟随合并后的真实项目；消失或不唯一时才回到全部。
    if (projectKey === ALL_PROJECTS) return;
    const next = resolveSelectedProjectKey(groups, projectKey);
    if (next !== projectKey) setProjectKey(next);
  }, [groups, projectKey]);


  const selectProject = (key: string) => {
    setProjectKey(key);
  };

  const clearFilters = () => {
    setQ('');
    setStatus('all');
    setProjectKey(ALL_PROJECTS);
  };

  const segments = [
    BASE_SEGMENTS[0],
    BASE_SEGMENTS[1],
    BASE_SEGMENTS[2],
    ...(scope.statusCounts.pending > 0 || status === 'pending'
      ? [{ kind: 'pending' as const, label: '待处理' }]
      : []),
    ...BASE_SEGMENTS.slice(3),
    ...(scope.statusCounts.unknown > 0 || status === 'unknown'
      ? [{ kind: 'unknown' as const, label: '其他' }]
      : []),
  ];
  const countFor = (kind: StatusFilter) => (kind === 'all' ? scope.statusCounts.total : scope.statusCounts[kind]);
  const visibleLabel = `${fmt.format(scope.searched.length)} 条（看板列）`;
  const searchCapped = serverSearch && remote ? remote.matched > remote.tasks.length : false;

  // 看板列数据：已选中的项目/搜索范围已收敛进 scope，按状态分列即可；
  // 状态分段筛选（status）只保留已完成列的展开提示，不再裁列数据，
  // 避免点顶部「已完成」把其他列清空、看板失去拖拽目标列。
  const boardTasks = scope.searched;
  const columnTasks = useCallback((kind: TaskStatusKind) => {
    return boardTasks.filter((task) => classifyStatus(task.status).kind === kind);
  }, [boardTasks]);
  const scrollToColumn = useCallback((kind: TaskStatusKind) => {
    const el = document.querySelector<HTMLElement>(`[data-board-column="${kind}"]`);
    el?.scrollIntoView({ behavior: 'smooth', block: 'nearest', inline: 'start' });
  }, []);
  // 顶部状态分段点击：定位到对应列（已完成自动展开），不裁剪看板数据。
  const selectSegment = useCallback((kind: StatusFilter) => {
    setStatus(kind);
    if (kind === 'completed') setDoneOpen(true);
    if (kind === 'archived') setArchiveOpen(true);
    if (kind !== 'all') requestAnimationFrame(() => scrollToColumn(kind));
  }, [scrollToColumn, setArchiveOpen, setDoneOpen]);
  const visibleColumns = BOARD_COLUMNS.filter((column) => {
    if (column.kind === 'pending') return scope.statusCounts.pending > 0 || status === 'pending';
    if (column.kind === 'unknown') return scope.statusCounts.unknown > 0 || status === 'unknown';
    return true;
  });

  const canDragTask = useCallback((task: Task) => {
    const kind = classifyStatus(task.status).kind;
    return kind === 'active' || kind === 'blocked' || kind === 'pending';
  }, []);

  // 子任务展开的数据：直接子任务始终在 data.tasks 全量里（不受搜索/项目筛选影响），
  // 按 parent_id 本地过滤即可；搜索结果模式下父卡不在全量里时回退到当前看板数据。
  const childrenOf = useCallback((parentId: string) => {
    const fromAll = data.tasks.filter((task) => task.parent_id === parentId);
    if (fromAll.length > 0) return fromAll;
    return boardTasks.filter((task) => task.parent_id === parentId);
  }, [boardTasks, data.tasks]);

  const toggleSubtasks = useCallback((task: Task) => {
    setOpenSubtasksFor((current) => (current === task.id ? null : task.id));
  }, []);

  const onCardDragStart = useCallback((event: DragEvent, task: Task) => {
    if (!canDragTask(task)) {
      event.preventDefault();
      return;
    }
    setDraggingId(task.id);
    setBoardHint(null);
    event.dataTransfer.effectAllowed = 'move';
    event.dataTransfer.setData('text/plain', task.id);
    try {
      event.dataTransfer.setDragImage(event.currentTarget as HTMLElement, 16, 16);
    } catch {
      // 部分浏览器对自定义拖影有限制，失败不影响拖拽本身。
    }
  }, [canDragTask]);

  const onCardDragEnd = useCallback(() => {
    setDraggingId(null);
    setDragOverKind(null);
  }, []);

  // 拖拽到列的合法性与最终调用同一套判定：落点列必须是该任务当前状态能迁移到的列，
  // 否则 dragover 不 preventDefault（浏览器显示禁止放置），drop 也不发请求。
  const dragActionFor = useCallback((task: Task, target: TaskStatusKind): 'complete' | 'block' | 'resume' | null => {
    const from = classifyStatus(task.status).kind;
    if (from === target) return null;
    if (target === 'completed' && (from === 'active' || from === 'blocked' || from === 'pending')) return 'complete';
    if (target === 'blocked' && from === 'active') return 'block';
    if (target === 'active' && from === 'blocked') return 'resume';
    return null;
  }, []);

  const onColumnDragOver = useCallback((event: DragEvent, kind: TaskStatusKind) => {
    if (!draggingId) return;
    const task = boardTasks.find((item) => item.id === draggingId);
    if (!task || !dragActionFor(task, kind)) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = 'move';
    if (dragOverKind !== kind) setDragOverKind(kind);
  }, [boardTasks, dragActionFor, draggingId, dragOverKind]);

  const onColumnDragLeave = useCallback((kind: TaskStatusKind) => {
    setDragOverKind((prev) => (prev === kind ? null : prev));
  }, []);

  const onColumnDrop = useCallback(async (event: DragEvent, kind: TaskStatusKind) => {
    event.preventDefault();
    setDragOverKind(null);
    const taskId = draggingId ?? event.dataTransfer.getData('text/plain');
    setDraggingId(null);
    if (!taskId) return;
    const task = boardTasks.find((item) => item.id === taskId);
    if (!task) return;
    const action = dragActionFor(task, kind);
    if (!action) return;
    const verb = action === 'complete' ? '完成' : action === 'block' ? '标记阻塞' : '恢复进行中';
    // 乐观提示先行，失败按后端原话回弹说明（未评审/步骤未完都会明确拒绝）。
    setBoardHint({ kind: 'info', text: `正在${verb}「${task.title}」…` });
    try {
      await api.taskAction(taskId, action);
      setBoardHint({ kind: 'ok', text: `已${verb}「${task.title}」` });
      onRefresh?.();
    } catch (err) {
      const message = err instanceof Error ? err.message : `${verb}失败`;
      // 409 多为 final_review 未通过：卡片回原列，并把后端口径说清，不静默吞。
      setBoardHint({
        kind: 'error',
        text: action === 'complete' && message.includes('final_review')
          ? `「${task.title}」需先通过评审才能完成，请打开详情页走 final_review。`
          : `${verb}「${task.title}」失败：${message}`,
      });
    }
  }, [boardTasks, dragActionFor, draggingId, onRefresh]);

  return (
    <>
    <div className="task-workspace animate-float-in space-y-3">
      {/* 紧凑分段统计：点击即状态筛选，计数与右侧列表同源 */}
      <Panel className="p-1.5">
        <div className="flex items-stretch gap-1 overflow-x-auto scrollbar-thin">
          {segments.map((segment) => {
            const selected = status === segment.kind;
            return (
              <button
                key={segment.kind}
                onClick={() => selectSegment(segment.kind)}
                aria-pressed={selected}
                className={`u-press flex min-w-[86px] flex-1 flex-col items-start rounded-xl px-3 py-2 text-left transition-colors ${
                  selected ? 'glass-chosen text-foreground' : 'text-muted-foreground hover:bg-card/50 hover:text-foreground'
                }`}
              >
                <span className="text-[11px]">{segment.label}</span>
                <span className="tabular mt-0.5 text-lg font-semibold leading-none">{fmt.format(countFor(segment.kind))}</span>
              </button>
            );
          })}
          <div className="ml-auto hidden shrink-0 flex-col justify-center px-3 text-right sm:flex">
            <span className="text-xs text-muted-foreground">全量 {fmt.format(data.tasks.length)} 条</span>
            <span className="text-[11px] text-muted-foreground">计数基于全部任务</span>
          </div>
        </div>
        <div className="px-3 pb-1 pt-2 text-[11px] text-muted-foreground sm:hidden">
          已加载全部 {fmt.format(data.tasks.length)} 条任务；计数基于全部任务。
        </div>
      </Panel>

      {/* 全局告警是辅助区：默认折叠，计数常驻标题，展开后才占空间 */}
      <Panel className="px-3 py-2">
        <button
          onClick={() => setAlertsOpen((value) => !value)}
          aria-expanded={alertsOpen}
          className="u-press flex w-full items-center gap-2 text-left"
        >
          <ShieldAlert size={16} className={activeAlerts.length > 0 ? 'text-amber-500' : 'text-muted-foreground'} />
          <span className="text-sm font-semibold">全局告警</span>
          <Badge className={activeAlerts.length > 0 ? 'bg-amber-500/10 text-amber-500' : 'bg-muted/20 text-muted-foreground'}>
            {activeAlerts.length} 条活跃
          </Badge>
          <ChevronDown
            size={15}
            className={`ml-auto shrink-0 text-muted-foreground transition-transform ${alertsOpen ? '' : '-rotate-90'}`}
          />
        </button>
        <p className="mt-1 pl-6 text-[11px] text-muted-foreground">全局告警流 · 与项目筛选无归属关联</p>
        {alertsOpen && (
          activeAlerts.length > 0 ? (
            <div className="scrollbar-thin mt-3 grid max-h-64 gap-2 overflow-y-auto md:grid-cols-2">
              {activeAlerts.map((alert) => (
                <div key={alert.id} className="rounded-xl border border-amber-500/25 bg-amber-500/5 p-3">
                  <div className="text-xs font-medium">{alert.message}</div>
                  {alert.detail && <div className="mt-1 text-xs leading-relaxed text-muted-foreground">{alert.detail}</div>}
                </div>
              ))}
            </div>
          ) : (
            <p className="mt-3 text-xs text-muted-foreground">当前没有活跃告警。</p>
          )
        )}
      </Panel>

      <div className="grid gap-4 lg:grid-cols-[220px_minmax(0,1fr)] xl:grid-cols-[240px_minmax(0,1fr)]">
        {/* 桌面项目导航；移动端改用 select */}
        <aside className="hidden lg:block">
          <div className="task-project-nav">
            <Panel className="p-2">
              <div className="flex items-center justify-between px-2 py-1.5">
                <span className="text-[11px] font-semibold uppercase tracking-widest text-muted-foreground/70">项目</span>
                <span className="tabular text-[11px] text-muted-foreground">{groups.length}</span>
              </div>
              <button
                onClick={() => selectProject(ALL_PROJECTS)}
                aria-pressed={projectKey === ALL_PROJECTS}
                className={`u-press flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs ${
                  projectKey === ALL_PROJECTS ? 'glass-chosen text-foreground' : 'text-muted-foreground hover:bg-card/50 hover:text-foreground'
                }`}
              >
                <Inbox size={14} className="shrink-0" />
                <span className="min-w-0 flex-1 truncate">全部项目</span>
                <span className="tabular text-[11px] text-muted-foreground">{fmt.format(data.tasks.length)}</span>
              </button>
              <div className="scrollbar-thin mt-1 max-h-[calc(100dvh-15rem)] space-y-0.5 overflow-y-auto">
                {groups.map((group) => {
                  const basename = projectBasename(group.full);
                  // 重名项目只在第二行补最短父路径后缀，主行始终是 basename。
                  const parentSuffix = group.name.endsWith(`/${basename}`)
                    ? group.name.slice(0, -(basename.length + 1))
                    : '';
                  return (
                    <button
                      key={group.key || 'unclassified'}
                      onClick={() => selectProject(group.key)}
                      aria-pressed={projectKey === group.key}
                      title={group.full || '未分类'}
                      className={`u-press flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs ${
                        projectKey === group.key ? 'glass-chosen text-foreground' : 'text-muted-foreground hover:bg-card/50 hover:text-foreground'
                      }`}
                    >
                      <FolderGit2 size={14} className="shrink-0" />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate font-medium">{basename}</span>
                        {parentSuffix && (
                          <span className="mt-0.5 block truncate text-[11px] text-muted-foreground">{parentSuffix}</span>
                        )}
                      </span>
                      {(group.counts.active > 0 || group.counts.blocked > 0) && (
                        <span
                          className={`h-1.5 w-1.5 shrink-0 rounded-full ${group.counts.active > 0 ? STATUS_UI.active.dot : STATUS_UI.blocked.dot}`}
                          title={[group.counts.active > 0 ? `进行中 ${group.counts.active}` : '', group.counts.blocked > 0 ? `阻塞 ${group.counts.blocked}` : ''].filter(Boolean).join(' · ')}
                        />
                      )}
                      <span className="tabular w-5 shrink-0 text-right text-[11px] text-muted-foreground">{group.counts.total}</span>
                    </button>
                  );
                })}
              </div>
            </Panel>
          </div>
        </aside>

        <div className="min-w-0 space-y-3">
          <div className="lg:hidden">
            <Dropdown
              ariaLabel="选择项目"
              value={projectKey}
              onChange={selectProject}
              options={[
                { value: ALL_PROJECTS, label: `全部项目（${data.tasks.length}）` },
                ...groups.map((group) => ({
                  value: group.key,
                  label: `${group.name}（${group.counts.total}）`,
                })),
              ]}
              className="w-full px-3 py-2 text-sm"
            />
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <ListChecks size={15} className="text-muted-foreground" />
            <h2 className="min-w-0 break-words text-sm font-semibold">
              {selectedGroup ? <><span className="lg:hidden">任务</span><span className="hidden lg:inline">{selectedGroup.name}</span></> : '任务'}
            </h2>
            <span className="text-xs text-muted-foreground">{visibleLabel}</span>
            {searchCapped && remote && (
              <span
                className="rounded bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-500"
                title={`服务端匹配 ${fmt.format(remote.matched)} 条，只返回最新 ${fmt.format(remote.tasks.length)} 条`}
              >
                匹配 {fmt.format(remote.matched)} 条
              </span>
            )}
            <div className="glass-control ml-auto flex w-full min-w-0 items-center gap-2 rounded-lg px-3 py-1.5 sm:w-72">
              <Search size={14} className="shrink-0 text-muted-foreground" />
              <input
                value={q}
                onChange={(event) => setQ(event.target.value)}
                placeholder="搜索标题、项目或改过的文件路径"
                aria-label="搜索任务"
                className="min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-muted-foreground"
              />
              {q && (
                <button onClick={() => setQ('')} aria-label="清空搜索" className="u-press shrink-0 text-muted-foreground hover:text-foreground">
                  <X size={13} />
                </button>
              )}
            </div>
          </div>

          {boardHint && (
            <div
              role="status"
              className={`rounded-lg border px-3 py-2 text-xs ${
                boardHint.kind === 'error'
                  ? 'border-amber-500/40 bg-amber-500/10 text-amber-600 dark:text-amber-400'
                  : boardHint.kind === 'ok'
                    ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
                    : 'border-border/60 bg-card/50 text-muted-foreground'
              }`}
            >
              {boardHint.text}
            </div>
          )}

          <div className="space-y-3">
            {(() => {
              const anyColumnHasTasks = visibleColumns.some((column) => columnTasks(column.kind).length > 0);
              if (!anyColumnHasTasks) {
                return (
                  <Panel className="p-10 text-center">
                    <AlertTriangle size={24} className="mx-auto text-muted-foreground" />
                    <p className="mt-3 text-sm font-medium">没有匹配的任务</p>
                    <p className="mt-1 text-xs text-muted-foreground">当前项目、搜索与状态条件下没有结果。</p>
                    <button
                      onClick={clearFilters}
                      className="u-press glass-control mt-4 rounded-lg px-3 py-1.5 text-xs text-foreground"
                    >
                      清除搜索与筛选
                    </button>
                  </Panel>
                );
              }
              return (
                <div className="scrollbar-thin flex snap-x snap-mandatory gap-3 overflow-x-auto pb-1 lg:snap-none">
                  {visibleColumns.map((column) => {
                    const tasks = columnTasks(column.kind);
                    const Icon = column.icon;
                    const isCompletedColumn = column.kind === 'completed';
                    const isDropTarget = dragOverKind === column.kind;
                    const isArchivedColumn = column.kind === 'archived';
                    const canCollapse = isCompletedColumn || isArchivedColumn;
                    const updateOpen = isArchivedColumn ? setArchiveOpen : setDoneOpen;
                    const isCollapsed = canCollapse && !(isArchivedColumn ? archiveOpen : doneOpen);
                    return (
                      <section
                        key={column.kind}
                        data-board-column={column.kind}
                        aria-label={`${column.label}列`}
                        onDragOver={(event) => onColumnDragOver(event, column.kind)}
                        onDragLeave={() => onColumnDragLeave(column.kind)}
                        onDrop={(event) => void onColumnDrop(event, column.kind)}
                        className={`flex w-[300px] shrink-0 snap-start flex-col rounded-2xl border transition-colors sm:w-[320px] lg:w-auto lg:min-w-0 lg:flex-1 ${
                          isDropTarget
                            ? 'border-emerald-500/60 bg-emerald-500/5'
                            : 'border-border/60 bg-card/30'
                        }`}
                      >
                        <header className="flex items-center gap-2 px-3 pb-2 pt-3">
                          <span className={`h-2 w-2 shrink-0 rounded-full ${column.dotClass}`} />
                          <Icon size={14} className="shrink-0 text-muted-foreground" />
                          <h3 className="text-[13px] font-semibold">{column.label}</h3>
                          <span className="tabular ml-auto text-[11px] text-muted-foreground">{fmt.format(tasks.length)}</span>
                          {canCollapse && (
                            <button
                              onClick={() => updateOpen((value) => !value)}
                              aria-expanded={!isCollapsed}
                              aria-label={`${isCollapsed ? '展开' : '收起'}${column.label}列`}
                              className="u-press shrink-0 rounded-md p-1 text-muted-foreground hover:bg-card/60 hover:text-foreground"
                            >
                              <ChevronDown size={14} className={`transition-transform ${isCollapsed ? '-rotate-90' : ''}`} />
                            </button>
                          )}
                        </header>
                        {isCompletedColumn && (
                          <p className="px-3 pb-2 text-[11px] leading-relaxed text-muted-foreground">
                            拖卡片到这里尝试完成；未通过评审的任务会被拒绝，请打开详情走评审。
                          </p>
                        )}
                        {isCollapsed ? (
                          <button
                            onClick={() => updateOpen(true)}
                            className="u-press mx-2 mb-3 rounded-lg border border-dashed border-border/70 px-3 py-2 text-left text-xs text-muted-foreground hover:bg-card/50 hover:text-foreground"
                          >
                            {column.label} {tasks.length} 条，点击展开
                          </button>
                        ) : (
                          <div
                            className={`scrollbar-thin flex-1 space-y-2 overflow-y-auto px-2 pb-2 ${
                              tasks.length === 0 ? '' : 'max-h-[calc(100dvh-22rem)]'
                            }`}
                          >
                            {tasks.length === 0 && (
                              <p className="rounded-lg border border-dashed border-border/60 px-3 py-6 text-center text-[11px] text-muted-foreground">
                                暂无任务
                              </p>
                            )}
                            {tasks.map((task) => (
                              <TaskCard
                                key={task.id}
                                task={task}
                                projectName={showProjectName ? projectBasename(normalizeProject(task.project) || UNCLASSIFIED_PROJECT) : null}
                                onOpen={openDetail}
                                draggable={canDragTask(task)}
                                onDragStart={onCardDragStart}
                                onDragEnd={onCardDragEnd}
                                subtasks={task.subtask_progress && task.subtask_progress.total > 0 ? childrenOf(task.id) : undefined}
                                subtasksOpen={openSubtasksFor === task.id}
                                onToggleSubtasks={toggleSubtasks}
                              />
                            ))}
                          </div>
                        )}
                      </section>
                    );
                  })}
                </div>
              );
            })()}
          </div>
        </div>
      </div>
    </div>

    </>
  );
}

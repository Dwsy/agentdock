import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { FolderTree, FolderGit2, Search, Columns2, ChevronDown, ChevronRight, Clock3, ChartColumn, ListChecks, ArrowUpRight, X } from 'lucide-react';
import { api, type FileChanges as FileChangesData, type FileChange, type Tasks as TasksData } from '../api';
import { Panel, SectionTitle, Badge, fmt, relTime } from '../ui';
import HistoryChart from '../components/HistoryChart';
import Modal from '../components/Modal';
import Dropdown from '../components/Dropdown';
import { DEFAULT_HISTORY_SELECTION, HISTORY_RANGES, historyBounds, historyDateLabel, inHistoryBounds, localHistoryDate } from '../lib/historyStats';
import FileTree from '../components/FileTree';
import { buildProjectGroups } from '../lib/taskProjects';
import { changeDisplayPath, fileChangeKey, groupChangesByProject, type ChangeProjectGroup } from '../lib/changeProjects';
import FileChangePreview from '../components/FileChangePreview';
import CopyButton, { FileNameCopy } from '../components/CopyButton';
import { loadTraceDetail, traceChangeDiff, traceFileDiff } from '../lib/traceDetail';
import { usePersistedState } from '../lib/usePersistedState';
import { moveListSelection } from '../lib/listKeyboard';

function FileDetail({
  change,
  taskTitle,
  onOpenTask,
}: {
  change: FileChange;
  taskTitle?: string;
  onOpenTask?: (taskId: string) => void;
}) {
  const [tab, setTab] = usePersistedState<'diff' | 'render'>('file-detail-tab', 'diff');
  return (
    <div className="animate-fade-in">
      <div className="mb-3 flex flex-wrap items-start gap-3 rounded-xl border border-border/60 bg-card/40 p-3.5">
        <Badge className={change.action === 'create' ? 'bg-sky-500/10 text-sky-500' : change.action === 'delete' ? 'bg-red-500/10 text-red-500' : 'bg-violet-500/10 text-violet-500'}>{change.action}</Badge>
        <div className="min-w-0 flex-1">
          <FileNameCopy path={change.path} displayPath={change.path} className="text-xs" />
          <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-muted-foreground">
            <span className="flex items-center gap-1"><Clock3 size={11} /> {relTime(change.started_at)}</span>
            <span>{change.tool}</span>
            <span className="text-emerald-500">+{change.insertions || 0}</span>
            {change.deletions != null && <span className="text-red-500">-{change.deletions}</span>}
            {change.task_id && (
              onOpenTask ? (
                <button
                  type="button"
                  onClick={() => onOpenTask(change.task_id!)}
                  title={`${taskTitle || change.task_id} · 点击查看任务`}
                  className="inline-flex items-center gap-1 text-sky-600 hover:underline dark:text-sky-400"
                >
                  <ListChecks size={11} />
                  <span className="max-w-44 truncate">{taskTitle || change.task_id}</span>
                  <ArrowUpRight size={11} />
                </button>
              ) : (
                <span className="inline-flex items-center gap-1 text-sky-600 dark:text-sky-400" title={change.task_id}>
                  <ListChecks size={11} />
                  <span className="max-w-44 truncate">{taskTitle || change.task_id}</span>
                </span>
              )
            )}
          </div>
        </div>
        <CopyButton text={change.path} label="复制路径" />
      </div>

      <FileChangePreview change={change} tab={tab} onTabChange={setTab} />
    </div>
  );
}

function FileChangeDetail({
  change,
  summary,
  taskTitle,
  onOpenTask,
}: {
  change: FileChange;
  summary: boolean;
  taskTitle?: string;
  onOpenTask?: (taskId: string) => void;
}) {
  const [detail, setDetail] = useState<{ response?: Awaited<ReturnType<typeof loadTraceDetail>>; error?: string }>();
  const [retry, setRetry] = useState(0);
  const wantFull = change.truncated === true;
  useEffect(() => {
    if (!summary && !wantFull) return;
    const controller = new AbortController();
    loadTraceDetail(change.id, wantFull, api.traceDetail, controller.signal).then(
      (response) => {
        if (!controller.signal.aborted) setDetail({ response });
      },
      (error: unknown) => {
        if (!controller.signal.aborted) setDetail({ error: error instanceof Error ? error.message : String(error) });
      },
    );
    return () => controller.abort();
  }, [change.id, retry, summary, wantFull]);

  const trace = detail?.response?.detail;
  const fileDiff = useMemo(() => trace && traceFileDiff(trace), [trace]);
  if (!summary && !wantFull) return <FileDetail change={change} taskTitle={taskTitle} onOpenTask={onOpenTask} />;
  if (!detail) return <div role="status" className="py-8 text-center text-sm text-muted-foreground">正在读取文件差异…</div>;

  const record = trace?.record.file_changes?.find((item) => item.path === change.path && item.action === change.action && item.move_to === change.move_to);
  const file = record ? { ...change, ...record } : change;
  const diff = traceChangeDiff(file, fileDiff);
  const retryDetail = () => {
    setDetail(undefined);
    setRetry((value) => value + 1);
  };
  const fetchError = detail.error || (detail.response?.fullFailed && diff.truncated ? '未能读取完整 diff。' : undefined);
  const hasFile = Boolean(record || diff.text || !summary);
  return (
    <>
      {(fetchError || !hasFile) && (
        <div role="alert" className="mb-2 space-y-2 rounded-lg border border-border/60 p-4 text-sm text-muted-foreground">
          <p>{fetchError ?? '这条追踪没有对应的文件差异。'}</p>
          {fetchError && <button type="button" className="glass-control rounded-lg px-2.5 py-1.5 text-foreground" onClick={retryDetail}>重试</button>}
        </div>
      )}
      {hasFile && <FileDetail change={{ ...file, diff: diff.text, truncated: diff.truncated }} taskTitle={taskTitle} onOpenTask={onOpenTask} />}
    </>
  );
}

/** 项目分组：项目头可折叠，内部按文件树展示并合并同一文件的多次修改。 */
function ProjectGroupBlock({
  group,
  selectedId,
  onSelect,
}: {
  group: ChangeProjectGroup;
  selectedId: string | null;
  onSelect: (change: FileChange) => void;
}) {
  const [open, setOpen] = useState(true);
  const getPath = useCallback((c: FileChange) => changeDisplayPath(c, group), [group]);
  return (
    <div>
      <button
        onClick={(event) => {
          event.currentTarget.focus({ preventScroll: true });
          setOpen((v) => !v);
        }}
        aria-expanded={open}
        aria-keyshortcuts="ArrowUp ArrowDown"
        className="flex w-full items-center gap-1 rounded-md py-1 pr-2 text-left text-xs text-muted-foreground hover:bg-muted/40 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
        title={group.full || group.name}
      >
        {open ? <ChevronDown size={13} className="shrink-0" /> : <ChevronRight size={13} className="shrink-0" />}
        <FolderGit2 size={13} className={`shrink-0 ${group.matched ? 'text-amber-400/80' : 'text-muted-foreground/50'}`} />
        <span className={`min-w-0 truncate font-medium ${group.matched ? '' : 'italic'}`}>{group.name}</span>
        <span className="ml-auto flex shrink-0 items-center gap-1 text-[10px] tabular text-muted-foreground/60">
          <span>{group.changes.length}</span>
          {group.insertions > 0 && <span className="text-emerald-500">+{group.insertions}</span>}
          {group.deletions > 0 && <span className="text-red-500">-{group.deletions}</span>}
        </span>
      </button>
      {open && (
        group.changes.length === 0
          ? <div className="py-1 pl-7 text-[11px] text-muted-foreground">没有文件</div>
          : <div className="pl-3 pt-0.5">
              <FileTree
                changes={group.changes}
                selected={selectedId ?? undefined}
                onSelect={onSelect}
                getDisplayPath={getPath}
                className="pr-1"
              />
            </div>
      )}
    </div>
  );
}

export default function FileChanges({
  data,
  tasks,
  onOpenTask,
}: {
  data: FileChangesData;
  tasks: TasksData;
  onOpenTask?: (taskId: string) => void;
}) {
  const [q, setQ] = useState('');
  const [taskFilter, setTaskFilter] = usePersistedState('files-task-id', '');
  // 两种分组只是左侧选择器的视图切换；选中项、搜索、右侧详情共用一套状态。
  const [mode, setMode] = usePersistedState<'tree' | 'project'>('files-mode', 'tree');
  const [selection, setSelection] = useState(DEFAULT_HISTORY_SELECTION);
  const [statsOpen, setStatsOpen] = useState(false);
  const statsButton = useRef<HTMLButtonElement>(null);
  const closeStats = useCallback(() => {
    setStatsOpen(false);
    statsButton.current?.focus();
  }, []);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const taskById = useMemo(() => {
    const map = new Map<string, TasksData['tasks'][number]>();
    for (const t of tasks.tasks) {
      if (t.id) map.set(t.id, t);
    }
    return map;
  }, [tasks.tasks]);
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
    for (const change of data.changes) {
      if (change.task_id) add(change.task_id);
    }
    if (taskFilter) add(taskFilter);
    return [...seen.values()];
  }, [data.changes, taskById, taskFilter]);
  const today = localHistoryDate();
  const dated = useMemo(() => data.changes.map((change) => ({ change, date: localHistoryDate(change.started_at) })), [data.changes]);
  const dates = useMemo(() => dated.map(({ date }) => date), [dated]);
  const bounds = useMemo(() => selection.custom ?? historyBounds(selection.range, today, dates), [selection.custom, selection.range, today, dates]);
  const coverage = useMemo(() => historyBounds('all', today, dates), [today, dates]);
  const rangeLabel = selection.custom ? historyDateLabel(selection.custom) : HISTORY_RANGES.find(([range]) => range === selection.range)?.[1];
  const needle = q.trim().toLowerCase();
  const activeTaskId = taskFilter.trim();
  const matching = useMemo(() => dated.filter(({ change, date }) =>
    inHistoryBounds(date, bounds)
    && (!activeTaskId || change.task_id === activeTaskId)
    && (!needle || change.path.toLowerCase().includes(needle) || change.move_to?.toLowerCase().includes(needle))), [dated, bounds, activeTaskId, needle]);
  const filtered = useMemo(() => matching.map(({ change }) => change), [matching]);
  const points = useMemo(() => matching.map(({ change, date }) => ({
    date, first: change.insertions ?? 0, second: change.deletions ?? 0, count: 1,
  })), [matching]);
  const projectGroups = useMemo(() => buildProjectGroups(tasks.tasks), [tasks.tasks]);
  const grouped = useMemo(() => groupChangesByProject(filtered, projectGroups), [filtered, projectGroups]);
  const selected = filtered.find((c) => fileChangeKey(c) === selectedId) || filtered[0];
  const selectedKey = selected ? fileChangeKey(selected) : null;
  const status = typeof data.status === 'object' ? data.status : undefined;
  const summary = data.view === 'summary' || data.has_more !== undefined;
  const traceMode = data.mode ?? status?.mode ?? data.status;
  const note = [
    '浏览器本地日期',
    coverage && selection.range !== 'all' && `可查询记录 ${historyDateLabel(coverage)}`,
    status && status.max_records > 0 && status.count >= status.max_records && '追踪索引已达上限',
    data.has_more && `仅统计最新 ${fmt.format(data.changes.length)} 条文件变更`,
    data.ok && traceMode !== 'off' && !summary && '旧版 Core 仅提供最近样本',
    needle && '已应用路径搜索',
  ].filter(Boolean).join(' · ');

  return (
    <>
      <Panel className="min-w-0 p-3.5 sm:p-5">
        <SectionTitle
          icon={FolderTree}
          title="文件变更明细"
          action={
            <button ref={statsButton} type="button" aria-haspopup="dialog" onClick={() => setStatsOpen(true)}
              className="glass-control inline-flex shrink-0 items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-medium hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2">
              <ChartColumn size={14} aria-hidden="true" /> 编辑统计
            </button>
          }
        />
        <div className="grid min-w-0 gap-4 lg:grid-cols-[minmax(0,300px)_minmax(0,1fr)]">
          {/* 左：目录树 / 按任务项目分组 */}
          <div className="rounded-xl border border-border/60 bg-muted/10 p-2">
            <div className="glass-control mb-2 flex items-center gap-2 rounded-lg px-2.5 py-1.5">
              <Search size={14} aria-hidden="true" className="shrink-0 text-muted-foreground" />
              <input value={q} onChange={(e) => setQ(e.target.value)} aria-label="搜索文件路径" placeholder="搜索路径…" className="min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-muted-foreground" />
            </div>
            {(taskOptions.length > 0 || activeTaskId) && (
              <div className={`mb-2 flex items-center gap-1 rounded-lg px-2 py-1 ${activeTaskId ? 'glass-chosen' : 'glass-control'}`}>
                <ListChecks size={13} aria-hidden="true" className="shrink-0 text-sky-500" />
                <Dropdown
                  bare
                  searchable
                  searchPlaceholder="搜索任务标题、ID 或项目…"
                  ariaLabel="按任务筛选文件变更"
                  value={taskFilter}
                  onChange={setTaskFilter}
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
                  className="min-w-0 flex-1 px-1 py-0.5 text-xs"
                />
                {activeTaskId && (
                  <button
                    type="button"
                    onClick={() => setTaskFilter('')}
                    aria-label="清除任务筛选"
                    className="shrink-0 rounded p-0.5 text-muted-foreground hover:text-foreground"
                  >
                    <X size={12} />
                  </button>
                )}
              </div>
            )}
            <div className="mb-2 flex flex-wrap items-center gap-1 px-1">
              {([['tree', '目录树', FolderTree], ['project', '按项目', FolderGit2]] as const).map(([key, label, Icon]) => (
                <button
                  key={key}
                  onClick={() => setMode(key)}
                  aria-pressed={mode === key}
                  className={`glass-control flex items-center gap-1 rounded-md px-2 py-1 text-[11px] ${mode === key ? 'text-foreground' : 'text-muted-foreground'}`}
                >
                  <Icon size={12} /> {label}
                </button>
              ))}
              <span className="ml-auto tabular text-[11px] text-muted-foreground" title={bounds && historyDateLabel(bounds)}>
                {rangeLabel} · {fmt.format(filtered.length)} 条
              </span>
            </div>
            <div role="group" aria-label="文件变更记录" onKeyDown={(event) => {
              const key = moveListSelection(event);
              if (key !== undefined) setSelectedId(key);
            }} className="scrollbar-thin max-h-[640px] space-y-1 overflow-auto pr-1">
              {mode === 'tree' ? (
                <FileTree changes={filtered} selected={selectedKey ?? undefined} onSelect={(c) => setSelectedId(fileChangeKey(c))} />
              ) : (
                <>
                  {grouped.map((group) => (
                    <ProjectGroupBlock key={group.key || '__unclassified__'} group={group} selectedId={selectedKey} onSelect={(c) => setSelectedId(fileChangeKey(c))} />
                  ))}
                  {grouped.length === 0 && <div className="py-12 text-center text-sm text-muted-foreground">没有文件</div>}
                </>
              )}
            </div>
          </div>
          {/* 右：详情 */}
          <div className="min-w-0">
            {selected ? (
              <FileChangeDetail
                key={selected.id}
                change={selected}
                summary={summary}
                taskTitle={selected.task_id ? taskTitleById.get(selected.task_id) : undefined}
                onOpenTask={onOpenTask}
              />
            ) : (
              <div className="flex h-64 flex-col items-center justify-center gap-2 text-center">
                <Columns2 size={28} className="text-muted-foreground" />
                <div className="text-sm font-medium">选择一个文件</div>
                <div className="text-xs text-muted-foreground">左侧目录树中点开文件，查看左右对比 diff 或 Markdown 渲染</div>
              </div>
            )}
          </div>
        </div>
      </Panel>
      <Modal open={statsOpen} onClose={closeStats} title="文件编辑统计">
        <HistoryChart points={points} bounds={bounds} selection={selection} onSelection={setSelection}
          series={[{ label: '新增行', color: 'bg-emerald-500' }, { label: '删除行', color: 'bg-rose-500' }]}
          countLabel="文件变更条数" note={note}
          onFilterPeriod={(custom) => {
            setSelection((previous) => ({ ...previous, custom }));
            closeStats();
          }}
          empty={!data.ok ? '文件历史暂不可用' : traceMode === 'off' ? '调用追踪未开启，暂无文件历史' : '当前筛选没有文件变更'} />
      </Modal>
    </>
  );
}

import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import {
  Target, ListOrdered, GitBranch, Radio, AlertTriangle, FileText,
  CheckCircle2, Circle, XCircle, Clock3, Activity, FolderTree, RefreshCw, ArrowUpRight, ChevronRight,
} from 'lucide-react';
import { api, type Task, type TaskDetail, type TaskActivity } from '../api';
import { Panel, Badge, ms, relTime } from '../ui';
import { activitySnapshot, compareSnapshots, detailSnapshot, eventKey, keyed, taskListSnapshot, type Mark, type Marks } from '../lib/taskDetailUpdates';

import FreshMark from './TaskFreshMark';
import TaskResumeCard from './TaskResumeCard';
import CopyButton from './CopyButton';
import { buildTaskHandoff } from '../lib/taskHandoff';
import { compactTaskSnapshot, compareTaskReadSnapshot, type TaskRead } from '../lib/taskReadState';
import { getTaskRead, markTaskRead } from '../lib/useTaskReads';

const TaskFileChanges = lazy(() => import('./TaskFileChanges'));

const statusMeta: Record<string, { label: string; cls: string }> = {
  completed: { label: '已完成', cls: 'bg-emerald-500/10 text-emerald-500' },
  archived: { label: '已归档', cls: 'bg-slate-500/10 text-slate-500' },
  active: { label: '进行中', cls: 'bg-sky-500/10 text-sky-500' },
  blocked: { label: '阻塞', cls: 'bg-amber-500/10 text-amber-500' },
  in_progress: { label: '进行中', cls: 'bg-sky-500/10 text-sky-500' },
  pending: { label: '待处理', cls: 'bg-muted/20 text-muted-foreground' },
};
function statusOf(s: string) { return statusMeta[s] || { label: s, cls: 'bg-muted/20 text-muted-foreground' }; }

function fullTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso || '-';
  return date.toLocaleString('zh-CN');
}

function Section({ icon: Icon, title, hint, mark, children }: { icon: any; title: string; hint?: string; mark?: Mark; children: React.ReactNode }) {
  return (
    <div>
      <div className="mb-2 flex items-center gap-1.5 text-[11px] font-semibold text-muted-foreground">
        <Icon size={13} /> {title} {hint && <span className="ml-1 tabular font-normal text-muted-foreground/60">{hint}</span>}
        <FreshMark mark={mark} />
      </div>
      {children}
    </div>
  );
}

function ActivitySection({ icon: Icon, title, count, unit, mark, jumpId, onToggle, children }: {
  icon: typeof Radio; title: string; count: number; unit: string; mark?: Mark; jumpId?: string; onToggle?: (open: boolean) => void; children: () => React.ReactNode;
}) {
  const [open, setOpen] = useState(false);
  return (
    <details onToggle={(e) => { setOpen(e.currentTarget.open); onToggle?.(e.currentTarget.open); }} data-task-section={jumpId} tabIndex={jumpId ? -1 : undefined} className="group min-w-0 rounded-xl border border-border/60 bg-card/40">
      <summary className="flex cursor-pointer list-none items-center gap-2 rounded-xl px-3 py-2 text-xs font-semibold marker:hidden focus-visible:outline-2 focus-visible:outline-offset-2 [&::-webkit-details-marker]:hidden">
        <Icon size={14} className="shrink-0 text-muted-foreground" />
        {title} <span className="font-normal text-muted-foreground">{count} {unit}</span> <FreshMark mark={mark} />
        <ChevronRight size={14} className="ml-auto shrink-0 text-muted-foreground group-open:rotate-90" aria-hidden="true" />
      </summary>
      {open && <div className="min-w-0 border-t border-border/60 p-3">{children()}</div>}
    </details>
  );
}

function DetailText({ text }: { text: string }) {
  const style = 'min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere] text-sm leading-relaxed';
  if (text.length <= 450 && text.split('\n').length <= 5) return <p className={style}>{text}</p>;
  return (
    <details className="group/text">
      <summary className="cursor-pointer list-none rounded focus-visible:outline-2 [&::-webkit-details-marker]:hidden">
        <span className={`line-clamp-5 group-open/text:hidden ${style}`}>{text}</span>
        <span className="mt-1 inline-block text-xs font-medium text-sky-700 group-open/text:hidden dark:text-sky-300">展开全文</span>
        <span className="hidden text-xs font-medium text-sky-700 group-open/text:inline dark:text-sky-300">收起全文</span>
      </summary>
      <p className={`mt-1 ${style}`}>{text}</p>
    </details>
  );
}

/** 用列表项构造一个最小详情兜底，避免详情接口超时时整页不可用。 */
function fallbackDetail(task: Task): TaskDetail {
  return {
    ok: false, source: 'list-fallback', action: 'get',
    task: {
      id: task.id, title: task.title, goal: task.goal, project: task.project,
      status: task.status, phase: task.phase, review_status: task.review_status, blocker: task.blocker,
      conditions: [], steps: [], events: [], summary: task.summary ?? '',
      created_at: task.created_at, updated_at: task.updated_at, completed_at: task.completed_at, archive: task.archive,
    },
  };
}

function useVisiblePoll(id: string, reload: number, enabled: boolean, delay: number, interval: number, read: (signal: AbortSignal) => Promise<void>) {
  const latest = useRef(read);
  latest.current = read;
  useEffect(() => {
    if (!enabled) return;
    let current = true;
    let request: AbortController | undefined;
    let timer: ReturnType<typeof setTimeout>;
    const start = () => {
      if (!current || request || document.visibilityState === 'hidden') return;
      const controller = new AbortController();
      request = controller;
      void latest.current(controller.signal).finally(() => {
        if (request !== controller) return;
        request = undefined;
        if (current && document.visibilityState === 'visible') timer = setTimeout(start, interval);
      });
    };
    const visibility = () => {
      clearTimeout(timer);
      if (document.visibilityState === 'visible') start();
      else { request?.abort(); request = undefined; }
    };
    if (delay) timer = setTimeout(start, delay);
    else start();
    document.addEventListener('visibilitychange', visibility);
    return () => {
      current = false;
      request?.abort();
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', visibility);
    };
  }, [id, reload, enabled, delay, interval]);
}

export default function TaskDetailPage({
  id,
  fallback,
  tasks,
  onOpenTask,
  onClose,
  onOpenTraces,
}: {
  id: string;
  fallback?: Task;
  tasks?: Task[];
  onOpenTask: (id: string) => void;
  onClose: () => void;
  onOpenTraces?: (taskId: string, traceId?: number) => void;
}) {
  const [detail, setDetail] = useState<TaskDetail | null>(() => fallback ? fallbackDetail(fallback) : null);
  const [activity, setActivity] = useState<TaskActivity | null>(null);
  const [loading, setLoading] = useState(true);
  const [detailError, setDetailError] = useState(false);
  const [activityError, setActivityError] = useState(false);
  const [filesOpen, setFilesOpen] = useState(false);
  const [fullActivity, setFullActivity] = useState(false);
  const [eventLimit, setEventLimit] = useState(12);
  const handoff = useMemo(() => detail?.ok ? buildTaskHandoff(detail.task, { dashboardUrl: window.location.href, activity }) : '', [detail, activity]);
  const [reload, setReload] = useState(0);
  const [marks, setMarks] = useState<Marks>({});
  const previous = useRef(new Map<string, ReadonlyMap<string, string>>());
  const openedAt = useRef(Date.now());
  const [lastRead, setLastRead] = useState(() => getTaskRead(id));
  const initialRead = useRef(lastRead);
  const seen = useRef<Omit<TaskRead, 'seenAt'>>({});
  const detailRoot = useRef<HTMLDivElement>(null);
  const hasUnread = useRef(false);
  const persistSeen = (force = false) => {
    // Don't clear unseen changes by just refreshing or closing the dialog.
    if (seen.current.detail && (force || !hasUnread.current)) markTaskRead(id, { ...seen.current, seenAt: Date.now() });
  };

  useEffect(() => {
    const save = () => persistSeen();
    window.addEventListener('pagehide', save);
    return () => {
      window.removeEventListener('pagehide', save);
      save();
    };
  }, [id]);

  const markRead = () => {
    persistSeen(true);
    hasUnread.current = false;
    setLastRead(getTaskRead(id));
    setMarks({});
  };

  const jumpTo = (section: string) => {
    const target = detailRoot.current?.querySelector<HTMLElement>('[data-task-section="' + section + '"]');
    if (!target) return;
    if (target instanceof HTMLDetailsElement) target.open = true;
    target.focus({ preventScroll: true });
    target.scrollIntoView({ block: 'nearest' });
  };

  const record = (scope: string, snapshot: ReadonlyMap<string, string>) => {
    const before = previous.current.get(scope);
    const changed = !before && (scope === 'detail' || scope === 'activity')
      ? compareTaskReadSnapshot(initialRead.current?.[scope], snapshot, scope === 'detail')
      : compareSnapshots(before, snapshot, scope !== 'tasks');
    previous.current.set(scope, snapshot);
    if (scope === 'detail' || scope === 'activity') seen.current[scope] = compactTaskSnapshot(snapshot);
    if (scope === 'activity') {
      // Old read receipts included diff bodies. Keep their keys for new-file detection
      // but avoid marking an unchanged file just because the projection changed.
      if (!before && initialRead.current?.activityProjection !== 2) {
        for (const key of Object.keys(changed)) {
          if (key.startsWith('files/') && changed[key] === 'updated') delete changed[key];
        }
      }
      seen.current.activityProjection = 2;
    }
    if (scope === 'tasks') {
      for (const t of tasks ?? []) {
        const key = `tasks/${t.id}`;
        // 列表可能是旧缓存，也可能在打开后才首次成功返回。
        if (snapshot.has(key) && !before?.has(key) && Date.parse(t.created_at) >= openedAt.current) changed[key] = 'new';
        else if (changed[key] === 'new') delete changed[key];
      }
    }
    if (Object.keys(changed).length) {
      if (scope !== 'tasks') hasUnread.current = true;
      setMarks((saved) => {
        const next = { ...saved, ...changed };
        for (const key of Object.keys(changed)) if (saved[key] === 'new') next[key] = 'new';
        return next;
      });
    }
  };

  useEffect(() => {
    if (tasks) record('tasks', taskListSnapshot(tasks, id));
  }, [tasks, id]);

  const retry = () => {
    setDetailError(false);
    setActivityError(false);
    setReload((value) => value + 1);
  };

  useVisiblePoll(id, reload, true, 0, 4000, async (signal) => {
    try {
      const value = await api.taskDetail(id, signal);
      if (signal.aborted) return;
      seen.current.updatedAt = value.task.updated_at;
      record('detail', detailSnapshot(value.task));
      setDetail(value);
      setDetailError(false);
    } catch {
      if (!signal.aborted) setDetailError(true);
    } finally {
      if (!signal.aborted) setLoading(false);
    }
  });
  // Paint the overview first. Background polling still supplies counts and fresh marks
  // without constructing hidden lists or downloading diff bodies.
  useVisiblePoll(id, reload, !loading, filesOpen ? 0 : 250, 8000, async (signal) => {
    try {
      const value = await api.taskActivity(id, filesOpen ? 'full' : 'summary', signal);
      if (signal.aborted) return;
      if (value.mode !== 'off') record('activity', activitySnapshot(value));
      setActivity(value);
      setFullActivity(filesOpen);
      setActivityError(false);
    } catch {
      if (!signal.aborted) setActivityError(true);
    }
  });

  const partialError = [detailError && '任务详情', activityError && '关联活动'].filter(Boolean).join('、');

  if (loading && !detail) {
    return <div className="flex items-center justify-center py-24 text-muted-foreground"><RefreshCw size={18} className="mr-3 animate-spin" /> 加载任务详情…</div>;
  }
  if (!detail) {
    return (
      <div className="p-8 text-center">
        <AlertTriangle size={28} className="mx-auto text-red-500" />
        <div className="mt-3 text-sm">加载失败：{partialError}</div>
        <button type="button" onClick={retry} className="glass-control mt-4 mr-2 rounded-lg px-4 py-2 text-sm">重试</button>
        <button type="button" onClick={onClose} className="glass-control mt-4 rounded-lg px-4 py-2 text-sm">关闭</button>
      </div>
    );
  }

  const t = detail.task;
  const sm = statusOf(t.status);
  const doneSteps = t.steps.filter((s) => s.status === 'completed').length;
  const stepCount = detail.ok ? t.steps.length : (fallback?.step_count ?? 0);
  const callCount = activity?.call_count ?? 0;
  const changeCount = activity?.change_count ?? 0;
  const groupMark = (group: string): Mark | undefined => marks[group]
    || (Object.keys(marks).some((key) => key.startsWith(group + '/')) ? 'updated' : undefined);
  const changedTasks = (tasks ?? []).filter((task) => task.id !== id && marks[`tasks/${task.id}`]);

  return (
    <div ref={detailRoot} className="min-w-0 space-y-3">
      <header data-task-section="header" tabIndex={-1} className="space-y-2 border-b border-border/60 pb-3 pr-12">
        <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
          <h2 className="min-w-0 basis-full whitespace-normal [overflow-wrap:anywhere] text-lg font-semibold leading-snug sm:flex-1 sm:basis-96 sm:text-xl">{t.title} <FreshMark mark={marks.header} /></h2>
          {detail.ok && (
            <CopyButton
              text={handoff}
              label="复制接手说明"
              title="复制目标、进展、验证、阻塞和证据链接"
              showLabel
              className="u-press glass-control flex shrink-0 items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs text-muted-foreground hover:text-foreground focus-visible:outline-2"
            />
          )}
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          <span className="font-mono text-xs text-muted-foreground">{t.id}</span>
          <Badge className={sm.cls}>{sm.label}</Badge>
          {t.phase && <Badge className="bg-sky-500/10 text-sky-500">{t.phase}</Badge>}
          {t.review_status && <Badge className="bg-muted/20 text-muted-foreground">评审 {t.review_status}</Badge>}
          {t.project && <span className="min-w-0 max-w-full break-all text-xs text-muted-foreground" title={t.project}>{t.project}</span>}
        </div>
        <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span>创建 {fullTime(t.created_at)}</span>
          <span title={fullTime(t.updated_at)}>更新 {relTime(t.updated_at)}</span>
          {t.archive && <span>归档 {fullTime(t.archive.archived_at)} · 原状态：{statusOf(t.archive.previous_status).label}</span>}
          {t.completed_at && <span>完成 {fullTime(t.completed_at)}</span>}
          {stepCount > 0 && <span>步骤 {detail.ok ? doneSteps : fallback?.completed_step_count ?? 0}/{stepCount}</span>}
        </div>
      </header>

      {partialError && (
        <div className="flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-500">
          <AlertTriangle size={13} /> 无法刷新{partialError}，保留上次成功的数据 · <button onClick={retry} className="underline">重试</button>
        </div>
      )}


      {(t.blocker || marks.blocker) && (
        <div data-task-section="blocker" tabIndex={-1} className="flex items-start gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-amber-600 dark:text-amber-400">
          <AlertTriangle size={15} className="mt-0.5 shrink-0" />
          <div className="min-w-0"><div className="mb-1 text-xs font-semibold">阻塞原因 <FreshMark mark={marks.blocker} /></div><DetailText text={t.blocker || "阻塞原因已清除"} /></div>
        </div>
      )}

      {t.archive && (
        <Panel className="px-3 py-3 sm:px-4">
          <Section icon={FileText} title="归档说明"><DetailText text={t.archive.summary} /></Section>
        </Panel>
      )}

      {(t.goal || t.summary || marks.goal || marks.summary) && (
        <Panel data-task-section="overview" tabIndex={-1} className="min-w-0 divide-y divide-border/50 px-3 sm:px-4">
          {(t.goal || marks.goal) && <div className="py-3"><Section icon={Target} title="目标" mark={marks.goal}><DetailText text={t.goal || "已清除"} /></Section></div>}
          {(t.summary || marks.summary) && <div className="py-3"><Section icon={FileText} title="摘要" mark={marks.summary}><DetailText text={t.summary || "已清除"} /></Section></div>}
        </Panel>
      )}

      <nav aria-label="跳转到任务详情区块" className="flex flex-wrap gap-1.5">
        {([
          ['steps', '步骤', stepCount],
          ['conditions', '完成条件', t.conditions.length],
          ['events', '时间线', t.events.length],
          ['calls', '调用', callCount],
          ['files', '文件', changeCount],
        ] as const).filter(([section, , count]) => count > 0 && (section !== 'steps' || detail.ok)).map(([section, label, count]) => (
          <button key={section} type="button" onClick={() => jumpTo(section)} className="glass-control rounded-md px-2.5 py-1 text-xs focus-visible:outline-2">
            {label} <span className="tabular text-muted-foreground">{count}</span> <FreshMark mark={groupMark(section)} />
          </button>
        ))}
      </nav>

      <TaskResumeCard since={lastRead ? fullTime(new Date(lastRead.seenAt).toISOString()) : undefined} marks={marks} summary={t.summary} onRead={markRead} onJump={jumpTo} />
      {changedTasks.length > 0 && (
        <ActivitySection icon={ListOrdered} title="其他任务的变化" count={changedTasks.length} unit="项" mark="updated">
          {() => <ul className="max-h-56 divide-y divide-border/50 overflow-y-auto">
            {changedTasks.map((task) => (
              <li key={task.id}>
                <button type="button" className="flex w-full items-start gap-2 rounded-md px-2 py-2 text-left text-sm hover:bg-muted/30 focus-visible:outline-2" onClick={() => onOpenTask(task.id)}>
                  <FreshMark mark={marks[`tasks/${task.id}`]} />
                  <span className="min-w-0 flex-1 break-words">{task.title}</span>
                  <span className="shrink-0 text-xs text-muted-foreground">{statusOf(task.status).label}</span>
                </button>
              </li>
            ))}
          </ul>}
        </ActivitySection>
      )}

      {(t.steps.length > 0 || groupMark("steps")) && (
        <Panel data-task-section="steps" tabIndex={-1} className="min-w-0 p-3">
          <Section icon={ListOrdered} title="步骤" mark={groupMark("steps")} hint={`${doneSteps}/${t.steps.length}`}>
            <div role="progressbar" aria-label="步骤进度" aria-valuemin={0} aria-valuemax={t.steps.length} aria-valuenow={doneSteps} className="mb-2 h-1 overflow-hidden rounded-full bg-muted/60">
              <div className="h-full rounded-full bg-sky-500" style={{ width: `${(doneSteps / Math.max(t.steps.length, 1)) * 100}%` }} />
            </div>
            <ol className="divide-y divide-border/50">
              {t.steps.map((s) => {
                const ss = statusOf(s.status);
                return (
                  <li key={s.id} className="flex items-start gap-2 py-1.5">
                    {s.status === 'completed' ? <CheckCircle2 size={14} className="mt-1 shrink-0 text-emerald-500" /> : <Circle size={14} className="mt-1 shrink-0 text-sky-500" />}
                    <div className="min-w-0 flex-1 gap-x-4 lg:flex lg:flex-wrap lg:items-baseline lg:justify-between">
                      <div className="min-w-0 lg:flex-1 lg:basis-96"><DetailText text={s.title} /></div>
                      <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                        <Badge className={ss.cls}>{ss.label}</Badge>
                        <FreshMark mark={marks[`steps/${s.id}`]} />
                        <span className="min-w-0 break-all font-mono">{s.id}</span>
                        {s.phase && <span>{s.phase}</span>}
                        {s.updated_at && <span title={fullTime(s.updated_at)}>{relTime(s.updated_at)}</span>}
                      </div>
                    </div>
                  </li>
                );
              })}
            </ol>
          </Section>
        </Panel>
      )}
      {(t.conditions.length > 0 || groupMark("conditions")) && (
        <ActivitySection jumpId="conditions" icon={GitBranch} title="完成条件" count={t.conditions.length} unit="项" mark={groupMark("conditions")}>
          {() => <ul className="divide-y divide-border/50">
            {t.conditions.map((c) => (
              <li key={c.id} className="flex items-baseline gap-2 py-1.5">
                <span className="max-w-24 shrink-0 break-all font-mono text-xs text-muted-foreground">{c.id}</span>
                <div className="min-w-0 flex-1"><DetailText text={c.text} /></div>
                <FreshMark mark={marks[`conditions/${c.id}`]} />
              </li>
            ))}
          </ul>}
        </ActivitySection>
      )}

      {(t.events.length > 0 || callCount > 0 || changeCount > 0 || activity || groupMark("events") || groupMark("calls") || groupMark("files")) && (
        <div className="space-y-1.5">
          {(t.events.length > 0 || groupMark("events")) && (
            <ActivitySection jumpId="events" icon={Radio} title="事件时间线" mark={groupMark("events")} count={t.events.length} unit="条">
                {() => <div className="relative space-y-3 border-l border-border/60 pl-4">
                  {keyed(t.events, eventKey).reverse().slice(0, eventLimit).map(({ item: e, key }) => (
                    <div key={key} className="relative">
                      <span className="absolute -left-[21px] top-1 h-2 w-2 rounded-full bg-primary ring-4 ring-background" />
                      <div className="flex items-center gap-2"><Badge className="bg-muted/20 text-muted-foreground">{e.type}</Badge><FreshMark mark={marks[`events/${key}`]} /><span className="text-[10px] text-muted-foreground">{new Date(e.created_at).toLocaleString('zh-CN')}</span></div>
                      <div className="mt-1 text-muted-foreground"><DetailText text={e.summary} /></div>
                    </div>
                  ))}
                  {eventLimit < t.events.length && <button type="button" className="glass-control rounded-md px-3 py-1.5 text-xs" onClick={() => setEventLimit((limit) => limit + 12)}>查看更多事件（还有 {t.events.length - eventLimit} 条）</button>}
                </div>}
              </ActivitySection>
          )}
          {(callCount > 0 || groupMark("calls")) && (
            <ActivitySection jumpId="calls" icon={Activity} title="关联调用" mark={groupMark("calls")} count={callCount} unit="次">
                {() => <>{onOpenTraces && (
                  <button
                    type="button"
                    onClick={() => onOpenTraces(t.id)}
                    className="glass-control mb-2 inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs text-sky-700 dark:text-sky-300"
                  >
                    在调用追踪中查看 <ArrowUpRight size={11} />
                  </button>
                )}
                <div className="scrollbar-thin max-h-72 space-y-1.5 overflow-y-auto pr-1">
                  {activity?.calls.map((c) => {
                    const body = (
                      <>
                        {c.success ? <CheckCircle2 size={13} className="shrink-0 text-emerald-500" /> : <XCircle size={13} className="shrink-0 text-red-500" />}
                        <span className="truncate font-mono">{c.tool}</span>
                        <FreshMark mark={marks[`calls/${c.id}`]} />
                        {(c.user_agent || c.source) && (
                          <span className="hidden truncate text-[10px] text-muted-foreground sm:inline">
                            {c.user_agent || c.source}
                          </span>
                        )}
                        <span className="ml-auto flex shrink-0 items-center gap-2 text-[10px] text-muted-foreground">
                          <span>{relTime(c.started_at)}</span>
                          <span className="flex items-center gap-1"><Clock3 size={10} /> {ms(c.duration_ms)}</span>
                          <span className="font-mono text-muted-foreground/60">#{c.id}</span>
                        </span>
                      </>
                    );
                    return onOpenTraces ? (
                      <button
                        key={c.id}
                        type="button"
                        onClick={() => onOpenTraces(t.id, c.id)}
                        className="flex w-full items-center gap-2 rounded-lg border border-border/50 bg-card/40 p-2 text-left text-xs transition-colors hover:bg-card/70"
                      >
                        {body}
                      </button>
                    ) : (
                      <div key={c.id} className="flex items-center gap-2 rounded-lg border border-border/50 bg-card/40 p-2 text-xs">
                        {body}
                      </div>
                    );
                  })}
                </div></>}
              </ActivitySection>
          )}

          {(activity || groupMark("files")) && (
            <ActivitySection jumpId="files" icon={FolderTree} title="关联文件变更" mark={groupMark("files")} count={changeCount} unit="条" onToggle={setFilesOpen}>
              {() => <Suspense fallback={<p role="status" className="text-xs text-muted-foreground">加载文件视图…</p>}>
                {!fullActivity && changeCount > 0 && !activityError
                  ? <p role="status" className="text-xs text-muted-foreground">正在加载文件及差异…</p>
                  : <TaskFileChanges activity={activity} marks={marks}
                      onOpenTrace={onOpenTraces ? (traceId) => onOpenTraces(t.id, traceId) : undefined} />}
              </Suspense>}
            </ActivitySection>
          )}
        </div>
      )}
    </div>
  );
}

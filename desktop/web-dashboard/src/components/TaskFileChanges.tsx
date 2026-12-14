import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowRight, ArrowUpRight, ChevronRight, Search } from 'lucide-react';
import { api, type TaskActivity, type TaskActivityChange } from '../api';
import { fileKey, keyed, type Marks } from '../lib/taskDetailUpdates';
import { loadTraceDetail, traceChangeDiff, traceFileDiff } from '../lib/traceDetail';
import { Badge, relTime, shortPath } from '../ui';
import CopyButton from './CopyButton';
import DiffViewer from './DiffViewer';
import FreshMark from './TaskFreshMark';

const actions = {
  create: { label: '新增', style: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300' },
  edit: { label: '编辑', style: 'bg-sky-500/15 text-sky-700 dark:text-sky-300' },
  move: { label: '移动', style: 'bg-violet-500/15 text-violet-700 dark:text-violet-300' },
  delete: { label: '删除', style: 'bg-red-500/15 text-red-700 dark:text-red-300' },
  other: { label: '其他', style: 'bg-muted/20 text-muted-foreground' },
};
type Action = keyof typeof actions;
function fileAction(action: string): Action {
  if (action === 'create' || action === 'add') return 'create';
  if (action === 'edit' || action === 'replace' || action === 'modify' || action === 'patch') return 'edit';
  if (action === 'move' || action === 'rename') return 'move';
  return action === 'delete' ? 'delete' : 'other';
}

function ChangeBody({ change, traceId, onOpenTrace }: {
  change: TaskActivityChange; traceId?: number; onOpenTrace?: (id: number) => void;
}) {
  const [loaded, setLoaded] = useState<ReturnType<typeof traceFileDiff>>();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState('');
  const request = useRef<AbortController>(null);
  useEffect(() => () => request.current?.abort(), []);
  const diff = traceChangeDiff(change, loaded);

  const loadMore = async () => {
    if (traceId === undefined || request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setNotice('');
    try {
      const response = await loadTraceDetail(traceId, true, api.traceDetail, controller.signal);
      if (controller.signal.aborted) return;
      const complete = traceFileDiff(response.detail);
      setLoaded(complete);
      const best = traceChangeDiff(change, complete);
      if (!best.text || best.truncated) setNotice('完整差异不可用，保留已记录的内容。');
    } catch {
      if (!controller.signal.aborted) setNotice('差异读取失败，可以重试。');
    } finally {
      if (!controller.signal.aborted) setBusy(false);
      if (request.current === controller) request.current = null;
    }
  };

  return (
    <div className="space-y-2 border-t border-border/50 p-2.5">
      <div className="flex flex-wrap items-center gap-1.5 text-xs">
        <CopyButton text={change.path} label={change.move_to ? '复制原路径' : '复制路径'} showLabel />
        {change.move_to && <CopyButton text={change.move_to} label="复制目标路径" showLabel />}
        {traceId !== undefined && onOpenTrace && (
          <button type="button" className="glass-control inline-flex items-center gap-1 rounded-md px-2 py-1 focus-visible:outline-2" onClick={() => onOpenTrace(traceId)}>
            查看对应调用 <ArrowUpRight size={12} aria-hidden="true" />
          </button>
        )}
        {traceId !== undefined && (diff.truncated || !diff.text) && (
          <button type="button" disabled={busy} className="glass-control rounded-md px-2 py-1 focus-visible:outline-2 disabled:opacity-50" onClick={() => void loadMore()}>
            {busy ? '读取差异中…' : '读取完整差异'}
          </button>
        )}
        {diff.truncated && <span className="text-xs text-amber-700 dark:text-amber-300">差异仅有片段</span>}
      </div>
      {notice && <p role="status" className="text-xs text-muted-foreground">{notice}</p>}
      <DiffViewer diff={diff.text} filePath={change.path} moveTo={change.move_to}
        insertions={change.insertions} deletions={change.deletions} truncated={diff.truncated} showStats={false} />
    </div>
  );
}

export default function TaskFileChanges({ activity, marks, onOpenTrace }: {
  activity: TaskActivity | null; marks: Marks; onOpenTrace?: (id: number) => void;
}) {
  const [filter, setFilter] = useState<Action | 'all'>('all');
  const [query, setQuery] = useState('');
  const [expanded, setExpanded] = useState<string | null>(null);
  const fileChanges = activity?.file_changes;
  const rows = useMemo(() => {
    return keyed(fileChanges ?? [], fileKey)
      .map(({ item, key }) => ({ item, key, action: fileAction(item.action) }))
      .sort((a, b) => b.item.started_at.localeCompare(a.item.started_at));
  }, [fileChanges]);
  const traceIds = useMemo(() => {
    const byTrace = new Map<string, number>();
    for (const call of activity?.calls ?? []) {
      if ('trace_id' in call && typeof call.trace_id === 'string' && call.trace_id) byTrace.set(call.trace_id, call.id);
    }
    return byTrace;
  }, [activity?.calls]);
  const counts = rows.reduce<Record<Action, number>>((result, row) => {
    result[row.action]++;
    return result;
  }, { create: 0, edit: 0, move: 0, delete: 0, other: 0 });
  const needle = query.trim().toLowerCase();
  const visible = rows.filter(({ action, item }) =>
    (filter === 'all' || action === filter) &&
    (!needle || item.path.toLowerCase().includes(needle) || item.move_to?.toLowerCase().includes(needle)));

  if (!rows.length) return (
    <p className="py-1 text-xs text-muted-foreground">
      {activity?.mode === 'off' ? '调用追踪已关闭，没有记录文件变更。' : '当前任务没有已记录的文件变更。'}
    </p>
  );

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
        <div className="flex flex-wrap items-center gap-1" role="group" aria-label="按文件变更类型筛选">
          <button type="button" aria-pressed={filter === 'all'} className="glass-control rounded-md px-2 py-1 text-xs aria-pressed:ring-1 aria-pressed:ring-sky-500 focus-visible:outline-2" onClick={() => setFilter('all')}>全部 {rows.length}</button>
          {(Object.keys(actions) as Action[]).filter((action) => counts[action] || action === filter).map((action) => (
            <button type="button" key={action} aria-pressed={filter === action} className="glass-control rounded-md px-2 py-1 text-xs aria-pressed:ring-1 aria-pressed:ring-sky-500 focus-visible:outline-2" onClick={() => setFilter(action)}>
              {actions[action].label} {counts[action]}
            </button>
          ))}
        </div>
        <label className="glass-control flex min-w-0 flex-1 items-center gap-1.5 rounded-md px-2 py-1 sm:max-w-56">
          <Search size={13} className="shrink-0 text-muted-foreground" aria-hidden="true" />
          <input className="min-w-0 flex-1 bg-transparent text-xs outline-none" aria-label="搜索关联文件" placeholder="搜索路径" value={query} onChange={(e) => setQuery(e.target.value)} />
        </label>
      </div>
      {visible.length === 0 && <p className="py-2 text-xs text-muted-foreground">没有匹配的文件变更。</p>}
      <ul className="space-y-1.5">
        {visible.map(({ item: c, key, action }) => {
          const open = expanded === key;
          const traceId = c.call_id || traceIds.get(c.trace_id);
          return (
            <li key={key} className="min-w-0 rounded-lg border border-border/50 bg-card/40">
              <button type="button" aria-expanded={open} onClick={() => setExpanded(open ? null : key)} className="flex w-full min-w-0 items-start gap-2 rounded-lg p-2 text-left text-xs hover:bg-card/70 focus-visible:outline-2">
                <ChevronRight size={13} className={`mt-0.5 shrink-0 ${open ? 'rotate-90' : ''}`} aria-hidden="true" />
                <Badge className={actions[action].style}>{actions[action].label}</Badge>
                <span className="min-w-0 flex-1">
                  <span className="block break-all font-mono" title={c.path}>{shortPath(c.path)}</span>
                  {c.move_to && <span className="mt-0.5 flex items-start gap-1 break-all font-mono text-muted-foreground" title={c.move_to}><ArrowRight size={12} className="mt-0.5 shrink-0" aria-hidden="true" />{shortPath(c.move_to)}</span>}
                  <span className="mt-0.5 block break-words text-[11px] text-muted-foreground">{relTime(c.started_at)} · {c.tool}{traceId !== undefined && ` · #${traceId}`}</span>
                </span>
                <FreshMark mark={marks[`files/${key}`]} />
                <span className="flex shrink-0 gap-1.5 text-[11px] tabular-nums" aria-label={`新增 ${c.insertions} 行，删除 ${c.deletions} 行`}>
                  <span className="text-emerald-700 dark:text-emerald-300">+{c.insertions}</span>
                  <span className="text-red-700 dark:text-red-300">−{c.deletions}</span>
                </span>
              </button>
              {open && <ChangeBody change={c} traceId={traceId} onOpenTrace={onOpenTrace} />}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

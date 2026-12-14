import { ArrowDown, History } from 'lucide-react';
import type { Marks } from '../lib/taskDetailUpdates';

const sections = [
  { key: 'steps', id: 'steps', label: '步骤' },
  { key: 'files', id: 'files', label: '文件变更' },
  { key: 'calls', id: 'calls', label: '关联调用' },
  { key: 'events', id: 'events', label: '事件' },
  { key: 'conditions', id: 'conditions', label: '完成条件' },
  { key: 'header', id: 'header', label: '任务状态' },
  { key: 'goal', id: 'overview', label: '目标' },
  { key: 'summary', id: 'overview', label: '摘要' },
  { key: 'blocker', id: 'blocker', label: '阻塞' },
] as const;

export default function TaskResumeCard({ since, marks, summary, onRead, onJump }: {
  since?: string;
  marks: Marks;
  summary?: string;
  onRead: () => void;
  onJump: (id: string) => void;
}) {
  const keys = Object.keys(marks).filter((key) => !key.startsWith('tasks/'));
  const rows = sections.map((section) => ({
    ...section,
    count: keys.filter((key) => key === section.key || key.startsWith(section.key + '/')).length,
  })).filter((section) => section.count);
  if (!rows.length) return null;
  return (
    <section aria-label="从上次查看继续" className="space-y-2 rounded-xl border border-sky-500/30 bg-sky-500/5 px-3 py-2.5">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h3 className="flex items-center gap-1.5 text-xs font-semibold" aria-live="polite">
            <History size={14} aria-hidden="true" /> {since ? '自上次查看以来' : '本次查看的新变化'} · {keys.length} 项
          </h3>
          {since && <p className="mt-0.5 text-[11px] text-muted-foreground">上次查看：{since}</p>}
        </div>
        <button type="button" className="glass-control shrink-0 rounded-md px-2 py-1 text-[11px]" onClick={onRead}>标为已读</button>
      </div>
      {marks.summary && summary && <p className="line-clamp-2 break-words text-xs text-muted-foreground">{summary}</p>}
      <div className="flex flex-wrap items-center gap-1.5">
        {rows.map((row) => (
          <button key={row.key} type="button" onClick={() => onJump(row.id)}
            className="glass-control inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px]">
            {row.label} {row.count} <ArrowDown aria-hidden="true" size={11} />
          </button>
        ))}
      </div>
    </section>
  );
}

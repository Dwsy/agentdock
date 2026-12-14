import { useMemo, useState } from 'react';
import { AlertCircle, ArrowUpRight, CircleCheck, Inbox, ListChecks } from 'lucide-react';
import type { Task } from '../api';
import { indexTaskInbox, taskAttention, type InboxView } from '../lib/taskInbox';
import { classifyStatus, normalizeProject, projectBasename } from '../lib/taskProjects';
import { Badge, EmptyState, fmt, Panel, relTime, SectionTitle } from '../ui';

type Props = {
  tasks: Task[];
  unreadTaskIds: ReadonlySet<string>;
  onOpenTask: (id: string) => void;
};

const views: { key: InboxView; label: string }[] = [
  { key: 'attention', label: '待处理' },
  { key: 'unread', label: '未读' },
  { key: 'all', label: '全部' },
];
const PAGE_SIZE = 30;

function InboxRow({ task, unread, open }: { task: Task; unread: boolean; open: () => void }) {
  const attention = taskAttention(task);
  const status = classifyStatus(task.status);
  const label = attention === 'reviewFailed' ? '验收未通过' : status.label;
  const project = normalizeProject(task.project);
  const detail =
    attention === 'blocked' ? task.blocker || task.summary || '查看阻塞原因' :
    attention === 'reviewFailed' ? task.summary || '查看未通过的检查' :
    task.summary || task.current_step?.title || task.goal;

  return (
    <li className="border-b border-border/55 last:border-b-0">
      <button type="button" onClick={open}
        className="group grid w-full min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-x-2.5 px-3 py-2.5 text-left hover:bg-muted/25 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring sm:px-4">
        <span className="mt-1 flex size-4 shrink-0 items-center justify-center">
          {attention ? <AlertCircle aria-hidden="true" size={15} className="text-amber-600 dark:text-amber-400" /> :
            status.kind === 'completed' ? <CircleCheck aria-hidden="true" size={15} className="text-emerald-600 dark:text-emerald-400" /> :
              <ListChecks aria-hidden="true" size={15} className="text-muted-foreground" />}
        </span>
        <span className="min-w-0">
          <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
            <span className="min-w-0 break-words text-[13px] font-semibold leading-5 [overflow-wrap:anywhere]">{task.title || task.id}</span>
            <Badge className={attention ? 'bg-amber-500/15 text-amber-700 dark:text-amber-300' : 'bg-muted/40 text-muted-foreground'}>{label}</Badge>
            {unread && <span className="inline-flex items-center gap-1 text-[10px] font-medium text-sky-700 dark:text-sky-300">
              <span aria-hidden="true" className="size-1.5 rounded-full bg-sky-500" /> 未读
            </span>}
          </span>
          {detail && <span className="mt-0.5 line-clamp-2 break-words text-[11px] leading-relaxed text-muted-foreground [overflow-wrap:anywhere]">{detail}</span>}
          <span className="mt-0.5 flex min-w-0 flex-wrap items-center gap-x-2 text-[10px] text-muted-foreground">
            <span className="font-mono">{task.id}</span>
            {project && <span title={project} className="max-w-full truncate">{projectBasename(project)}</span>}
            {task.step_count > 0 && <span>步骤 {task.completed_step_count}/{task.step_count}</span>}
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-1 pt-1 text-[10px] text-muted-foreground">
          {task.updated_at && <time className="whitespace-nowrap" dateTime={task.updated_at}>{relTime(task.updated_at)}</time>}
          <ArrowUpRight aria-hidden="true" size={13} className="shrink-0 group-hover:text-foreground" />
        </span>
      </button>
    </li>
  );
}

const empty: Record<InboxView, { title: string; hint: string }> = {
  attention: { title: '目前没有待处理任务', hint: '任务阻塞或验收未通过时，会出现在这里。' },
  unread: { title: '没有未读任务', hint: '新任务或上次查看后的更新会出现在这里。' },
  all: { title: '还没有任务', hint: '连接的 Agent 创建任务后会显示在这里。' },
};

export default function TaskInbox({ tasks, unreadTaskIds, onOpenTask }: Props) {
  const indexed = useMemo(() => indexTaskInbox(tasks, unreadTaskIds), [tasks, unreadTaskIds]);
  const [selected, setSelected] = useState<InboxView>();
  const [limit, setLimit] = useState(PAGE_SIZE);
  const view = selected ?? (indexed.attention.length ? 'attention' : indexed.unread.length ? 'unread' : 'all');
  const rows = indexed[view];

  return (
    <Panel className="min-w-0 p-3 sm:p-4">
      <SectionTitle icon={Inbox} title="任务收件箱" hint="快速查看需要处理或尚未读过的任务" />
      <div role="group" aria-label="收件箱筛选" className="mb-2 flex flex-wrap gap-1.5">
        {views.map(({ key, label }) => (
          <button type="button" key={key} aria-pressed={key === view}
            onClick={() => { setSelected(key); setLimit(PAGE_SIZE); }}
            className={key === view ? 'glass-chosen rounded-md px-2.5 py-1 text-xs font-medium' : 'glass-control rounded-md px-2.5 py-1 text-xs text-muted-foreground hover:text-foreground'}>
            {label} <span className="ml-0.5 tabular">{fmt.format(indexed[key].length)}</span>
          </button>
        ))}
      </div>
      {rows.length > 0 ? (
        <ul aria-label={'任务收件箱：' + views.find((item) => item.key === view)?.label} className="overflow-hidden rounded-xl border border-border/60">
          {rows.slice(0, limit).map((task) => (
            <InboxRow key={task.id} task={task} unread={unreadTaskIds.has(task.id)} open={() => onOpenTask(task.id)} />
          ))}
        </ul>
      ) : <EmptyState icon={Inbox} {...empty[view]} />}
      {rows.length > limit && (
        <div className="mt-2 flex items-center gap-3 px-1 text-xs text-muted-foreground">
          <span aria-live="polite">已显示 {fmt.format(limit)} / {fmt.format(rows.length)} 条</span>
          <button type="button" onClick={() => setLimit((n) => n + PAGE_SIZE)} className="glass-control rounded-md px-2.5 py-1 hover:text-foreground">显示更多任务</button>
        </div>
      )}
    </Panel>
  );
}

import type { Task } from '../api';

export type InboxView = 'attention' | 'unread' | 'all';
export type TaskAttention = 'blocked' | 'reviewFailed';

export function taskAttention(task: Pick<Task, 'status' | 'review_status'>): TaskAttention | undefined {
  if (task.status === 'blocked') return 'blocked';
  if (task.status === 'active' && task.review_status === 'failed') return 'reviewFailed';
  return undefined;
}

function taskTime(task: Task) {
  return Date.parse(task.updated_at) || Date.parse(task.created_at) || 0;
}

export function indexTaskInbox(tasks: Task[], unread: ReadonlySet<string>): Record<InboxView, Task[]> {
  const all = [...tasks].sort((a, b) => taskTime(b) - taskTime(a) || a.id.localeCompare(b.id));
  return {
    attention: all.filter((task) => taskAttention(task) !== undefined),
    unread: all.filter((task) => task.status !== 'archived' && unread.has(task.id)),
    all,
  };
}

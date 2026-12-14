import type { Task, TaskActivity, TaskActivityChange, TaskDetail, TaskEvent } from '../api';

export type Mark = 'new' | 'updated';
export type Marks = Record<string, Mark>;
type Snapshot = ReadonlyMap<string, string>;
type TaskRecord = TaskDetail['task'];

export function eventKey(e: TaskEvent): string {
  return JSON.stringify([e.created_at, e.type, e.summary]);
}

export function fileKey(c: TaskActivityChange): string {
  return JSON.stringify([c.call_id || c.trace_id || c.started_at, c.path, c.action, c.move_to]);
}

export function keyed<T>(items: readonly T[], keyOf: (item: T) => string) {
  const counts = new Map<string, number>();
  return items.map((item) => {
    const base = keyOf(item);
    const index = counts.get(base) ?? 0;
    counts.set(base, index + 1);
    return { item, key: JSON.stringify([base, index]) };
  });
}

export function detailSnapshot(t: TaskRecord): Snapshot {
  return new Map([
    ['header', JSON.stringify([t.title, t.status, t.phase, t.review_status, t.project, t.created_at, t.completed_at])],
    ['blocker', t.blocker ?? ''],
    ['goal', t.goal],
    ['summary', t.summary ?? ''],
    ...t.steps.map((s): [string, string] => [`steps/${s.id}`, JSON.stringify([s.title, s.status, s.phase, s.updated_at])]),
    ...t.conditions.map((c): [string, string] => [`conditions/${c.id}`, c.text]),
    ...keyed(t.events, eventKey).map(({ key }): [string, string] => [`events/${key}`, '']),
  ]);
}

export function activitySnapshot(a: TaskActivity): Snapshot {
  return new Map([
    ...a.calls.map((c): [string, string] => [`calls/${c.id}`, JSON.stringify([c.tool, c.success, c.duration_ms, c.started_at, c.source, c.user_agent])]),
    ...keyed(a.file_changes, fileKey).map(({ item: c, key }): [string, string] => [
      `files/${key}`, JSON.stringify([c.started_at, c.tool, c.insertions, c.deletions, c.truncated]),
    ]),
  ]);
}

export function taskListSnapshot(tasks: readonly Task[], currentId: string): Snapshot {
  return new Map(tasks.filter((t) => t.id !== currentId).map((t) => [
    `tasks/${t.id}`, JSON.stringify([t.title, t.status, t.phase, t.review_status,
      t.summary, t.blocker, t.completed_step_count, t.step_count, t.event_count, t.updated_at]),
  ]));
}

export function compareSnapshots(previous: Snapshot | undefined, next: Snapshot, trackRemovals = true): Marks {
  if (!previous) return {};
  const changed: Marks = {};
  for (const [key, value] of next) {
    if (!previous.has(key)) changed[key] = 'new';
    else if (previous.get(key) !== value) changed[key] = 'updated';
  }
  if (trackRemovals) {
    for (const key of previous.keys()) {
      if (!next.has(key) && key.includes('/')) changed[key.split('/')[0]] = 'updated';
    }
  }
  return changed;
}

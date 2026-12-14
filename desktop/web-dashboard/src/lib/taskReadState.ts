import type { Task } from '../api';
import type { Marks } from './taskDetailUpdates';

export type Fingerprints = Record<string, string>;
export type TaskRead = { updatedAt?: string; seenAt: number; detail?: Fingerprints; activity?: Fingerprints; activityProjection?: number };
export type TaskReads = { since: number; tasks: Record<string, TaskRead> };

const fingerprint = (value: string) => {
  let hash = 2166136261;
  for (let i = 0; i < value.length; i++) hash = Math.imul(hash ^ value.charCodeAt(i), 16777619);
  return (hash >>> 0).toString(36);
};

function privateKey(key: string) {
  const split = key.indexOf('/');
  return split < 0 ? key : key.slice(0, split + 1) + fingerprint(key.slice(split + 1));
}

export function compactTaskSnapshot(snapshot: ReadonlyMap<string, string>): Fingerprints {
  return Object.fromEntries([...snapshot].map(([key, value]) => [privateKey(key), fingerprint(value)]));
}

export function compareTaskReadSnapshot(before: Fingerprints | undefined, current: ReadonlyMap<string, string>, trackRemovals: boolean): Marks {
  if (!before) return {};
  const changes: Marks = {};
  const seen = new Set<string>();
  for (const [key, value] of current) {
    const keyHash = privateKey(key);
    seen.add(keyHash);
    if (!Object.hasOwn(before, keyHash)) changes[key] = 'new';
    else if (before[keyHash] !== fingerprint(value)) changes[key] = 'updated';
  }
  if (trackRemovals) {
    for (const key of Object.keys(before)) {
      if (!seen.has(key) && key.includes('/')) changes[key.split('/')[0]] = 'updated';
    }
  }
  return changes;
}

export function taskHasUnread(task: Pick<Task, 'id' | 'created_at' | 'updated_at'>, state: TaskReads) {
  const read = Object.hasOwn(state.tasks, task.id) ? state.tasks[task.id] : undefined;
  const updated = Date.parse(task.updated_at) || Date.parse(task.created_at);
  const previous = read?.updatedAt ? Date.parse(read.updatedAt) : state.since;
  return Number.isFinite(updated) && updated > previous;
}

export function rememberTaskRead(state: TaskReads, id: string, current: TaskRead, capacity = 160): TaskReads {
  const previous = Object.hasOwn(state.tasks, id) ? state.tasks[id] : undefined;
  // Never let a stale detail response overwrite a snapshot another tab has seen.
  if (previous?.updatedAt && current.updatedAt && Date.parse(previous.updatedAt) > Date.parse(current.updatedAt)) return state;
  if (previous && previous.updatedAt === (current.updatedAt ?? previous.updatedAt) &&
      JSON.stringify(previous.detail) === JSON.stringify(current.detail ?? previous.detail) &&
      JSON.stringify(previous.activity) === JSON.stringify(current.activity ?? previous.activity)) return state;
  const tasks = { ...state.tasks, [id]: { ...previous, ...current } };
  const sorted = Object.entries(tasks).sort((a, b) => b[1].seenAt - a[1].seenAt);
  return { since: state.since, tasks: Object.fromEntries(sorted.slice(0, capacity)) };
}

export function decodeTaskReads(raw: string | null, now: number): TaskReads {
  try {
    const value = JSON.parse(raw || 'null');
    if (value && Number.isFinite(value.since) && value.tasks && typeof value.tasks === 'object' && !Array.isArray(value.tasks)) {
      return { since: value.since, tasks: Object.fromEntries(Object.entries(value.tasks).filter(([, read]) =>
        !!read && typeof read === 'object' && Number.isFinite((read as TaskRead).seenAt))) } as TaskReads;
    }
  } catch { /* Restore sensible defaults if the browser value was corrupted. */ }
  return { since: now, tasks: {} };
}

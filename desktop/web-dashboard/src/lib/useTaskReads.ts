import { useEffect, useSyncExternalStore } from 'react';
import { decodeTaskReads, rememberTaskRead, type TaskRead } from './taskReadState';

const KEY = 'agentdock-task-reads-v1';
const listeners = new Set<() => void>();
let raw: string | null = null;
let state = decodeTaskReads(null, Date.now());

function fromStorage() {
  try {
    const latest = window.localStorage.getItem(KEY);
    if (latest !== raw) {
      raw = latest;
      state = decodeTaskReads(raw, Date.now());
    }
  } catch { /* Keep in-memory read state when persistence is disabled. */ }
}
function getSnapshot() {
  fromStorage();
  return state;
}
function emit() { listeners.forEach((listener) => listener()); }
function onStorage(event: StorageEvent) {
  if (event.key === KEY || event.key === null) emit();
}
function subscribe(listener: () => void) {
  if (!listeners.size) window.addEventListener('storage', onStorage);
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
    if (!listeners.size) window.removeEventListener('storage', onStorage);
  };
}
function persist() {
  const value = JSON.stringify(state);
  try {
    window.localStorage.setItem(KEY, value);
    raw = value;
  } catch { /* Storage may be disabled or full. Keep current-tab continuity. */ }
}

export function useTaskReads() {
  const reads = useSyncExternalStore(subscribe, getSnapshot);
  useEffect(() => {
    if (raw === null) persist();
  }, []);
  return reads;
}

export function getTaskRead(id: string): TaskRead | undefined {
  const { tasks } = getSnapshot();
  return Object.hasOwn(tasks, id) ? tasks[id] : undefined;
}

export function markTaskRead(id: string, read: TaskRead) {
  const previous = getSnapshot();
  const next = rememberTaskRead(previous, id, read);
  if (previous === next) return;
  state = next;
  persist();
  emit();
}

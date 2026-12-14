import assert from 'node:assert/strict';
import test from 'node:test';
import type { Task } from '../api';
import { indexTaskInbox, taskAttention } from './taskInbox.ts';

function task(id: string, status: string, review_status: string, updated_at = '2026-12-14T00:00:00Z'): Task {
  return { id, title: id, status, review_status, updated_at, created_at: '2026-12-01T00:00:00Z',
    goal: '', phase: 'check', event_count: 0, step_count: 0, completed_step_count: 0 };
}

test('只在真阻塞或未完成验收失败时显示待处理', () => {
  assert.equal(taskAttention(task('blocked', 'blocked', 'not_started')), 'blocked');
  assert.equal(taskAttention(task('review', 'active', 'failed')), 'reviewFailed');
  for (const [status, review] of [['active', 'not_started'], ['active', 'pass'], ['completed', 'failed'], ['pending', 'not_started']]) {
    assert.equal(taskAttention(task('ignore', status, review)), undefined);
  }
});

test('三类列表按最近更新时间排序，未读取当前传入状态', () => {
  const tasks = [
    task('old', 'blocked', 'not_started'),
    task('unread', 'completed', 'pass', '2026-12-14T00:10:00Z'),
    task('review', 'active', 'failed', '2026-12-14T00:20:00Z'),
  ];
  const unread = new Set(['unread', 'review', 'does-not-exist']);
  const inbox = indexTaskInbox(tasks, unread);
  assert.deepEqual(inbox.attention.map((item) => item.id), ['review', 'old']);
  assert.deepEqual(inbox.unread.map((item) => item.id), ['review', 'unread']);
  assert.deepEqual(inbox.all.map((item) => item.id), ['review', 'unread', 'old']);
  assert.equal(tasks[0].id, 'old');
});

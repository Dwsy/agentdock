import assert from 'node:assert/strict';
import test from 'node:test';
import type { TaskActivity, TaskDetail, TaskEvent } from '../api';
import { activitySnapshot, compareSnapshots, detailSnapshot, eventKey, keyed } from './taskDetailUpdates.ts';

const initial: TaskDetail['task'] = {
  id: 'case', title: '任务', goal: '目标', summary: '', status: 'active', phase: 'execute',
  created_at: '', updated_at: '',
  steps: [{ id: 'a', title: '验收', status: 'pending', updated_at: '' }],
  conditions: [{ id: 'b', text: '测试通过', created_at: '' }],
  events: [],
};

test('首份快照和不变刷新不标记；状态、目标、步骤、条件变更定位到具体行', () => {
  const baseline = detailSnapshot(initial);
  assert.deepEqual(compareSnapshots(undefined, baseline), {});
  assert.deepEqual(compareSnapshots(baseline, detailSnapshot({ ...initial, updated_at: '不同的快照时间' })), {});
  assert.deepEqual(compareSnapshots(baseline, detailSnapshot({
    ...initial,
    status: 'completed',
    goal: '新目标',
    steps: [{ ...initial.steps[0], status: 'completed' }],
    conditions: [...initial.conditions, { id: 'c', text: '第二项', created_at: '' }],
  })), { header: 'updated', goal: 'updated', 'steps/a': 'updated', 'conditions/c': 'new' });
});

test('删除项目可定位到区块，列表截断不会冒充删除', () => {
  const previous = new Map([['steps/a', 'pending'], ['tasks/b', 'pending']]);
  assert.deepEqual(compareSnapshots(previous, new Map()), { steps: 'updated', tasks: 'updated' });
  assert.deepEqual(compareSnapshots(previous, new Map(), false), {});
});

test('插入新事件不会把原有事件误标，同内容同时间的重复项也有稳定编号', () => {
  const event: TaskEvent = { type: 'finish', summary: '完成', created_at: '2026-12-13T12:00:00Z' };
  const before = keyed([event], eventKey);
  const next = keyed([event, { ...event, type: 'checkpoint' }, event], eventKey);
  assert.equal(next[0].key, before[0].key);
  assert.equal(new Set(next.map(({ key }) => key)).size, 3);
});

test('打开文件差异不误标为新变更，真实新增仍会高亮', () => {
  const item = { call_id: 1, path: '/demo.txt', tool: 'file_edit', action: 'edit', trace_id: '', started_at: '', move_to: '', insertions: 1, deletions: 0, diff: '', truncated: false };
  const summary: TaskActivity = { ok: true, source: '', task_id: 'case', mode: 'memory', call_count: 0, calls: [], change_count: 1, file_changes: [item] };
  const before = activitySnapshot(summary);
  assert.deepEqual(compareSnapshots(before, activitySnapshot({ ...summary, file_changes: [{ ...item, diff: '+demo' }] })), {});
  assert.deepEqual(Object.values(compareSnapshots(before, activitySnapshot({ ...summary, file_changes: [item, { ...item, call_id: 2 }] }))), ['new']);
});

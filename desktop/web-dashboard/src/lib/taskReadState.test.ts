import assert from 'node:assert/strict';
import test from 'node:test';
import { compactTaskSnapshot, compareTaskReadSnapshot, decodeTaskReads, rememberTaskRead, taskHasUnread } from './taskReadState.ts';

test('未读依赖实际任务版本；旧任务首次启动不被全部标成未读', () => {
  const before = '2026-12-14T00:00:00Z';
  const open = '2026-12-14T00:15:00Z';
  const later = '2026-12-14T01:00:00Z';
  const state = decodeTaskReads(null, Date.parse(open));
  const old = { id: 'tsk_old', created_at: before, updated_at: before };
  const changed = { ...old, updated_at: later };
  assert.equal(taskHasUnread(old, state), false);
  assert.equal(taskHasUnread(changed, state), true);
  const read = rememberTaskRead(state, changed.id, { updatedAt: later, seenAt: Date.parse(later) });
  const restored = decodeTaskReads(JSON.stringify(read), Date.now());
  assert.equal(taskHasUnread(changed, restored), false);
  assert.equal(rememberTaskRead(restored, changed.id, { updatedAt: before, seenAt: Date.now() }), restored);
});

test('重开能定位变更且浏览器不保存路径、原文或代码差异', () => {
  const old = new Map([['header', 'old title'], ['files/private-path', 'secret contents'], ['steps/1', 'pending'], ['conditions/old', 'gone']]);
  const persisted = compactTaskSnapshot(old);
  assert.doesNotMatch(JSON.stringify(persisted), /private-path|secret contents|old title|pending|gone/);
  const updated = new Map([['header', 'old title'], ['steps/1', 'done'], ['files/next', 'changed']]);
  assert.deepEqual(compareTaskReadSnapshot(persisted, updated, false), { 'files/next': 'new', 'steps/1': 'updated' });
  assert.deepEqual(compareTaskReadSnapshot(persisted, updated, true), { 'files/next': 'new', 'steps/1': 'updated', files: 'updated', conditions: 'updated' });
  assert.deepEqual(compareTaskReadSnapshot(undefined, updated, true), {});
});

test('未加载活动时保留其上次快照，并限制浏览记录数量', () => {
  const first = rememberTaskRead(decodeTaskReads(null, 1), 'tsk_1', { seenAt: 10, activity: { calls: 'a' } });
  const second = rememberTaskRead(first, 'tsk_1', { seenAt: 20, detail: { header: 'b' } });
  assert.equal(second.tasks.tsk_1.activity?.calls, 'a');
  assert.deepEqual(Object.keys(rememberTaskRead(second, 'tsk_2', { seenAt: 30 }, 1).tasks), ['tsk_2']);
});

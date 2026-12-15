import test from 'node:test';
import assert from 'node:assert/strict';
import type { TraceRecord } from '../api.ts';
import { groupTracesByProject, traceProjectPath } from './traceProjects.ts';

function rec(overrides: Partial<TraceRecord> & Pick<TraceRecord, 'id'>): TraceRecord {
  return {
    tool: 'exec_command',
    source: 'mcp',
    started_at: '2026-01-01T00:00:00Z',
    duration_ms: 100,
    success: true,
    ...overrides,
  };
}

test('exec_command 用工作目录作项目路径', () => {
  assert.equal(traceProjectPath(rec({ id: 1, command: { workdir: '/Users/me/Dev/AI/agentdock' } })), '/Users/me/Dev/AI/agentdock');
  // 尾斜杠与重复分隔符归一化，避免同一项目裂成两组
  assert.equal(traceProjectPath(rec({ id: 2, command: { workdir: '/Users/me//repo/' } })), '/Users/me/repo');
});

test('file_edit 用 project_root 兜底，命令优先', () => {
  const fileOnly = rec({ id: 1, tool: 'file_edit', file_changes: [
    { id: 1, tool: 'file_edit', source: 'mcp', started_at: '', success: true, path: 'a/b.go', action: 'update', project_root: '/Users/me/proj', insertions: 1, diff: '' },
  ] });
  assert.equal(traceProjectPath(fileOnly), '/Users/me/proj');

  const both = rec({ id: 2, command: { workdir: '/Users/me/cmd' }, file_changes: [
    { id: 2, tool: 'file_edit', source: 'mcp', started_at: '', success: true, path: 'a/b.go', action: 'update', project_root: '/Users/me/file', insertions: 1, diff: '' },
  ] });
  assert.equal(traceProjectPath(both), '/Users/me/cmd');
});

test('没有路径信号的调用落未分类并排最后', () => {
  const groups = groupTracesByProject([
    rec({ id: 1, tool: 'read_file' }),
    rec({ id: 2, command: { workdir: '/Users/me/proj' } }),
    rec({ id: 3, tool: 'read_file' }),
  ]);
  assert.equal(groups.length, 2);
  assert.equal(groups[0].full, '/Users/me/proj');
  assert.equal(groups[0].name, 'proj');
  assert.equal(groups[0].count, 1);
  assert.equal(groups[1].unclassified, true);
  assert.equal(groups[1].name, '未分类');
  assert.equal(groups[1].count, 2);
});

test('Web 摘要按 ID 给多种工具分组，缺少路径的图片仍未分类', () => {
  const records = [
    rec({ id: 1, tool: 'view_image' }),
    rec({ id: 2, tool: 'read_file' }),
    rec({ id: 3, tool: 'tree_dir' }),
    rec({ id: 4, tool: 'view_image' }),
    rec({ id: 5, command: { workdir: '/w/repo/sub' } }),
  ];
  const groups = groupTracesByProject(records, { 1: '/w/repo/', 2: '/w/repo', 3: '/w/repo-extra', 5: '/w/repo' });
  assert.deepEqual(groups.map(({ full, records }) => [full, records.map(({ id }) => id)]), [
    ['/w/repo', [1, 2, 5]], ['/w/repo-extra', [3]], ['', [4]],
  ]);
});

test('同一路径归一组并统计次数、失败数、平均耗时', () => {
  const groups = groupTracesByProject([
    rec({ id: 1, command: { workdir: '/w/proj' }, duration_ms: 100 }),
    rec({ id: 2, command: { workdir: '/w/proj/' }, duration_ms: 300, success: false }),
  ]);
  assert.equal(groups.length, 1);
  assert.equal(groups[0].count, 2);
  assert.equal(groups[0].errors, 1);
  assert.equal(groups[0].avgMs, 200);
});

test('项目失败数计入命令失败和超时，排除运行中的命令', () => {
  const records = [
    rec({ id: 1, command: { command_ok: false } }),
    rec({ id: 2, command: { timed_out: true } }),
    rec({ id: 3, command: { status: 'running' } }),
    rec({ id: 4, command: { status: 'running', exit_code: 0 } }),
  ];
  const [group] = groupTracesByProject(records, { 1: '/w/proj', 2: '/w/proj', 3: '/w/proj', 4: '/w/proj' });
  assert.equal(group.count, 4);
  assert.equal(group.errors, 2);
});

test('同名路径用多段后缀区分，不同名保持末段', () => {
  const groups = groupTracesByProject([
    rec({ id: 1, command: { workdir: '/a/work/agentdock' } }),
    rec({ id: 2, command: { workdir: '/b/oss/agentdock' } }),
    rec({ id: 3, command: { workdir: '/c/unique' } }),
  ]);
  const names = groups.map((g) => g.name).sort();
  assert.deepEqual(names, ['oss/agentdock', 'unique', 'work/agentdock']);
});

test('按次数降序排列，未分类固定最后', () => {
  const groups = groupTracesByProject([
    rec({ id: 1, tool: 'read_file' }),
    rec({ id: 2, command: { workdir: '/a/one' } }),
    rec({ id: 3, command: { workdir: '/b/two' } }),
    rec({ id: 4, command: { workdir: '/b/two' } }),
  ]);
  assert.deepEqual(groups.map((g) => g.full), ['/b/two', '/a/one', '']);
});

test('old Core: a task-bound trace never adopts an inferred subdirectory', () => {
  const records = [
    rec({ id: 161623, task_id: 'tsk_2d', tool: 'read_file' }),
    rec({ id: 2, task_id: 'empty', command: { workdir: '/w/app' } }),
    rec({ id: 3, task_id: 'deleted', command: { workdir: '/w/app' } }),
    rec({ id: 4, tool: 'search_text' }),
  ];
  const inferred = { 161623: '/w/bw-platform/ui-cabinet/app', 2: '/w/app', 3: '/w/app', 4: '/w/app' };
  const taskById = new Map([['tsk_2d', { project: '/w/bw-platform' }], ['empty', {}]]);
  const groups = groupTracesByProject(records, inferred, { taskById });
  assert.deepEqual(groups.map(g => [g.name, g.records.map(r => r.id)]), [
    ['app', [4]], ['bw-platform', [161623]], ['未分类', [2, 3]],
  ]);
});

test('new Core: task-first projection also labels tasks absent from the web task list', () => {
  const trace = rec({ id: 161623, task_id: 'tsk_2d', command: { workdir: '/w/app' } });
  const taskById = new Map([['tsk_2d', { project: '/w/stale' }]]);
  const options = { taskFirstProjection: true, taskById };
  assert.equal(traceProjectPath(trace, { 161623: '/w/bw-platform' }, options), '/w/bw-platform');
  assert.equal(traceProjectPath(trace, {}, options), '');
});

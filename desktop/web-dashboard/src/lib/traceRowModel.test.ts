import assert from 'node:assert/strict';
import test from 'node:test';
import type { TraceRecord } from '../api';
import { buildTraceRowModel, shouldShowTaskRow } from './traceRowModel.ts';

function rec(partial: Partial<TraceRecord> = {}): TraceRecord {
  return {
    id: 1,
    tool: 'bash',
    source: 'local',
    started_at: '2026-12-12T13:20:00.000Z',
    duration_ms: 500,
    success: true,
    ...partial,
  };
}

test('成功行：主标题用 intent，毫秒级时长不进 meta，工具名作为次级展示', () => {
  const m = buildTraceRowModel({
    record: rec({ tool: 'bash', intent: '运行 gate 校验', duration_ms: 1.4, command: { summary: 'python3 gate.py', exit_code: 0 } }),
    relTime: () => '5 分钟前',
  });
  assert.equal(m.title, '运行 gate 校验');
  assert.equal(m.titleIsPath, false);
  assert.equal(m.toolLabel, 'bash');
  assert.deepEqual(m.meta, ['5 分钟前']);
  assert.deepEqual(m.badges, []);
});

test('失败行：带失败角标，非 0 退出码不重复表达', () => {
  const m = buildTraceRowModel({
    record: rec({ tool: 'bash', success: false, command: { summary: 'false', exit_code: 1 } }),
  });
  assert.deepEqual(m.badges.map((b) => b.kind), ['error']);
});

test('命令非 0 退出但外层 success：单独退出码角标', () => {
  const m = buildTraceRowModel({
    record: rec({ tool: 'bash', success: true, command: { summary: 'exit 1', exit_code: 1, command_ok: false } }),
  });
  // traceOutcome 已经判 error（command_ok=false），退出码角标不重复
  assert.deepEqual(m.badges.map((b) => b.kind), ['error']);
});

test('运行中行：运行中角标', () => {
  const m = buildTraceRowModel({
    record: rec({ tool: 'bash', command: { status: 'running', summary: 'sleep 10' } }),
  });
  assert.deepEqual(m.badges.map((b) => b.kind), ['running']);
});

test('≥1s 时长进 meta：秒级格式化', () => {
  const m = buildTraceRowModel({
    record: rec({ tool: 'bash', duration_ms: 3369 }),
    relTime: () => '6 分钟前',
  });
  assert.deepEqual(m.meta, ['3.37 s', '6 分钟前']);
});

test('file_edit intent 优先：主路径在 primaryPath，其余文件进 extraPaths', () => {
  const m = buildTraceRowModel({
    record: rec({
      tool: 'file_edit',
      intent: '修复测试断言',
      file_changes: [
        { id: 1, tool: 'file_edit', source: 'local', started_at: '2026-12-12T13:20:00Z', success: true, path: '/repo/a.ts', action: 'edit', insertions: 2, deletions: 1 },
        { id: 2, tool: 'file_edit', source: 'local', started_at: '2026-12-12T13:20:00Z', success: true, path: '/repo/b.ts', action: 'edit', insertions: 5, deletions: 0 },
      ],
    }),
  });
  assert.equal(m.title, '修复测试断言');
  assert.equal(m.primaryPath, '/repo/b.ts');
  assert.deepEqual(m.extraPaths, ['/repo/a.ts', '/repo/b.ts']);
  assert.equal(m.actionLabel, '修改');
  assert.deepEqual(m.diffCounts, { insertions: 7, deletions: 1 });
});

test('无 intent 时用主路径当标题，其余文件不重复主路径', () => {
  const m = buildTraceRowModel({
    record: rec({
      tool: 'file_edit',
      file_changes: [
        { id: 1, tool: 'file_edit', source: 'local', started_at: '2026-12-12T13:20:00Z', success: true, path: '/repo/a.ts', action: 'edit' },
        { id: 2, tool: 'file_edit', source: 'local', started_at: '2026-12-12T13:20:00Z', success: true, path: '/repo/b.ts', action: 'edit' },
      ],
    }),
  });
  assert.equal(m.title, '/repo/b.ts');
  assert.equal(m.titleIsPath, true);
  assert.deepEqual(m.extraPaths, ['/repo/a.ts']);
});

test('read_file 无任何摘要：标题退回工具名，toolLabel 不重复', () => {
  const m = buildTraceRowModel({
    record: rec({ tool: 'read_file', file_changes: [] }),
  });
  assert.equal(m.title, 'read_file');
  assert.equal(m.toolLabel, undefined);
  assert.equal(m.primaryPath, null);
});

test('args_summary 兜底（无 intent/command 时）', () => {
  const m = buildTraceRowModel({
    record: rec({ tool: 'task_manage', args_summary: 'checkpoint · 已完成 4 份文档' }),
  });
  assert.equal(m.title, 'checkpoint · 已完成 4 份文档');
});

test('shouldShowTaskRow：同批次多行才显示任务行', () => {
  const counts = new Map([['tsk_a', 12], ['tsk_b', 1]]);
  const many = buildTraceRowModel({
    record: rec({ task_id: 'tsk_a' }),
    taskCountById: counts,
  });
  const one = buildTraceRowModel({
    record: rec({ task_id: 'tsk_b' }),
    taskCountById: counts,
  });
  const none = buildTraceRowModel({ record: rec({}) });
  assert.equal(shouldShowTaskRow(many), true);
  assert.equal(shouldShowTaskRow(one), false);
  assert.equal(shouldShowTaskRow(none), false);
});

test('partial output failure row keeps the exit code alongside the warning badge', () => {
  const record = rec({ command: { exit_code: 1, command_ok: false, stdout_bytes: 1100 } });
  assert.deepEqual(buildTraceRowModel({ record }).badges, [
    { kind: 'warning', label: '警告' }, { kind: 'exit', code: 1, label: '退出 1' },
  ]);
});

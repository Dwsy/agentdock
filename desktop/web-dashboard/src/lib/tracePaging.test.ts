import assert from 'node:assert/strict';
import test from 'node:test';
import { clampTracePageSize, TRACE_PAGE_SIZE } from './tracePaging.ts';
import { traceToolGroupLabel } from './traceToolGroups.ts';

test('页大小档位包含 10/20/50/100 且默认 20', () => {
  assert.equal(clampTracePageSize(10), 10);
  assert.equal(clampTracePageSize(20), 20);
  assert.equal(clampTracePageSize(50), 50);
  assert.equal(clampTracePageSize(100), 100);
  assert.equal(TRACE_PAGE_SIZE, 20);
});

test('页大小钳制：非法值（含旧硬编码 30 与损坏存储）回默认 20', () => {
  for (const value of [30, 0, -1, 500, 15, Number.NaN, undefined, null, '30', 'abc', {}]) {
    assert.equal(clampTracePageSize(value), 20, `value=${String(value)}`);
  }
  assert.equal(clampTracePageSize('50'), 50);
});

test('工具分组映射：四类已知工具与未知工具兜底', () => {
  assert.equal(traceToolGroupLabel('read_file'), '文件');
  assert.equal(traceToolGroupLabel('bash'), '命令');
  assert.equal(traceToolGroupLabel('mcp_tool_call'), 'MCP');
  assert.equal(traceToolGroupLabel('recall_search'), '任务与记忆');
  assert.equal(traceToolGroupLabel('totally_unknown_tool'), '其他');
});

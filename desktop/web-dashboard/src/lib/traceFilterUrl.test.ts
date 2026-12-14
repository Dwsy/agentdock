import assert from 'node:assert/strict';
import test from 'node:test';
import { readTraceFilters, splitDashboardHash, traceFilterParams, traceHeaderToken } from './traceFilterUrl.ts';

test('追踪链接可恢复所有筛选，保留中文和 URL 特殊字符', () => {
  const filters = { tool: 'search_text', task: 'tsk_z', status: 'fail' as const, query: '日志 / a+b & #', header: 'x-client', headerToken: traceHeaderToken('x-client', 'client-private-value') };
  const url = '#traces?' + traceFilterParams(filters);
  assert.equal(url.includes('client-private-value'), false);
  assert.deepEqual(readTraceFilters(url), filters);
  assert.equal(splitDashboardHash('#/traces?tool=search_text').page, 'traces');
});

test('无筛选的链接保持简短；无效状态或缺维度的 token 不生效', () => {
  assert.equal(String(traceFilterParams({ tool: 'all', task: '', query: '  ', headerToken: '0011223344556677' })), '');
  assert.deepEqual(readTraceFilters('#tasks?tool=bash'), {});
  const got = readTraceFilters('#traces?tool=all&status=bogus&task=%20tsk_x%20&header_key=0011223344556677');
  assert.equal(got.tool, undefined);
  assert.equal(got.status, undefined);
  assert.equal(got.task, 'tsk_x');
  assert.equal(got.headerToken, undefined);
  assert.equal(readTraceFilters('#traces?header=X-AGENT&header_key=nope').header, 'x-agent');
  assert.equal(readTraceFilters('#traces?header=X-AGENT&header_key=nope').headerToken, undefined);
});

test('不同维度或值不会复用相同的标识', () => {
  const first = traceHeaderToken('__local_ua', '同一值');
  assert.match(first, /^[0-9a-f]{16}$/);
  assert.equal(first, traceHeaderToken('__local_ua', '同一值'));
  assert.notEqual(first, traceHeaderToken('__local_ua', '另一个值'));
  assert.notEqual(first, traceHeaderToken('x-agent', '同一值'));
});

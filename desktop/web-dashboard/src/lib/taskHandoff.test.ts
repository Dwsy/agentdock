import assert from 'node:assert/strict';
import test from 'node:test';
import type { TaskActivity, TaskDetail } from '../api';
import { buildTaskHandoff } from './taskHandoff.ts';

const task: TaskDetail['task'] = {
  id: 'tsk_2', title: '修复订单时间线', goal: '补齐缺失的事件翻译', status: 'active', phase: 'verify',
  updated_at: '2026-12-14T01:34:00Z', created_at: '2026-12-14T00:00:00Z',
  summary: '已补齐词条，尚未发布', conditions: [], events: [],
  steps: [
    { id: 'lang', title: '补齐七语词条', status: 'completed', updated_at: '' },
    { id: 'smoke', title: '复验订单抽屉', status: 'in_progress', updated_at: '' },
  ],
};

const activity: TaskActivity = {
  ok: true, source: '', task_id: task.id, mode: 'memory', call_count: 4, calls: [], change_count: 0, file_changes: [],
};

test('交接说明列出真实验证、未完成步骤和可打开的任务、证据链接', () => {
  const text = buildTaskHandoff({
    ...task,
    final_review: { status: 'failed', verified_facts: ['449 项测试通过'], open_risks: ['新版尚未发布'], missing_checks: ['已登录页面核验'] },
  }, { dashboardUrl: 'https://user:pass@example.test/dashboard/?token=secret#traces?header_key=old', activity });
  assert.match(text, /## 已验证\n- 449 项测试通过/);
  assert.match(text, /未完成步骤：复验订单抽屉/);
  assert.match(text, /待验证：已登录页面核验/);
  assert.match(text, /下一步\n继续当前步骤：复验订单抽屉。/);
  assert.match(text, /\[打开任务详情\]\(https:\/\/example.test\/dashboard\/#tasks\?task_detail=tsk_2\)/);
  assert.match(text, /\[查看关联调用（4 条）\]\(https:\/\/example.test\/dashboard\/#traces\?task=tsk_2\)/);
  assert.doesNotMatch(text, /user:pass|secret|header_key=old/);
});

test('不把摘要、事件和已完成步骤冒充验收结果；任务状态决定接手动作', () => {
  const withEvent = { ...task, status: 'blocked', blocker: '等待测试服务器', events: [{ summary: 'RAW_EVENT_NO_COPY', type: 'checkpoint', created_at: '' }] };
  const text = buildTaskHandoff(withEvent);
  assert.match(text, /## 已验证\n- 未记录已验证事实。/);
  assert.match(text, /先解除阻塞：等待测试服务器/);
  assert.doesNotMatch(text, /RAW_EVENT_NO_COPY|补齐七语词条/);
  const done = buildTaskHandoff({ ...task, status: 'completed', steps: [] });
  assert.match(done, /已完成/);
  assert.match(done, /如需追加工作，另建任务/);
});

test('略去原始数据，清理标注的凭据与外部链接，拒绝非 HTTP 链接', () => {
  const summary = [
    '进展 https://private.test/run?password=RAW_URL',
    'Authorization: Bearer RAW_HEADER',
    '{"api_key": "RAW_JSON"}',
    'token=RAW_TOKEN',
    'stdout: RAW_OUTPUT',
    '\x60\x60\x60bash',
    'RAW_FENCED_CODE',
    '\x60\x60\x60',
    'RAW_OK',
  ].join('\n');
  const text = buildTaskHandoff({ ...task, summary }, { dashboardUrl: 'javascript:alert(1)', activity });
  assert.match(text, /进展/);
  assert.match(text, /RAW\\_OK/);
  assert.doesNotMatch(text, /private\.test|RAW\\?_(URL|HEADER|JSON|TOKEN|OUTPUT|FENCED)|javascript:/);
});

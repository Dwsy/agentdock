import type { TaskActivity, TaskDetail } from '../api';

type Review = {
  status?: string;
  verified_facts?: string[];
  open_risks?: string[];
  missing_checks?: string[];
};

type HandoffTask = TaskDetail['task'] & { final_review?: Review };
type HandoffOptions = {
  dashboardUrl?: string;
  activity?: TaskActivity | null;
};

const statusLabel: Record<string, string> = {
  active: '进行中', blocked: '阻塞', completed: '已完成', cancelled: '已取消',
};

const phaseLabel: Record<string, string> = {
  plan: '计划', check: '检查', execute: '执行', verify: '验证', closeout: '收尾',
};

// Task notes are human-authored. Omit pasted code/log blocks and mask common
// credential forms before exposing a short excerpt in a shareable clipboard.
function handoffNote(text?: string, limit = 260): string {
  if (!text) return '';
  const sanitized = text
    .replace(/^\s*(?:\x60{3,}|~{3,})[^\n]*\n[\s\S]*?(?:^\s*(?:\x60{3,}|~{3,})[^\n]*$|(?![\s\S]))/gm, '[代码或日志已省略]')
    .replace(/-----BEGIN [^-]+-----[\s\S]*?(?:-----END [^-]+-----|$)/g, '[私密内容已省略]')
    .replace(/\b(?:https?|wss?):\/\/[^\s<>)\]]+/gi, '[外部链接已省略]')
    .replace(/^\s*(?:stdout|stderr|raw[_ ]?(?:args|output)|request[_ ]?headers)\s*[:：].*$/gim, '[原始数据已省略]')
    .replace(/\b(?:authorization|(?:set-)?cookie)\s*[:=：]\s*[^\r\n,;]*/gi, '[凭据已隐藏]')
    .replace(/\b(?:bearer|basic)\s+[a-z0-9._~+/=-]+/gi, '[凭据已隐藏]')
    .replace(/["']?\b(?:[\w-]*(?:token|password|passwd|secret|api[_-]?key|private[_-]?key))\b["']?\s*[:=：]\s*(?:"[^"\r\n]*"?|'[^'\r\n]*'?|[^\s,;}\]]+)/gi, '[凭据已隐藏]')
    .replace(/\b(?:ghp_|github_pat_|gho_|sk-|pair_|nx_)[A-Za-z0-9_-]{8,}\b/g, '[凭据已隐藏]')
    .replace(/\s+/g, ' ')
    .trim();
  const chars = Array.from(sanitized);
  const clipped = chars.length > limit ? chars.slice(0, limit).join('') + '…' : sanitized;
  return clipped.replace(/[\\*_\x60\[\]<>]/g, '\\$&');
}

function notes(values: readonly string[] | undefined, maximum = 5) {
  return [...new Set((values ?? []).map((text) => handoffNote(text)).filter(Boolean))].slice(0, maximum);
}

function dashboardLink(base: string | undefined, page: 'tasks' | 'traces', id: string) {
  if (!base) return undefined;
  try {
    const url = new URL(base);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return undefined;
    url.username = '';
    url.password = '';
    url.search = '';
    url.hash = page + '?' + new URLSearchParams({ [page === 'tasks' ? 'task_detail' : 'task']: id });
    return url.href.replace(/[()]/g, (char) => char === '(' ? '%28' : '%29');
  } catch {
    return undefined;
  }
}

export function buildTaskHandoff(task: HandoffTask, options: HandoffOptions = {}): string {
  const review = task.final_review;
  const reviewStatus = review?.status ?? task.review_status;
  const taskLink = dashboardLink(options.dashboardUrl, 'tasks', task.id);
  const traceLink = dashboardLink(options.dashboardUrl, 'traces', task.id);
  const status = statusLabel[task.status] ?? handoffNote(task.status);
  const phase = phaseLabel[task.phase] ?? handoffNote(task.phase);
  const title = handoffNote(task.title, 120) || '未命名任务';
  const summary = handoffNote(task.summary);
  const goal = handoffNote(task.goal);
  const blocker = handoffNote(task.blocker);
  const facts = notes(review?.verified_facts);
  const risks = notes(review?.open_risks, 3);
  const missingChecks = notes(review?.missing_checks, 3);
  const pending = (task.steps ?? []).filter((step) => step.status !== 'completed');
  const current = pending.find((step) => step.status === 'in_progress' || step.status === 'active') ?? pending[0];
  const currentTitle = handoffNote(current?.title);
  const checked = (task.steps ?? []).length - pending.length;
  const conditions = notes(task.conditions?.map((condition) => condition.text), 3);
  const lines = [
    '# 任务接手：' + title, '',
    '- 任务 ID：' + handoffNote(task.id),
    '- 状态：' + status + (phase ? ' · ' + phase : ''),
  ];
  if (task.updated_at && !Number.isNaN(Date.parse(task.updated_at))) lines.push('- 更新于：' + new Date(task.updated_at).toISOString());
  if (task.steps?.length) lines.push('- 步骤：' + checked + '/' + task.steps.length + ' 已完成');
  lines.push('', '## 目标与进展', goal || '未记录目标。');
  if (summary) lines.push('- 最近进展：' + summary);
  lines.push('', '## 已验证');
  lines.push(...(facts.length ? facts.map((fact) => '- ' + fact) : ['- 未记录已验证事实。']));
  lines.push('', '## 待处理与风险');
  if (blocker) lines.push('- 阻塞：' + blocker);
  for (const step of pending.slice(0, 4)) {
    const text = handoffNote(step.title);
    if (text) lines.push('- 未完成步骤：' + text);
  }
  for (const check of missingChecks) lines.push('- 待验证：' + check);
  for (const risk of risks) lines.push('- 风险：' + risk);
  if (!blocker && !pending.length && !missingChecks.length && !risks.length) {
    lines.push(task.status === 'completed' ? '- 无未完成步骤或阻塞记录。' : '- 未记录具体未完成步骤或阻塞。');
  }

  let next: string;
  if (task.status === 'completed' || task.status === 'cancelled') next = '回顾任务详情与验证记录；如需追加工作，另建任务。';
  else if (task.status === 'blocked') next = blocker ? '先解除阻塞：' + blocker + '；确认解除后再恢复任务。' : '先查看任务详情确认阻塞原因，解除后再恢复任务。';
  else if (currentTitle) next = '继续当前步骤：' + currentTitle + '。';
  else if (missingChecks.length) next = '先完成待验证项：' + missingChecks[0] + '。';
  else if (reviewStatus === 'pass') next = '最终验收已通过，确认没有遗漏后关闭任务。';
  else if (risks.length) next = '先处理已记录风险：' + risks[0] + '。';
  else if (conditions.length) next = '按下一项完成条件检查：' + conditions[0] + '；把结果写回验收。';
  else next = '打开任务详情确认当前范围，记录具体下一步后继续。';
  lines.push('', '## 下一步', next);
  if (taskLink || traceLink) {
    lines.push('', '## 任务与证据');
    if (taskLink) lines.push('- [打开任务详情](' + taskLink + ')');
    if (traceLink) {
      const calls = options.activity?.task_id === task.id && options.activity.ok ? options.activity.call_count : 0;
      lines.push('- [查看关联调用' + (calls > 0 ? '（' + calls + ' 条）' : '') + '](' + traceLink + ')');
    }
  }
  return lines.join('\n');
}

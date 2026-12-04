import type { PrivacyRecord } from '../api.ts';

/** 服务端阈值下限（guard.Floor），低于它的值会被设置校验拒绝。 */
export const THRESHOLD_MIN = 0.5;
export const THRESHOLD_FLOOR = 1;
export const THRESHOLD_DEFAULT = 0.8;
export const PREVIEW_TIMEOUT_MS = 90_000;
export const PINNED_MODEL_FILES = ['model_int8.onnx', 'model_int8.onnx_data', 'tokenizer.json'] as const;

const moment = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
});

/** 服务端时间一律按本地时间显示；无法解析时明确显示「-」。 */
export function formatPrivacyTime(iso?: string): string {
  if (!iso) return '-';
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '-' : moment.format(d);
}

export function isTimeoutError(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError';
}

/** 遮罩预览的等待时间较长，给出可读的提示而不是裸露的 AbortError。 */
export function formatPrivacyError(err: unknown): string {
  if (isTimeoutError(err)) return `本地模型推理超时（超过 ${PREVIEW_TIMEOUT_MS / 1000} 秒）。可以改用更短的文本再试。`;
  return err instanceof Error ? err.message : String(err);
}

/** 把 Go 的 `720h0m0s` 等时长格式化为更易读的中文（无法识别时原样返回）。 */
export function formatLifetime(raw?: string): string {
  if (!raw) return '-';
  const match = /^(\d+)h(?:0m)?(?:0s)?$/.exec(raw.trim());
  if (!match) return raw;
  const hours = Number(match[1]);
  if (hours > 0 && hours % 24 === 0) return `${hours / 24} 天`;
  return `${hours} 小时`;
}

/** 记录里的 agent 是内部标识，用中文解释它的来源。 */
export function scopeLabel(agent?: string): string {
  switch ((agent ?? '').toLowerCase()) {
    case 'manual':
    case 'manual-llm':
      return '手动推理';
    case 'mcpgw':
    case 'mcp':
    case 'mcp-gateway':
      return 'MCP 调用';
    case 'console':
      return '手动测试';
    case '':
      return '未知';
    default:
      return agent as string;
  }
}

/** 种类名称来自服务端清单；未知值时退回原名，不吞掉信息。 */
export const KIND_LABELS: Record<string, string> = {
  EMAIL: '邮箱',
  PHONE: '手机号',
  ACCOUNT: '证件与账号编号',
  PAYMENT_CARD: '银行卡号',
  PERSON: '姓名',
  ADDRESS: '住址',
  IP_ADDRESS: 'IP 地址',
  URL: '网址',
  DATE: '日期',
  SECRET: '密钥与密码',
};

export function kindLabel(kind?: string): string {
  if (!kind) return '未标注';
  return KIND_LABELS[kind] ?? kind;
}

/** 按关键词过滤已拉取的脱敏记录，覆盖来源、服务器/工具、占位符与可还原原文。 */
export function filterPrivacyRecords(records: PrivacyRecord[], query: string): PrivacyRecord[] {
  const q = query.trim().toLowerCase();
  if (!q) return records;
  return records.filter((r) => {
    if (scopeLabel(r.agent).toLowerCase().includes(q)) return true;
    if ((r.agent ?? '').toLowerCase().includes(q)) return true;
    if ((r.server ?? '').toLowerCase().includes(q)) return true;
    if ((r.tool ?? '').toLowerCase().includes(q)) return true;
    if ((r.session ?? '').toLowerCase().includes(q)) return true;
    if (Object.keys(r.kinds ?? {}).some((k) => k.toLowerCase().includes(q) || kindLabel(k).toLowerCase().includes(q))) {
      return true;
    }
    if ((r.placeholders ?? []).some((p) => p.toLowerCase().includes(q))) return true;
    if (Object.values(r.originals ?? {}).some((v) => v.toLowerCase().includes(q))) return true;
    return false;
  });
}

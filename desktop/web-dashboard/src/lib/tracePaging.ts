import type { TraceRecord } from '../api.ts';

/** 页大小可选档位，与后端 traceQueryLimit=500 上限兼容（100 在范围内）。 */
export const TRACE_PAGE_SIZES = [10, 20, 50, 100] as const;
export type TracePageSize = (typeof TRACE_PAGE_SIZES)[number];
export const DEFAULT_TRACE_PAGE_SIZE: TracePageSize = 20;

/**
 * 历史兜底常量，仅未启用偏好场景使用。
 * 实际请求一律以用户偏好值（tracePageSizePreference）为准，本常量不再参与分页请求。
 */
export const TRACE_PAGE_SIZE: TracePageSize = DEFAULT_TRACE_PAGE_SIZE;

/** 把任意来源的值钳制到可选档位；不在档位内（含旧默认值 30、损坏存储）一律回默认 20。 */
export function clampTracePageSize(value: unknown): TracePageSize {
  const candidate = typeof value === 'string' ? Number(value) : value;
  return TRACE_PAGE_SIZES.includes(candidate as TracePageSize)
    ? (candidate as TracePageSize)
    : DEFAULT_TRACE_PAGE_SIZE;
}

// ID follows completion order. An older page can include a call that started later.
export function pageTimeRange(records: TraceRecord[]): { from: string; to: string } | null {
  let min = Infinity;
  let max = -Infinity;
  let from = '';
  let to = '';
  for (const { started_at } of records) {
    const timestamp = Date.parse(started_at);
    if (!Number.isFinite(timestamp)) continue;
    if (timestamp < min) {
      min = timestamp;
      from = started_at;
    }
    if (timestamp > max) {
      max = timestamp;
      to = started_at;
    }
  }
  return from ? { from, to } : null;
}

export function nextBeforeId(records: TraceRecord[]): number | undefined {
  const cursor = Math.min(...records.map(({ id }) => id));
  return Number.isSafeInteger(cursor) && cursor > 0 ? cursor : undefined;
}

import { useCallback, useEffect } from 'react';
import { clampTracePageSize, DEFAULT_TRACE_PAGE_SIZE, type TracePageSize } from './tracePaging';
import { usePersistedState } from './usePersistedState';

/** 调用追踪每页条数的展示偏好：可选档位见 tracePaging.TRACE_PAGE_SIZES，默认 20。 */
export const TRACE_PAGE_SIZE_STORAGE_KEY = 'traces-page-size';

export function useTracePageSizePreference() {
  const [stored, setStored] = usePersistedState<TracePageSize>(TRACE_PAGE_SIZE_STORAGE_KEY, DEFAULT_TRACE_PAGE_SIZE);
  // 存储里可能残留已下线档位或损坏值，先钳制再参与请求，避免发出非法 limit。
  const pageSize = clampTracePageSize(stored);

  useEffect(() => {
    if (stored !== pageSize) setStored(pageSize);
  }, [stored, pageSize, setStored]);

  const setPageSize = useCallback((next: TracePageSize) => {
    setStored(clampTracePageSize(next));
  }, [setStored]);

  return [pageSize, setPageSize] as const;
}

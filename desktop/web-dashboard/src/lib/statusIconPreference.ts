import { usePersistedState } from './usePersistedState';

/** 调用列表行首状态图标的展示偏好，默认关闭（状态已由文字颜色表达）。 */
export const STATUS_ICON_STORAGE_KEY = 'traces-show-status-icon';

export function useStatusIconPreference() {
  return usePersistedState(STATUS_ICON_STORAGE_KEY, false);
}

import { useCallback, useEffect, useSyncExternalStore } from 'react';
import { splitDashboardHash } from './traceFilterUrl';

const routeEvent = 'dashboardroutechange';

export function getDashboardHash() {
  return window.location.hash;
}

function subscribe(onChange: () => void) {
  window.addEventListener('hashchange', onChange);
  window.addEventListener('popstate', onChange);
  window.addEventListener(routeEvent, onChange);
  return () => {
    window.removeEventListener('hashchange', onChange);
    window.removeEventListener('popstate', onChange);
    window.removeEventListener(routeEvent, onChange);
  };
}

export function useDashboardHash() {
  return useSyncExternalStore(subscribe, getDashboardHash);
}

export function writeDashboardHash(page: string, params?: URLSearchParams, replace = false) {
  const query = params?.toString();
  const next = '#' + page + (query ? '?' + query : '');
  const current = getDashboardHash();
  if (current === next || (!replace && !params && splitDashboardHash(current).page === page)) return;
  if (replace) window.history.replaceState(window.history.state, '', next);
  else window.history.pushState(window.history.state, '', next);
  // pushState/replaceState do not emit hashchange.
  window.dispatchEvent(new Event(routeEvent));
}

/** Browser navigation is the source of truth for the current dashboard page. */
export function useHashRoute<T extends string>(validIds: readonly T[], defaultId: T): [T, (id: T, params?: URLSearchParams) => void] {
  const getPage = useCallback(() => {
    const { page } = splitDashboardHash(getDashboardHash());
    return (validIds as readonly string[]).includes(page) ? (page as T) : defaultId;
  }, [validIds, defaultId]);
  const page = useSyncExternalStore(subscribe, getPage);

  useEffect(() => {
    // Normalize only an invalid or missing page; an explicit route can carry filters.
    const raw = splitDashboardHash(getDashboardHash()).page;
    if (!(validIds as readonly string[]).includes(raw)) writeDashboardHash(defaultId, undefined, true);
  }, [defaultId, validIds]);

  return [page, writeDashboardHash];
}

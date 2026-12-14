export type TraceFilters = {
  tool?: string;
  task?: string;
  status?: 'ok' | 'fail';
  query?: string;
  header?: string;
  headerToken?: string;
};

export function splitDashboardHash(hash: string) {
  const raw = hash.replace(/^#\/?/, '');
  const boundary = raw.indexOf('?');
  return boundary < 0
    ? { page: raw, params: new URLSearchParams() }
    : { page: raw.slice(0, boundary), params: new URLSearchParams(raw.slice(boundary + 1)) };
}

const clean = (value: string | null | undefined) => value?.trim() || undefined;
const headerName = (value: string | null | undefined) =>
  value && /^[a-z0-9_.!#$%&'*+^_|~_-]+$/i.test(value) ? value.toLowerCase() : undefined;
const isHeaderToken = (value: string | null | undefined): value is string => !!value && /^[a-f0-9]{16}$/.test(value);

export function readTraceFilters(hash: string): TraceFilters {
  const { page, params } = splitDashboardHash(hash);
  if (page !== 'traces') return {};
  const tool = clean(params.get('tool'));
  const status = params.get('status');
  const header = headerName(params.get('header'));
  const token = params.get('header_key');
  return {
    tool: tool !== 'all' ? tool : undefined,
    task: clean(params.get('task')),
    status: status === 'ok' || status === 'fail' ? status : undefined,
    query: clean(params.get('q')),
    header,
    headerToken: header && isHeaderToken(token) ? token : undefined,
  };
}

export function traceFilterParams(filters: TraceFilters) {
  const params = new URLSearchParams();
  if (filters.tool && filters.tool !== 'all') params.set('tool', filters.tool);
  if (filters.task) params.set('task', filters.task);
  if (filters.status) params.set('status', filters.status);
  const query = clean(filters.query);
  if (query) params.set('q', query);
  const header = headerName(filters.header);
  if (header) {
    params.set('header', header);
    if (isHeaderToken(filters.headerToken)) params.set('header_key', filters.headerToken);
  }
  return params;
}

// Keep raw request-header values out of links and browser history. The token is
// a stable lookup key within an already-visible page, not a security boundary.
export function traceHeaderToken(name: string, value: string) {
  let hash = 0xcbf29ce484222325n;
  for (const byte of new TextEncoder().encode(name + '\u0000' + value)) {
    hash = BigInt.asUintN(64, (hash ^ BigInt(byte)) * 0x100000001b3n);
  }
  return hash.toString(16).padStart(16, '0');
}

import { parseTraceResult } from './traceDetail.ts';

type RawSearchArgs = {
  query?: unknown;
  path?: unknown;
  regex?: unknown;
  case_sensitive?: unknown;
  include_hidden?: unknown;
  include_ignored?: unknown;
  glob?: unknown;
  include_globs?: unknown;
  exclude_globs?: unknown;
  context_lines?: unknown;
  max_results?: unknown;
  runtime?: unknown;
  wsl_distribution?: unknown;
};

export type SearchTraceMatch = {
  path: string;
  line?: number;
  column?: number;
  preview: string;
  matchText?: string;
  before: string[];
  after: string[];
};

type RawResult = {
  matches?: unknown;
  engine?: unknown;
  truncated?: unknown;
  partial?: unknown;
  skipped_large_files?: unknown;
  error?: unknown;
  message?: unknown;
};

const string = (value: unknown) => typeof value === 'string' ? value : undefined;
const strings = (value: unknown): string[] =>
  Array.isArray(value) ? value.filter((entry): entry is string => typeof entry === 'string') : [];
const integer = (value: unknown, minimum = 1) =>
  typeof value === 'number' && Number.isSafeInteger(value) && value >= minimum ? value : undefined;

export function parseSearchArgs(text?: string) {
  const raw = parseTraceResult<RawSearchArgs>(text);
  if (!raw || Array.isArray(raw) || typeof raw.query !== 'string') return null;
  const glob = string(raw.glob);
  return {
    query: raw.query,
    path: string(raw.path) || '.',
    regex: raw.regex === true,
    caseSensitive: raw.case_sensitive === true,
    includeHidden: raw.include_hidden === true,
    includeIgnored: raw.include_ignored === true,
    include: [...new Set([...strings(raw.include_globs), ...(glob ? [glob] : [])])],
    exclude: strings(raw.exclude_globs),
    context: integer(raw.context_lines, 0) ?? 0,
    max: integer(raw.max_results) ?? 20,
    runtime: string(raw.runtime),
    distribution: string(raw.wsl_distribution),
  };
}

export function parseSearchResult(text?: string) {
  const raw = parseTraceResult<RawResult>(text);
  if (!Array.isArray(raw?.matches)) return null;
  const matches = raw.matches.flatMap((entry: unknown): SearchTraceMatch[] => {
    if (!entry || typeof entry !== 'object') return [];
    const { path, line, column, preview, match_text, before, after } = entry as {
      path?: unknown; line?: unknown; column?: unknown; preview?: unknown;
      match_text?: unknown; before?: unknown; after?: unknown;
    };
    if (typeof path !== 'string' || !path || typeof preview !== 'string') return [];
    return [{ path, line: integer(line), column: integer(column), preview,
      matchText: string(match_text), before: strings(before), after: strings(after) }];
  });
  return {
    matches,
    omitted: raw.matches.length - matches.length,
    engine: string(raw.engine),
    truncated: raw.truncated === true,
    partial: raw.partial === true,
    skippedLarge: integer(raw.skipped_large_files),
  };
}

export function searchErrorText(text?: string) {
  const raw = parseTraceResult<RawResult>(text);
  const message = string(raw?.error) || string(raw?.message);
  return message?.trim() || undefined;
}

const utf8 = new TextEncoder();
const decoder = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true });

// rg and the Go fallback return 1-based UTF-8 byte columns, not JavaScript indices.
export function splitSearchPreview(match: Pick<SearchTraceMatch, 'column' | 'preview' | 'matchText'>) {
  const { column, preview, matchText } = match;
  if (!column || !matchText) return undefined;
  const bytes = utf8.encode(preview);
  if (column > bytes.length) return undefined;
  try {
    const left = decoder.decode(bytes.subarray(0, column - 1));
    if (!preview.startsWith(matchText, left.length)) return undefined;
    return { left, hit: matchText, right: preview.slice(left.length + matchText.length) };
  } catch {
    return undefined;
  }
}

export function groupSearchMatches(matches: SearchTraceMatch[]) {
  const groups = new Map<string, SearchTraceMatch[]>();
  for (const match of matches) {
    const group = groups.get(match.path);
    if (group) group.push(match);
    else groups.set(match.path, [match]);
  }
  return groups;
}

import { parseTraceResult } from './traceDetail.ts';

function object(value: unknown): Record<string, unknown> | undefined {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
}

const string = (value: unknown) => typeof value === 'string' ? value : undefined;
const strings = (value: unknown) => Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];
const count = (value: unknown) => typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : undefined;
const limit = (value: unknown, fallback: number, max: number) => (count(value) ?? 0) > 0 ? Math.min(count(value)!, max) : fallback;
const maxDepth = 20;

export function parseTreeArgs(text?: string) {
  const raw = object(parseTraceResult(text));
  if (!raw) return null;
  const patterns = strings(raw.patterns);
  const entryType = raw.entry_type === 'file' ? '仅文件' : raw.entry_type === 'directory' ? '仅目录' : '文件和目录';
  return {
    path: string(raw.path) || '.',
    depth: limit(raw.max_depth, 1, maxDepth),
    maxEntries: limit(raw.max_entries, 200, 5000),
    patterns: patterns.length ? patterns : ['**/*'],
    exclude: strings(raw.exclude_patterns),
    entryType,
    hidden: raw.include_hidden === true,
    ignored: raw.include_ignored === true,
    format: raw.format === 'entries' ? '结构化条目' : '目录树',
    runtime: [string(raw.runtime), string(raw.wsl_distribution)].filter(Boolean).join(' · '),
  };
}

export type TreeTraceNode = {
  name: string;
  directory: boolean;
  children: TreeTraceNode[];
  size?: number;
  modified?: string;
};

function fromTreeText(text: string) {
  const roots: TreeTraceNode[] = [];
  const parents = [roots];
  if (!text) return roots;
  const lines = text.replace(/\r?\n$/, '').split(/\r?\n/);
  for (const line of lines) {
    const indent = line.match(/^ */)![0].length;
    const depth = indent / 2;
    const directory = line.endsWith('/');
    const name = line.slice(indent, directory ? -1 : undefined);
    // A malformed hierarchy can be shown verbatim rather than guessing a parent.
    if (!Number.isInteger(depth) || depth >= maxDepth || depth >= parents.length || !name || name.includes('/')) return null;
    const node = { name, directory, children: [] };
    parents[depth].push(node);
    parents.length = depth + 1;
    if (directory) parents.push(node.children);
  }
  return roots;
}

function fromEntries(entries: unknown[]) {
  const roots: TreeTraceNode[] = [];
  const byPath = new Map<string, TreeTraceNode>();
  let omitted = 0;
  for (const value of entries) {
    const entry = object(value);
    const parts = string(entry?.path)?.split('/');
    if (!entry || !parts || parts.length > maxDepth || parts.some((name) => !name) || (entry.type !== 'file' && entry.type !== 'directory')) {
      omitted++;
      continue;
    }
    let siblings = roots;
    let path = '';
    for (const [index, name] of parts.entries()) {
      path += '/' + name;
      const last = index === parts.length - 1;
      let node = byPath.get(path);
      if (!node) {
        node = { name, directory: !last || entry.type === 'directory', children: [] };
        byPath.set(path, node);
        siblings.push(node);
      }
      if (last) {
        node.size = count(entry.size_bytes);
        node.modified = string(entry.modified);
      }
      siblings = node.children;
    }
  }
  return { roots, omitted };
}

export function parseTreeResult(text?: string) {
  const raw = object(parseTraceResult(text));
  if (!raw) return null;
  const tree = string(raw.tree);
  const entries = Array.isArray(raw.entries) ? raw.entries : undefined;
  if (tree === undefined && !entries) return null;
  const parsed = entries ? fromEntries(entries) : { roots: fromTreeText(tree ?? ''), omitted: 0 };
  return {
    ...parsed,
    fallbackText: parsed.roots === null ? tree : undefined,
    path: string(raw.path),
    engine: string(raw.engine),
    count: count(raw.entry_count) ?? entries?.length,
    depth: count(raw.max_depth),
    truncated: raw.truncated === true,
    partial: raw.partial === true,
    skipped: strings(raw.skipped_paths),
  };
}

export function treeErrorText(text?: string) {
  const raw = object(parseTraceResult(text));
  const error = object(raw?.error);
  return (string(raw?.error) || string(error?.message) || string(raw?.message))?.trim() || undefined;
}

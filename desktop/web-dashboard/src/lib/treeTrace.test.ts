import assert from 'node:assert/strict';
import test from 'node:test';
import { parseTreeArgs, parseTreeResult, treeErrorText } from './treeTrace.ts';

test('目录参数显示真实默认值、筛选规则和遍历上限', () => {
  const defaults = parseTreeArgs('{}')!;
  assert.deepEqual([defaults.path, defaults.depth, defaults.maxEntries, defaults.format], ['.', 1, 200, '目录树']);
  assert.deepEqual(defaults.patterns, ['**/*']);
  const selected = parseTreeArgs(JSON.stringify({
    path: '/sample path', max_depth: 90, max_entries: 30, entry_type: 'file',
    patterns: ['**/*.ts'], exclude_patterns: ['dist/**'], include_hidden: true, format: 'entries', runtime: 'wsl', wsl_distribution: 'Debian',
  }))!;
  assert.deepEqual([selected.path, selected.depth, selected.maxEntries, selected.entryType, selected.hidden, selected.ignored, selected.runtime],
    ['/sample path', 20, 30, '仅文件', true, false, 'wsl · Debian']);
  assert.deepEqual([selected.patterns, selected.exclude], [['**/*.ts'], ['dist/**']]);
  assert.equal(parseTreeArgs('[]'), null);
});

test('紧凑树按两空格保留父子关系，并正确显示跳过项和截断', () => {
  const result = parseTreeResult(JSON.stringify({
    path: '.', engine: 'fd', tree: 'src/\n  lib/\n    file with spaces.ts\n  main.ts\nREADME.md\n',
    entry_count: 5, max_depth: 3, truncated: true, partial: true, skipped_paths: ['private'],
  }))!;
  assert.deepEqual(result.roots?.map((node) => node.name), ['src', 'README.md']);
  assert.equal(result.roots?.[0].children[0].children[0].name, 'file with spaces.ts');
  assert.deepEqual([result.count, result.depth, result.truncated, result.partial, result.skipped], [5, 3, true, true, ['private']]);
});

test('结构化文件条目构建未被匹配的父目录，并保留尺寸和时间', () => {
  const result = parseTreeResult(JSON.stringify({ entries: [
    { name: 'file', path: 'only/files/file', type: 'file', size_bytes: 0, modified: '2026-01-01T00:00:00Z' },
    { path: 'only', type: 'directory' }, { path: 'invalid' },
  ] }))!;
  const root = result.roots?.[0];
  assert.equal(root?.directory, true);
  assert.deepEqual(root?.children[0].children[0], { name: 'file', directory: false, children: [], size: 0, modified: '2026-01-01T00:00:00Z' });
  assert.equal(result.omitted, 1);
});

test('区分空树、错缩进、截断 JSON 与真实错误返回', () => {
  assert.deepEqual(parseTreeResult('{"tree":"","entry_count":0}')?.roots, []);
  assert.deepEqual(parseTreeResult('{"entries":[],"entry_count":0}')?.roots, []);
  assert.equal(parseTreeResult(JSON.stringify({ tree: 'src/\n   broken\n' }))?.fallbackText, 'src/\n   broken\n');
  assert.equal(parseTreeResult('{"tree":"src…(truncated)'), null);
  assert.equal(treeErrorText('{"error":{"message":"permission denied"}}'), 'permission denied');
});

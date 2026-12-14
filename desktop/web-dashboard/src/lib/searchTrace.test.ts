import assert from 'node:assert/strict';
import test from 'node:test';
import { groupSearchMatches, parseSearchArgs, parseSearchResult, searchErrorText, splitSearchPreview } from './searchTrace.ts';

test('search input normalizes defaults, globs and explicit options', () => {
  assert.deepEqual(parseSearchArgs('{"query":"A"}'), {
    query: 'A', path: '.', regex: false, caseSensitive: false, includeHidden: false, includeIgnored: false,
    include: [], exclude: [], context: 0, max: 20, runtime: undefined, distribution: undefined,
  });
  const args = parseSearchArgs(JSON.stringify({ query: '^status', path: 'src', regex: true,
    case_sensitive: true, include_hidden: true, include_ignored: true, glob: '*.go',
    include_globs: ['*.go', '**/*.ts'], exclude_globs: ['**/vendor/**'], context_lines: 2, max_results: 100 }));
  assert.deepEqual(args?.include, ['*.go', '**/*.ts']);
  assert.deepEqual(args?.exclude, ['**/vendor/**']);
  assert.deepEqual([args?.path, args?.context, args?.max, args?.regex, args?.caseSensitive, args?.includeHidden, args?.includeIgnored],
    ['src', 2, 100, true, true, true, true]);
  assert.equal(parseSearchArgs('{"query": …(truncated)'), null);
});

test('real search match shapes: groups by file, null context, partial results and omitted malformed records', () => {
  const row = (path: string, line: number) => ({ path, line, column: 1, preview: 'x /* source */', match_text: 'x', before: null, after: ['next'] });
  const data = parseSearchResult(JSON.stringify({ engine: 'go_fallback', partial: true, truncated: true, skipped_large_files: 2,
    matches: [row('a', 1), row('b', 2), row('a', 3), { path: 'broken' }] }));
  assert.ok(data);
  assert.deepEqual([data.partial, data.truncated, data.skippedLarge, data.omitted], [true, true, 2, 1]);
  assert.deepEqual(data.matches[0].before, []);
  assert.deepEqual(data.matches[0].after, ['next']);
  assert.deepEqual([...groupSearchMatches(data.matches)].map(([path, rows]) => [path, rows.map((r) => r.line)]), [['a', [1, 3]], ['b', [2]]]);
  assert.equal(parseSearchResult('{"matches":[]}')?.matches.length, 0);
  assert.equal(parseSearchResult('{"matches": …(truncated)'), null);
  assert.equal(searchErrorText('{"error":"Invalid pattern"}'), 'Invalid pattern');
});

test('highlights the reported byte position without guessing for inconsistent previews', () => {
  assert.deepEqual(splitSearchPreview({ preview: '字🙂 xx xx', column: 12, matchText: 'xx' }), { left: '字🙂 xx ', hit: 'xx', right: '' });
  assert.equal(splitSearchPreview({ preview: '字xx', column: 2, matchText: 'xx' }), undefined);
  assert.equal(splitSearchPreview({ preview: '[redacted] xx', column: 1, matchText: 'xx' }), undefined);
});

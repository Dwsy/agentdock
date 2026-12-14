import { useMemo, useState, type ReactNode } from 'react';
import { FileText, Search } from 'lucide-react';
import CopyButton from './CopyButton';
import { groupSearchMatches, splitSearchPreview, type parseSearchArgs, type parseSearchResult, type SearchTraceMatch } from '../lib/searchTrace';

const cardClass = 'min-w-0 rounded-xl border border-border/60 bg-card/30';
const monoClass = 'min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere] font-mono';
type Args = NonNullable<ReturnType<typeof parseSearchArgs>>;
type Result = NonNullable<ReturnType<typeof parseSearchResult>>;

function Setting({ label, children }: { label: string; children: ReactNode }) {
  return <div className="min-w-0">
    <dt className="text-[11px] text-muted-foreground">{label}</dt>
    <dd className="mt-0.5 min-w-0 text-xs text-foreground">{children}</dd>
  </div>;
}

export function SearchArgsCard({ data }: { data: Args }) {
  return (
    <section aria-label="搜索参数" className={cardClass}>
      <div className="flex items-center gap-1.5 border-b border-border/60 px-3 py-2 text-xs font-medium">
        <Search size={13} aria-hidden="true" /> 搜索参数
      </div>
      <div className="space-y-2.5 px-3 py-2.5">
        <div className="code-surface flex items-start gap-2 rounded-lg px-2.5 py-1.5">
          <code className={monoClass + ' flex-1 text-xs leading-relaxed'}>{data.query || '（空关键词）'}</code>
          {data.query && <CopyButton text={data.query} label="复制搜索词" />}
        </div>
        <dl className="grid grid-cols-1 gap-x-4 gap-y-2 sm:grid-cols-2">
          <Setting label="搜索路径"><code className={monoClass}>{data.path}</code></Setting>
          <Setting label="匹配模式">{data.regex ? '正则表达式' : '普通文本'} · {data.caseSensitive ? '区分大小写' : '不区分大小写'}</Setting>
          <Setting label="范围">{data.includeHidden ? '包含隐藏文件' : '跳过隐藏文件'} · {data.includeIgnored ? '包含忽略文件' : '遵循忽略规则'}</Setting>
          <Setting label="限制">最多 {data.max} 处 · 上下文 {data.context} 行</Setting>
          {data.include.length > 0 && <Setting label="包含文件"><code className={monoClass}>{data.include.join('\n')}</code></Setting>}
          {data.exclude.length > 0 && <Setting label="排除文件"><code className={monoClass}>{data.exclude.join('\n')}</code></Setting>}
          {(data.runtime || data.distribution) && <Setting label="运行环境"><code className={monoClass}>{[data.runtime, data.distribution].filter(Boolean).join(' · ')}</code></Setting>}
        </dl>
      </div>
    </section>
  );
}

function Match({ match }: { match: SearchTraceMatch }) {
  const highlight = splitSearchPreview(match);
  const location = match.line ? (match.column ? match.line + ':' + match.column : String(match.line)) : '—';
  const hasContext = match.before.length > 0 || match.after.length > 0;
  return (
    <li className="min-w-0 border-b border-border/35 last:border-b-0">
      <div className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-2 px-3 py-1.5">
        <span className="min-w-[3.5em] whitespace-nowrap pt-px text-right font-mono text-[10px] tabular text-muted-foreground" title="行号:字节列号">{location}</span>
        <code className={monoClass + ' text-[11px] leading-relaxed'}>
          {highlight ? <>{highlight.left}<mark className="rounded bg-amber-500/25 font-semibold text-foreground">{highlight.hit}</mark>{highlight.right}</> : match.preview || '（空行）'}
        </code>
      </div>
      {hasContext && <details className="mx-3 mb-1.5 ml-8 min-w-0 text-[11px] text-muted-foreground">
        <summary className="w-fit cursor-pointer rounded-md px-1.5 py-0.5 hover:text-foreground">查看上下文</summary>
        <div className={monoClass + ' code-surface my-1 rounded-lg px-2.5 py-1.5 leading-relaxed'}>
          {match.before.map((line, i) => <div key={'before-' + i}>{line || '\u00a0'}</div>)}
          <div className="border-l-2 border-amber-500/70 bg-amber-500/10 text-foreground">{match.preview || '\u00a0'}</div>
          {match.after.map((line, i) => <div key={'after-' + i}>{line || '\u00a0'}</div>)}
        </div>
      </details>}
    </li>
  );
}

const VISIBLE_STEP = 50;

export function SearchResultCard({ data }: { data: Result }) {
  const [limit, setLimit] = useState(VISIBLE_STEP);
  const groups = useMemo(() => groupSearchMatches(data.matches), [data.matches]);
  const visibleCount = Math.min(limit, data.matches.length);
  let remaining = visibleCount;
  const rows = [];
  for (const [path, group] of groups) {
    if (!remaining) break;
    const matches = group.slice(0, remaining);
    rows.push({ path, count: group.length, matches });
    remaining -= matches.length;
  }
  return (
    <section aria-label="搜索结果" className={cardClass}>
      <header className="flex flex-wrap items-center gap-x-2 gap-y-1 border-b border-border/60 px-3 py-2 text-xs">
        <FileText size={13} aria-hidden="true" />
        <span className="font-medium">搜索结果</span>
        <span className="text-muted-foreground">{data.matches.length} 处匹配 · {groups.size} 个文件</span>
        {data.engine && <code className="rounded bg-muted/35 px-1.5 py-0.5 text-[10px] text-muted-foreground">{data.engine}</code>}
      </header>
      {(data.truncated || data.partial || data.omitted > 0) && (
        <p className="border-b border-border/50 px-3 py-2 text-[11px] text-muted-foreground">
          {[data.truncated && '搜索只返回了部分匹配。', data.partial && (data.skippedLarge ? '跳过了 ' + data.skippedLarge + ' 个过大文件。' : '部分文件未搜索。'), data.omitted > 0 && '有条目无法显示，可查看原始返回。'].filter(Boolean).join(' ')}
        </p>
      )}
      {rows.length === 0 && <p className="px-3 py-3 text-xs text-muted-foreground">{data.omitted ? '没有可显示的匹配项。' : '没有找到匹配项。'}</p>}
      {rows.map(({ path, matches, count }) => (
        <section key={path} className="min-w-0 border-b border-border/60 last:border-b-0">
          <div className="flex items-start gap-2 border-b border-border/45 bg-muted/20 px-3 py-1.5">
            <h4 className={monoClass + ' flex-1 self-center text-[11px] font-medium'}>{path}</h4>
            <span className="shrink-0 self-center tabular text-[10px] text-muted-foreground">{count} 处</span>
            <CopyButton text={path} label="复制文件路径" />
          </div>
          <ul>{matches.map((match, i) => <Match key={i} match={match} />)}</ul>
        </section>
      ))}
      {visibleCount < data.matches.length && (
        <div className="flex flex-wrap items-center gap-2 px-3 py-2 text-[11px]">
          <span className="text-muted-foreground" aria-live="polite">已显示 {visibleCount} / {data.matches.length} 处</span>
          <button type="button" className="glass-control rounded-md px-2 py-1" onClick={() => setLimit((n) => n + VISIBLE_STEP)}>显示更多匹配</button>
        </div>
      )}
    </section>
  );
}

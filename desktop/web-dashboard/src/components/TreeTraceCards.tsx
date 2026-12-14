import { useState, type ReactNode } from 'react';
import { ChevronRight, File, Folder, FolderTree } from 'lucide-react';
import CopyButton from './CopyButton';
import { bytes } from '../ui';
import type { TreeTraceNode, parseTreeArgs, parseTreeResult } from '../lib/treeTrace';

const card = 'min-w-0 rounded-xl border border-border/60 bg-card/30';
const title = 'flex flex-wrap items-center gap-x-2 gap-y-1 border-b border-border/60 px-3 py-2 text-xs';
const mono = 'min-w-0 whitespace-pre-wrap font-mono [overflow-wrap:anywhere]';

function Field({ label, children }: { label: string; children: ReactNode }) {
  return <div className="min-w-0"><dt className="text-[11px] text-muted-foreground">{label}</dt><dd className="mt-0.5">{children}</dd></div>;
}

function Path({ path }: { path: string }) {
  return <div className="code-surface flex items-start gap-2 rounded-lg px-2.5 py-1.5">
    <code className={mono + ' flex-1'}>{path}</code>
    <CopyButton text={path} label="复制目录路径" />
  </div>;
}

export function TreeArgsCard({ data }: { data: NonNullable<ReturnType<typeof parseTreeArgs>> }) {
  return <section aria-label="目录参数" className={card}>
    <h3 className={title + ' font-medium'}><FolderTree size={13} aria-hidden="true" />目录参数</h3>
    <div className="space-y-2.5 px-3 py-2.5 text-xs">
      <Path path={data.path} />
      <dl className="grid grid-cols-1 gap-x-4 gap-y-2 sm:grid-cols-2">
        <Field label="类型与格式">{data.entryType} · {data.format}</Field>
        <Field label="范围">{data.hidden ? '包含隐藏项' : '跳过隐藏项'} · {data.ignored ? '包含忽略项' : '遵循忽略规则'}</Field>
        <Field label="限制">深度 {data.depth} 层 · 最多 {data.maxEntries} 项</Field>
        <Field label="包含路径"><code className={mono}>{data.patterns.join('\n')}</code></Field>
        {data.exclude.length > 0 && <Field label="排除路径"><code className={mono}>{data.exclude.join('\n')}</code></Field>}
        {data.runtime && <Field label="运行环境"><code className={mono}>{data.runtime}</code></Field>}
      </dl>
    </div>
  </section>;
}

const row = 'flex min-w-0 items-start gap-1.5 rounded px-1 py-1 text-[11px]';
const step = 50;

function NodeLabel({ node }: { node: TreeTraceNode }) {
  const Icon = node.directory ? Folder : File;
  return <>
    <Icon size={13} aria-hidden="true" className={'mt-0.5 shrink-0 ' + (node.directory ? 'text-sky-500' : 'text-muted-foreground')} />
    <code className={mono + ' flex-1'} title={node.modified}>{node.name}</code>
    {!node.directory && node.size !== undefined && <span className="shrink-0 whitespace-nowrap pl-1 text-[10px] text-muted-foreground">{bytes(node.size)}</span>}
  </>;
}

function TreeNode({ node }: { node: TreeTraceNode }) {
  const [expanded, setExpanded] = useState(false);
  if (node.children.length === 0) return <li className={row + ' pl-5'}><NodeLabel node={node} /></li>;
  return <li>
    <details className="group/tree-node" onToggle={(event) => setExpanded(event.currentTarget.open)}>
      <summary className={row + ' cursor-pointer list-none hover:bg-muted/30 [&::-webkit-details-marker]:hidden'}>
        <ChevronRight size={13} aria-hidden="true" className={'mt-0.5 shrink-0 text-muted-foreground ' + (expanded ? 'rotate-90' : '')} />
        <NodeLabel node={node} />
      </summary>
      {expanded && <TreeNodes nodes={node.children} nested />}
    </details>
  </li>;
}

function TreeNodes({ nodes, nested = false }: { nodes: TreeTraceNode[]; nested?: boolean }) {
  const [visible, setVisible] = useState(step);
  return <ul className={nested ? 'ml-2 border-l border-border/55 pl-1' : undefined}>
    {nodes.slice(0, visible).map((node, i) => <TreeNode key={i} node={node} />)}
    {visible < nodes.length && <li className="py-1 pl-5 text-[11px]">
      <button type="button" onClick={() => setVisible((n) => n + step)} className="glass-control rounded-md px-2 py-1">
        显示更多（{visible} / {nodes.length}）
      </button>
    </li>}
  </ul>;
}

export function TreeResultCard({ data }: { data: NonNullable<ReturnType<typeof parseTreeResult>> }) {
  return <section aria-label="目录结果" className={card}>
    <header className={title}>
      <FolderTree size={13} aria-hidden="true" /><h3 className="font-medium">目录结果</h3>
      {data.count !== undefined && <span className="text-muted-foreground">{data.count} 项</span>}
      {data.depth !== undefined && <span className="text-muted-foreground">深度 {data.depth} 层</span>}
      {data.engine && <code className="rounded bg-muted/35 px-1.5 py-0.5 text-[10px] text-muted-foreground">{data.engine}</code>}
    </header>
    <div className="space-y-2 px-3 py-2 text-xs">
      {data.path && <Path path={data.path} />}
      {data.truncated && <p className="text-[11px] text-muted-foreground">已达到条目上限，仅显示部分结果。</p>}
      {(data.partial || data.skipped.length > 0) && <p className="text-[11px] text-muted-foreground">跳过了{data.skipped.length > 0 ? ' ' + data.skipped.length + ' 个' : '部分'}无法读取的路径。</p>}
      {data.skipped.length > 0 && <details className="text-[11px] text-muted-foreground">
        <summary className="cursor-pointer">查看跳过的路径</summary>
        <pre className={mono + ' mt-1'}>{data.skipped.join('\n')}</pre>
      </details>}
      {data.omitted > 0 && <p className="text-[11px] text-muted-foreground">{data.omitted} 个条目无法解析，可查看原始返回。</p>}
      {data.fallbackText !== undefined
        ? <pre className={mono + ' code-surface max-h-80 overflow-auto rounded-lg p-2'}>{data.fallbackText}</pre>
        : data.roots?.length
          ? <TreeNodes nodes={data.roots} />
          : <p className="text-muted-foreground">{data.omitted > 0 ? '没有可显示的条目。' : '没有匹配的条目。'}</p>}
    </div>
  </section>;
}

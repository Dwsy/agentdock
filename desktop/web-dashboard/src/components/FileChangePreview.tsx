import { useMemo, useState } from 'react';
import { GitCompare, FileText } from 'lucide-react';
import type { FileChange } from '../api';
import { fileDiffPreview } from '../lib/diffPreview';
import DiffViewer from './DiffViewer';
import MarkdownView from './MarkdownView';

export function isMarkdownPath(path: string) {
  return /\.(md|mdx|markdown)$/i.test(path);
}

/** 批量 diff 先按路径选中分节，再取新增行还原写入的 Markdown 正文。 */
function markdownFromDiff(diff: string, path: string, moveTo?: string) {
  const preview = fileDiffPreview(diff, { path, moveTo });
  return {
    text: preview.lines.filter((line) => line.type === 'add').map((line) => line.text).join('\n'),
    matched: preview.matched,
    hasDiff: Boolean(diff.trim()),
  };
}

export type Tab = 'diff' | 'render';

type Props = {
  change: Pick<FileChange, 'path' | 'action' | 'move_to' | 'insertions' | 'deletions' | 'diff' | 'truncated'>;
  diff?: string;
  truncated?: boolean;
  /** 首次打开时的标签；新建 Markdown 可在调用详情里默认渲染。 */
  defaultTab?: Tab;
  /** 由调用方接管标签状态时传入（文件变更页用持久化状态）。 */
  tab?: Tab;
  onTabChange?: (tab: Tab) => void;
  /** 调用详情把切换按钮放在文件行上，这里就不再重复渲染一条带。 */
  showToggle?: boolean;
  /** 正文随外层面板一起滚动，不再套一层独立滚动区。 */
  flow?: boolean;
  /** 增删统计是否显示（调用详情的文件行已经有一份）。 */
  showStats?: boolean;
  /** diff 的左右 / 统一视图，由调用方接管。 */
  mode?: 'split' | 'unified';
  onModeChange?: (mode: 'split' | 'unified') => void;
  /** 隐藏 diff 自身的工具条（切换由调用方渲染在文件行上）。 */
  hideToolbar?: boolean;
};

/** 文件变更的 Diff / Markdown 渲染切换，文件变更页与调用详情共用。 */
export default function FileChangePreview({ change, diff = change.diff ?? '', truncated = change.truncated, defaultTab = 'diff', tab: controlledTab, onTabChange, showToggle = true, flow = false, showStats = true, mode, onModeChange, hideToolbar = false }: Props) {
  const [localTab, setLocalTab] = useState<Tab>(defaultTab);
  const tab = controlledTab ?? localTab;
  const setTab = (value: Tab) => {
    if (onTabChange) onTabChange(value);
    else setLocalTab(value);
  };
  const markdown = isMarkdownPath(change.path);
  const md = useMemo(
    () => markdownFromDiff(diff, change.path, change.move_to),
    [diff, change.path, change.move_to],
  );
  const activeTab = markdown ? tab : 'diff';
  const markdownHint = !md.hasDiff
    ? '暂无此文件的 diff 预览，无法还原 Markdown 正文'
    : !md.matched
      ? '未能从 diff 预览中定位该文件的分节，无法还原 Markdown 正文'
      : md.text.trim()
        ? ''
        : '该文件的 diff 分节中没有新增行，无法还原 Markdown 正文';

  return (
    <div>
      {markdown && showToggle && (
        <div className="mb-2 flex flex-wrap gap-1">
          <button onClick={() => setTab('diff')} className={`glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs ${activeTab === 'diff' ? 'text-foreground' : 'text-muted-foreground'}`}>
            <GitCompare size={12} /> Diff
          </button>
          <button onClick={() => setTab('render')} className={`glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs ${activeTab === 'render' ? 'text-foreground' : 'text-muted-foreground'}`}>
            <FileText size={12} /> Markdown 渲染
          </button>
        </div>
      )}

      {activeTab === 'diff' ? (
        <DiffViewer
          diff={diff}
          filePath={change.path}
          moveTo={change.move_to}
          insertions={change.insertions}
          deletions={change.deletions}
          truncated={truncated}
          flow={flow}
          showStats={showStats}
          mode={mode}
          onModeChange={onModeChange}
          hideToolbar={hideToolbar}
        />
      ) : markdownHint ? (
        <div className="rounded-lg border border-border/60 bg-muted/20 px-4 py-8 text-center text-xs text-muted-foreground">{markdownHint}</div>
      ) : (
        <div className={flow
          ? 'rounded-lg border border-border/60 bg-muted/20 p-4'
          : 'scrollbar-thin max-h-[520px] overflow-auto rounded-lg border border-border/60 bg-muted/20 p-4'}>
          <MarkdownView content={md.text} />
        </div>
      )}
    </div>
  );
}

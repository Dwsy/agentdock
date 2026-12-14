import { useEffect, useId, useMemo, useState } from 'react';
import { FileJson, FileText, Code2, RefreshCw, AlertCircle, FilePenLine, Info, ChevronDown, ListChecks, ArrowUpRight, ListFilter, GitCompare, Columns2, Rows3 } from 'lucide-react';
import { api, type TraceRecord } from '../api';
import { ms, shortPath } from '../ui';
import { usePersistedState } from '../lib/usePersistedState';
import { traceDisplayLabels, traceDisplayOutcome, traceOutcome } from '../lib/traceOutcome';
import { bashTraceRawResult, hasTruncatedPayload, hasTruncatedPreview, isTraceTextTruncated, loadTraceDetail, parseTraceResult, traceChangeDiff, traceFileDiff } from '../lib/traceDetail';
import { CodeSource } from './CodeSource';
import CommandBlock from './CommandBlock';
import MarkdownView from './MarkdownView';
import FileChangePreview, { isMarkdownPath, type Tab as FileTab } from './FileChangePreview';
import CopyButton from './CopyButton';
import { SearchArgsCard, SearchResultCard } from './SearchTraceCards';
import { parseSearchArgs, parseSearchResult, searchErrorText } from '../lib/searchTrace';
import { TreeArgsCard, TreeResultCard } from './TreeTraceCards';
import { parseTreeArgs, parseTreeResult, treeErrorText } from '../lib/treeTrace';
import { ReadFileCard, ViewImageCard, type ReadFileResult, type ViewImageResult } from './TraceResultCards';

const sourceClass = 'code-surface scrollbar-thin overflow-auto whitespace-pre-wrap break-all font-mono text-[11px] leading-relaxed';

function formatResult(text: string): string {
  try { return JSON.stringify(JSON.parse(text), null, 2); } catch { return text; }
}

// task_manage / task_create 的结果几乎都是任务状态回显，区分度全在入参。
// 把入参按字段拆开显示（动作、摘要、完成步骤…），比一行 JSON 好读得多。
const TASK_ARG_LABELS: Record<string, string> = {
  action: '动作',
  summary: '摘要',
  completed_step_ids: '完成步骤',
  current_step_id: '当前步骤',
  step_id: '步骤',
  status: '状态',
  title: '标题',
  goal: '目标',
  task_id: '任务 ID',
  parent_id: '父任务',
  project: '项目',
  query: '搜索关键词',
  path: '路径过滤',
  limit: '上限',
  verified: '已验证',
  risks: '风险',
  completion_conditions: '完成条件',
  steps: '步骤',
  template_id: '模板',
  source_template_ids: '来源模板',
};

function formatArgValue(key: string, value: unknown): string {
  if (Array.isArray(value)) {
    if (key === 'steps') {
      return value.map((step) => {
        if (step && typeof step === 'object') {
          const s = step as { id?: unknown; title?: unknown };
          const id = typeof s.id === 'string' ? s.id : '';
          const title = typeof s.title === 'string' ? s.title : '';
          return [id, title].filter(Boolean).join(' ');
        }
        return String(step);
      }).filter(Boolean).join('；');
    }
    return value.map((item) => (typeof item === 'string' ? item : JSON.stringify(item))).join('、');
  }
  if (value && typeof value === 'object') return JSON.stringify(value);
  return String(value);
}

/** 任务类入参的结构化展示：解析失败（预览被截断）时退回原始 JSON 文本。 */
function TaskArgsView({ text }: { text: string }) {
  const parsed = parseTraceResult<Record<string, unknown>>(text);
  if (!parsed) {
    return <CodeSource text={formatResult(text)} language="json" className={`${sourceClass} mt-2 max-h-64 rounded-lg bg-muted/30 py-2.5 ps-2.5 pe-10`} />;
  }
  const rows = Object.entries(parsed).filter(([, value]) => value !== undefined && value !== null && value !== '');
  return (
    <div className="mt-2 space-y-1 rounded-lg bg-muted/30 py-2.5 ps-2.5 pe-10">
      {rows.map(([key, value]) => (
        <div key={key} className="flex items-baseline gap-2 text-[11px]">
          <span className="w-20 shrink-0 text-muted-foreground">{TASK_ARG_LABELS[key] ?? key}</span>
          <span className="min-w-0 flex-1 break-all text-foreground/90">{formatArgValue(key, value)}</span>
        </div>
      ))}
    </div>
  );
}

function extractMarkdown(s?: string): string | null {
  if (!s) return null;
  try {
    const obj = JSON.parse(s);
    const content = obj?.content;
    if (typeof content === 'string' && (content.includes('\n#') || content.includes('---\n') || content.includes('\n- '))) return content;
  } catch { /* not json */ }
  return null;
}

export default function TraceDetail({
  record,
  taskTitle,
  onOpenTask,
  onFilterTask,
  taskFilterActive,
}: {
  record: TraceRecord;
  taskTitle?: string;
  onOpenTask?: (taskId: string) => void;
  onFilterTask?: (taskId: string) => void;
  taskFilterActive?: boolean;
}) {
  return <TraceDetailBody key={record.id} record={record} taskTitle={taskTitle} onOpenTask={onOpenTask} onFilterTask={onFilterTask} taskFilterActive={taskFilterActive} />;
}

/** 单条调用详情：优先用详情接口拉全文，失败则退回列表记录。 */
function TraceDetailBody({
  record,
  taskTitle,
  onOpenTask,
  onFilterTask,
  taskFilterActive,
}: {
  record: TraceRecord;
  taskTitle?: string;
  onOpenTask?: (taskId: string) => void;
  onFilterTask?: (taskId: string) => void;
  taskFilterActive?: boolean;
}) {
  const [request, setRequest] = useState<Awaited<ReturnType<typeof loadTraceDetail>> | 'failed'>();
  const [view, setView] = usePersistedState<'auto' | 'source'>('trace-detail-view', 'auto');
  const [openFile, setOpenFile] = useState<number>(0);
  // 每个文件的 diff / Markdown 视图由文件行上的切换按钮控制，不再单独占一条带。
  const [fileTabs, setFileTabs] = useState<Record<number, FileTab>>({});
  // diff 的左右 / 统一视图同样提到文件行上，和 diff 模式共用一份持久化偏好。
  const [diffMode, setDiffMode] = usePersistedState<'split' | 'unified'>('diff-mode', 'split');
  const [showRawResult, setShowRawResult] = useState(false);
  const argumentsId = useId();
  const rawResultId = useId();
  const [openArguments, setOpenArguments] = useState<boolean>();
  const [openRawResult, setOpenRawResult] = useState(false);
  const { id, tool } = record;
  const wantFull = tool === 'read_file' || hasTruncatedPreview(record);

  useEffect(() => {
    const controller = new AbortController();
    loadTraceDetail(id, wantFull, api.traceDetail, controller.signal)
      .then((response) => { if (!controller.signal.aborted) setRequest(response); })
      .catch(() => { if (!controller.signal.aborted) setRequest('failed'); });
    return () => controller.abort();
  }, [id, wantFull]);

  const loading = request === undefined;
  const detail = request === 'failed' ? undefined : request?.detail;
  const r = detail?.record ?? record;
  const full = detail?.full;
  const cmd = r.command || full?.command ? { ...r.command, ...full?.command } : undefined;
  const argumentsText = full?.arguments ?? r.arguments;
  const resultText = full?.result ?? r.result;
  const bashRaw = useMemo(() => openRawResult && !loading && r.tool === 'bash' ? bashTraceRawResult(r, full) : null,
    [openRawResult, loading, r, full]);
  const rawResultText = bashRaw?.text ?? resultText;
  const mdFromResult = extractMarkdown(resultText) || extractMarkdown(r.result);
  // 兼容详情接口缺少 file_changes 的旧 Core。
  const fileChanges = r.file_changes ?? record.file_changes;
  const fileDiff = useMemo(() => {
    if (detail && fileChanges?.some((change) => change.truncated || !change.diff)) return traceFileDiff(detail);
  }, [detail, fileChanges]);
  const truncatedPreview = hasTruncatedPayload(r) || hasTruncatedPayload(record);
  let notice: string | undefined;
  if (request === 'failed') {
    notice = '调用详情读取失败，显示列表中可用的信息。';
  } else if (request?.fullFailed) {
    notice = '全文读取失败，显示已取得的预览。';
  } else if (isTraceTextTruncated(argumentsText)) {
    notice = full?.arguments !== undefined ? '原始参数达到全文上限，已截断。' : '原始参数预览已截断，未取得全文。';
  } else if (full?.full_truncated) {
    notice = '部分调用正文达到全文上限，已截断。';
  } else if (detail && truncatedPreview && !full) {
    notice = '部分调用正文预览已截断，未取得全文。';
  } else if (detail?.full_available && !full) {
    notice = '未取得全文，显示已取得的预览。';
  }
  // 上游客户端头（Nexus 转发）与本地连接头无关，单独展示来源信息。
  const upstreamHeaders = Object.entries(r.upstream_headers ?? record.upstream_headers ?? {});
  // 已知工具的专用卡片：read_file 渲染带行号的正文，view_image 走图片 sidecar。
  // 解析失败（预览被截断成非法 JSON）时退回通用渲染，不展示半个对象。
  const readFileResult = r.tool === 'read_file' ? parseTraceResult<ReadFileResult>(resultText) : null;
  const viewImageResult = r.tool === 'view_image' ? parseTraceResult<ViewImageResult>(resultText) : null;
  const isSearch = r.tool === 'search_text';
  const searchArgs = useMemo(() => isSearch ? parseSearchArgs(argumentsText) : null, [isSearch, argumentsText]);
  const searchResult = useMemo(() => isSearch ? parseSearchResult(resultText) : null, [isSearch, resultText]);
  const isTree = r.tool === 'tree_dir';
  const treeArgs = useMemo(() => isTree ? parseTreeArgs(argumentsText) : null, [isTree, argumentsText]);
  const treeResult = useMemo(() => isTree ? parseTreeResult(resultText) : null, [isTree, resultText]);
  const hasTypedCard = Boolean(readFileResult || viewImageResult);
  const outcome = traceOutcome(r);
  const displayOutcome = traceDisplayOutcome({ success: r.success, command: cmd });
  const outcomeLabel = traceDisplayLabels[displayOutcome];
  const outcomeTone = displayOutcome === 'error' ? 'text-red-500'
    : displayOutcome === 'warning' || displayOutcome === 'running' ? 'text-amber-600 dark:text-amber-400' : 'text-emerald-500';
  const hasCommandOutput = cmd?.command || cmd?.stdout || cmd?.stderr || cmd?.summary;
  const hasPrimaryContent = Boolean(fileChanges?.length || hasCommandOutput || resultText);
  // task_manage 的结果只是任务状态回显，入参才是要看的：这类调用默认展开入参，
  // 与有文件变更/命令输出时默认收起的逻辑相反。
  const isTaskTool = r.tool === 'task_manage' || r.tool === 'task_create';
  const argumentsOpen = openArguments ?? (!loading && (isTaskTool || (!isSearch && !isTree && !hasPrimaryContent)));
  const setFileTab = (index: number, tab: FileTab) => setFileTabs((prev) => ({ ...prev, [index]: tab }));
  const totalInsertions = (fileChanges ?? []).reduce((sum, fc) => sum + (fc.insertions ?? 0), 0);
  const totalDeletions = (fileChanges ?? []).reduce((sum, fc) => sum + (fc.deletions ?? 0), 0);

  return (
    // 限宽居中：详情面板在宽屏下不再把内容甩在最左边，diff / Markdown 也不会拉成超长行。
    <div className="animate-fade-in mx-auto w-full max-w-[1120px] space-y-3">
      {/* 摘要：工具、结果、意图、任务收在一张卡里，不再一条信息占一条全宽带。 */}
      <div className="rounded-xl border border-border/60 bg-card/30 px-3 py-2.5">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 text-[11px] text-muted-foreground">
          <span className="truncate font-mono text-xs font-medium text-foreground" title={r.tool}>{r.tool}</span>
          <span className={`shrink-0 font-medium ${outcomeTone}`} title={displayOutcome === 'warning' ? '已有部分输出，但命令最终失败' : undefined}>{outcomeLabel}</span>
          <span className="shrink-0 font-mono">#{r.id}</span>
          {loading && <span role="status" title="正在读取调用详情"><RefreshCw size={12} aria-hidden="true" className="animate-spin" /><span className="sr-only">正在读取调用详情</span></span>}
          <div className="flex shrink-0 items-center gap-1">
            <button type="button" aria-expanded={argumentsOpen} aria-controls={argumentsId} onClick={() => setOpenArguments(!argumentsOpen)}
              className={`glass-control flex shrink-0 items-center gap-1 rounded-md px-2 py-1 hover:text-foreground ${argumentsOpen ? 'text-foreground' : ''}`}>
              <Code2 size={12} aria-hidden="true" /> 原始参数
              <ChevronDown size={11} aria-hidden="true" className={argumentsOpen ? 'rotate-180' : ''} />
            </button>
            <button type="button" aria-expanded={openRawResult} aria-controls={rawResultId} onClick={() => setOpenRawResult((v) => !v)}
              className={`glass-control flex shrink-0 items-center gap-1 rounded-md px-2 py-1 hover:text-foreground ${openRawResult ? 'text-foreground' : ''}`}>
              <FileJson size={12} aria-hidden="true" /> 原始返回
              <ChevronDown size={11} aria-hidden="true" className={openRawResult ? 'rotate-180' : ''} />
            </button>
          </div>
        </div>
        {r.intent && (
          <p className="mt-2 text-[11px] leading-relaxed text-foreground/85">
            {r.intent}
          </p>
        )}
        {r.task_id && (
          <div className="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-muted-foreground">
            <ListChecks size={12} aria-hidden="true" className="shrink-0 text-sky-500" />
            <span className="shrink-0">关联任务</span>
            {taskTitle && <span className="min-w-0 max-w-72 truncate font-medium text-foreground" title={taskTitle}>{taskTitle}</span>}
            <span className="shrink-0 font-mono text-[10px] opacity-70">{r.task_id}</span>
            <CopyButton text={r.task_id} label="复制任务 ID" className="glass-control inline-flex items-center rounded px-1.5 py-0.5 text-[10px] text-muted-foreground hover:text-foreground" />
            {onFilterTask && (
              <button
                type="button"
                onClick={() => onFilterTask(r.task_id!)}
                className={`glass-control inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] ${taskFilterActive ? 'glass-chosen text-foreground' : 'text-muted-foreground hover:text-foreground'}`}
              >
                <ListFilter size={10} aria-hidden="true" /> {taskFilterActive ? '取消任务筛选' : '筛选此任务'}
              </button>
            )}
            {onOpenTask && (
              <button
                type="button"
                onClick={() => onOpenTask(r.task_id!)}
                className="glass-control inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] text-foreground hover:bg-card/70"
              >
                查看任务 <ArrowUpRight size={10} />
              </button>
            )}
          </div>
        )}
        {r.error_code && <p className={`mt-2 flex items-center gap-1 break-all text-[11px] ${displayOutcome === 'warning' ? outcomeTone : 'text-red-500'}`}><AlertCircle size={12} aria-hidden="true" className="shrink-0" /> <span>{r.error_code} {r.error_category && `(${r.error_category})`}</span></p>}
        {notice && <p role="status" className="mt-2 text-[11px] text-muted-foreground">{notice}</p>}
        <div id={argumentsId} hidden={!argumentsOpen} className="relative">
          {argumentsOpen && (argumentsText ? (
            <>
              {isTaskTool
                ? <TaskArgsView text={argumentsText} />
                : <CodeSource text={formatResult(argumentsText)} language="json" className={`${sourceClass} mt-2 max-h-64 rounded-lg bg-muted/30 py-2.5 ps-2.5 pe-10`} />}
              <CopyButton text={argumentsText} label="复制原始参数" className="glass-control absolute right-2 top-2 inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] text-muted-foreground hover:text-foreground" />
            </>
          ) : <p className="mt-2 text-[11px] text-muted-foreground">{loading ? '正在读取原始参数…' : request === 'failed' ? '未能读取原始参数。' : '此调用未返回原始参数。'}</p>)}
        </div>
        <div id={rawResultId} hidden={!openRawResult} className="relative">
          {openRawResult && (rawResultText ? (
            <>
              {bashRaw?.recovered && <p className="mt-2 text-[11px] text-muted-foreground">原始字段未完整保存；以下 JSON 从已保存的命令结果还原。</p>}
              {bashRaw?.truncated && <p className="mt-2 text-[11px] text-muted-foreground">输出已截断；JSON 仅包含追踪保留的正文。</p>}
              <CodeSource text={bashRaw?.text ?? formatResult(rawResultText)} language="json" className={`${sourceClass} mt-2 max-h-64 rounded-lg bg-muted/30 py-2.5 ps-2.5 pe-10`} />
              <CopyButton text={rawResultText} label="复制原始返回" className="glass-control absolute right-2 top-2 inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] text-muted-foreground hover:text-foreground" />
            </>
          ) : <p className="mt-2 text-[11px] text-muted-foreground">{loading ? '正在读取原始返回…' : request === 'failed' ? '未能读取原始返回。' : '此调用未返回结果正文。'}</p>)}
        </div>
      </div>

      {isSearch && searchArgs && <SearchArgsCard data={searchArgs} />}
      {isSearch && !searchArgs && !loading && (
        <p className="px-1 text-[11px] text-muted-foreground">未能渲染搜索参数，可查看原始参数。</p>
      )}

      {isSearch ? (
        searchResult ? <SearchResultCard data={searchResult} /> : !loading && (
          <section aria-label="搜索结果" className="rounded-xl border border-border/60 bg-card/30 px-3 py-2.5 text-xs">
            <h3 className="font-medium">搜索结果</h3>
            <p className="mt-1 break-words text-muted-foreground">
              {outcome === 'error' ? searchErrorText(resultText) ?? '搜索失败，可查看原始返回。' :
                outcome === 'running' ? '搜索仍在运行。' : '未能渲染搜索结果，可查看原始返回。'}
            </p>
          </section>
        )
      ) : isTree ? (
        <>
          {treeArgs && <TreeArgsCard data={treeArgs} />}
          {!treeArgs && !loading && <p className="px-1 text-[11px] text-muted-foreground">未能渲染目录参数，可查看原始参数。</p>}
          {treeResult ? <TreeResultCard data={treeResult} /> : !loading && (
            <section aria-label="目录结果" className="rounded-xl border border-border/60 bg-card/30 px-3 py-2.5 text-xs">
              <h3 className="font-medium">目录结果</h3>
              <p className="mt-1 break-words text-muted-foreground">
                {outcome === 'error' ? treeErrorText(resultText) ?? '读取目录失败，可查看原始返回。' :
                  outcome === 'running' ? '仍在读取目录。' : '未能渲染目录结果，可查看原始返回。'}
              </p>
            </section>
          )}
        </>
      ) : fileChanges?.length ? (
        // file_edit / file_write：直接渲染结构化 diff，不做 JSON 平铺。
        // 标题、文件行、视图切换收在一张卡里，正文不再另起一条带。
        <div className="overflow-hidden rounded-xl border border-border/60 bg-card/30">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 border-b border-border/60 px-3 py-2">
            <FilePenLine size={13} aria-hidden="true" className="shrink-0 text-muted-foreground" />
            <span className="text-[11px] font-medium text-muted-foreground">文件变更</span>
            <span className="rounded bg-muted/30 px-1.5 py-0.5 text-[10px] tabular text-muted-foreground">{fileChanges.length}</span>
            {(totalInsertions > 0 || totalDeletions > 0) && (
              <span className="flex shrink-0 gap-1.5 tabular text-[11px]" title="本次调用的增删行数合计">
                <span className="text-emerald-500">+{totalInsertions}</span>
                <span className="text-red-500">−{totalDeletions}</span>
              </span>
            )}
          </div>
          {fileChanges.map((fc, i) => {
            const diff = traceChangeDiff(fc, fileDiff);
            const markdown = isMarkdownPath(fc.path);
            const tab = fileTabs[i] ?? (fc.action === 'create' ? 'render' : 'diff');
            return (
              <div key={i} className="border-b border-border/40 last:border-b-0">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 px-3 py-2">
                  <button type="button" onClick={() => setOpenFile(openFile === i ? -1 : i)} aria-expanded={openFile === i}
                    aria-label={openFile === i ? '收起 diff' : '展开 diff'}
                    className="flex min-w-0 items-center gap-1.5 text-left focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring">
                    <span className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] ${fc.action === 'create' ? 'bg-sky-500/10 text-sky-500' : 'bg-violet-500/10 text-violet-500'}`}>{fc.action}</span>
                    <span className="min-w-0 max-w-[22rem] truncate font-mono text-[11px] text-foreground/90" title={fc.path}>{shortPath(fc.path)}</span>
                    <ChevronDown size={13} aria-hidden="true" className={`shrink-0 text-muted-foreground transition-transform ${openFile === i ? 'rotate-180' : ''}`} />
                  </button>
                  {(fc.insertions != null || fc.deletions != null) && (
                    <span className="flex shrink-0 gap-1.5 tabular text-[11px]" title="记录的增删行数">
                      <span className="text-emerald-500">+{fc.insertions ?? 0}</span>
                      <span className="text-red-500">−{fc.deletions ?? 0}</span>
                    </span>
                  )}
                  {markdown && (
                    <div className="flex shrink-0 items-center gap-1">
                      <button type="button" onClick={() => setFileTab(i, 'diff')} aria-pressed={tab === 'diff'}
                        className={`glass-control flex items-center gap-1 rounded-md px-2 py-0.5 text-[10px] ${tab === 'diff' ? 'text-foreground' : 'text-muted-foreground'}`}>
                        <GitCompare size={11} aria-hidden="true" /> Diff
                      </button>
                      <button type="button" onClick={() => setFileTab(i, 'render')} aria-pressed={tab === 'render'}
                        className={`glass-control flex items-center gap-1 rounded-md px-2 py-0.5 text-[10px] ${tab === 'render' ? 'text-foreground' : 'text-muted-foreground'}`}>
                        <FileText size={11} aria-hidden="true" /> Markdown 渲染
                      </button>
                    </div>
                  )}
                  {tab === 'diff' && (
                    <div className="flex shrink-0 items-center gap-1">
                      <button type="button" onClick={() => setDiffMode('split')} aria-pressed={diffMode === 'split'}
                        className={`glass-control flex items-center gap-1 rounded-md px-2 py-0.5 text-[10px] ${diffMode === 'split' ? 'text-foreground' : 'text-muted-foreground'}`} title="左右对比">
                        <Columns2 size={11} aria-hidden="true" /> 左右
                      </button>
                      <button type="button" onClick={() => setDiffMode('unified')} aria-pressed={diffMode === 'unified'}
                        className={`glass-control flex items-center gap-1 rounded-md px-2 py-0.5 text-[10px] ${diffMode === 'unified' ? 'text-foreground' : 'text-muted-foreground'}`} title="统一视图">
                        <Rows3 size={11} aria-hidden="true" /> 统一
                      </button>
                    </div>
                  )}
                  {tab === 'diff' && diff.text && (
                    <CopyButton text={diff.text} label={diff.truncated ? '复制 diff 片段' : '复制 diff'} showLabel className="glass-control inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-2 py-0.5 text-[10px] text-muted-foreground hover:text-foreground" />
                  )}
                  <CopyButton text={fc.path} label="复制路径" title={`复制路径 · ${fc.path}`} className="glass-control inline-flex shrink-0 rounded-md p-1.5 text-muted-foreground hover:text-foreground" />
                </div>
                {openFile === i && (
                  <div className="px-3 pb-3">
                    {loading ? (
                      <p role="status" className="text-xs text-muted-foreground">{fc.truncated ? '正在读取完整 diff…' : '正在读取 diff…'}</p>
                    ) : (
                      <FileChangePreview
                        change={fc}
                        diff={diff.text}
                        truncated={diff.truncated}
                        tab={tab}
                        onTabChange={(next) => setFileTab(i, next)}
                        showToggle={false}
                        showStats={diff.truncated}
                        mode={diffMode}
                        onModeChange={setDiffMode}
                        hideToolbar
                        flow
                      />
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      ) : cmd && (hasCommandOutput || !resultText) ? (
        <CommandBlock record={{ ...r, command: cmd }} />
      ) : (
        <>
          {readFileResult && <ReadFileCard data={readFileResult} />}
          {viewImageResult && <ViewImageCard traceId={r.id} data={viewImageResult} preview={r.image_preview} />}
          {hasTypedCard && resultText && (
            <details onToggle={(event) => setShowRawResult(event.currentTarget.open)} className="rounded-lg border border-border/60 bg-muted/20 px-2.5 py-1.5">
              <summary className="cursor-pointer text-[11px] text-muted-foreground">原始结果 JSON</summary>
              {showRawResult && <CodeSource text={formatResult(resultText)} language="json" className={`${sourceClass} mt-1.5 max-h-64`} />}
            </details>
          )}
          {resultText && !hasTypedCard && (
            <div>
              <div className="mb-1 flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="flex items-center gap-1 text-[11px] font-medium text-muted-foreground"><FileJson size={12} /> 结果</span>
                {mdFromResult && (
                  <div className="flex gap-1">
                    <button onClick={() => setView('auto')} className={`glass-control rounded px-1.5 py-0.5 text-[10px] ${view === 'auto' ? 'text-foreground' : 'text-muted-foreground'}`}><FileText size={10} className="mr-0.5 inline" />渲染</button>
                    <button onClick={() => setView('source')} className={`glass-control rounded px-1.5 py-0.5 text-[10px] ${view === 'source' ? 'text-foreground' : 'text-muted-foreground'}`}><Code2 size={10} className="mr-0.5 inline" />源码</button>
                  </div>
                )}
              </div>
              {mdFromResult && view === 'auto' ? (
                <div className="trace-result rounded-lg border border-border/60 bg-muted/20 p-3"><MarkdownView content={mdFromResult} /></div>
              ) : (
                <CodeSource text={formatResult(resultText)} language="json" className={`${sourceClass} trace-result rounded-lg bg-muted/30 p-2.5`} />
              )}
            </div>
          )}
        </>
      )}

      <details className="text-[11px] text-muted-foreground">
        <summary className="w-fit cursor-pointer rounded-md px-1 py-1 hover:text-foreground">
          <Info size={11} aria-hidden="true" className="mr-1 inline" />调用信息
        </summary>
        <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 px-1">
          {r.source && <span>来源 {r.source}</span>}
          <span>开始时间 <time dateTime={r.started_at}>{new Date(r.started_at).toLocaleString('zh-CN')}</time></span>
          <span>调用耗时 {ms(r.duration_ms)}</span>
        </div>
        {upstreamHeaders.length > 0 && (
          <div className="mt-1 flex flex-wrap items-center gap-1.5 px-1">
            <span>上游请求头</span>
            {upstreamHeaders.map(([name, value]) => (
              <span key={name} className="min-w-0 break-all rounded bg-muted/20 px-1.5 py-0.5 font-mono" title={`${name}: ${value}`}>
                {name}=<span className="text-foreground">{value}</span>
              </span>
            ))}
          </div>
        )}
      </details>
    </div>
  );
}

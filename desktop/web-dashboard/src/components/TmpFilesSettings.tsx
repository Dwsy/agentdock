import { useCallback, useEffect, useRef, useState } from 'react';
import { AlertTriangle, CheckCircle2, Eye, FolderOpen, RefreshCw, Trash2 } from 'lucide-react';
import { api, type TmpFilePreview, type TmpFiles } from '../api';
import { Panel, bytes, relTime } from '../ui';
import CopyButton from './CopyButton';

type Feedback = { type: 'ok' | 'err'; text: string } | null;

/**
 * tmp 文件柜（Config 页「临时文件」区块）：列出 ~/.agentdock/tmp 直下普通文件，
 * 支持文本预览、逐个删除与「删除已过期命令外挂」批量清理。
 * 预览内容只渲染为纯文本（<pre>），不进会自动执行的上下文；删除走本页
 * 两步确认（沿用 Published 的行内确认做法），批量清理同样二次确认。
 */
export default function TmpFilesSettings() {
  const [data, setData] = useState<TmpFiles | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<Feedback>(null);
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null);
  const [confirmCleanup, setConfirmCleanup] = useState(false);
  const [preview, setPreview] = useState<TmpFilePreview | null>(null);
  const [previewLoading, setPreviewLoading] = useState<string | null>(null);
  const previewAbort = useRef<AbortController | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setData(await api.tmpFiles());
    } catch (e: any) {
      setFeedback({ type: 'err', text: `加载临时文件失败：${e?.message || e}` });
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => () => previewAbort.current?.abort(), []);

  const openPreview = async (name: string) => {
    if (preview?.name === name) { setPreview(null); return; }
    previewAbort.current?.abort();
    const ctrl = new AbortController();
    previewAbort.current = ctrl;
    setPreviewLoading(name);
    setFeedback(null);
    try {
      const next = await api.tmpFilePreview(name, ctrl.signal);
      if (!ctrl.signal.aborted) setPreview(next);
    } catch (e: any) {
      if (!ctrl.signal.aborted) {
        const msg = e?.message || String(e);
        setFeedback({ type: 'err', text: msg.includes('二进制') ? `「${name}」是二进制文件，不支持预览。` : `预览失败：${msg}` });
      }
    } finally {
      if (!ctrl.signal.aborted) setPreviewLoading(null);
    }
  };

  const remove = async (name: string) => {
    setBusy(name);
    setFeedback(null);
    try {
      const r = await api.tmpFileDelete(name);
      setConfirmDelete(null);
      if (preview?.name === name) setPreview(null);
      setFeedback({ type: 'ok', text: `已删除「${r.name}」，释放 ${bytes(r.freed_bytes)}。` });
      await load();
    } catch (e: any) {
      setFeedback({ type: 'err', text: `删除失败：${e?.message || e}` });
    } finally {
      setBusy(null);
    }
  };

  const cleanup = async () => {
    setBusy('cleanup');
    setFeedback(null);
    try {
      const r = await api.tmpFileCleanupExpired();
      setConfirmCleanup(false);
      setFeedback({
        type: 'ok',
        text: r.deleted > 0
          ? `已删除 ${r.deleted} 个过期命令外挂，释放 ${bytes(r.freed_bytes)}（保留期 ${r.retention_days} 天）。`
          : (r.hint ? `${r.hint}，没有删除任何文件。` : '没有已过期的命令外挂，临时目录已是干净状态。'),
      });
      await load();
    } catch (e: any) {
      setFeedback({ type: 'err', text: `清理失败：${e?.message || e}` });
    } finally {
      setBusy(null);
    }
  };

  const files = data?.files ?? [];

  return (
    <Panel className="p-4 sm:p-5">
      <section aria-labelledby="tmp-files-title">
        <div className="mb-1 flex flex-wrap items-center gap-2">
          <FolderOpen size={16} className="shrink-0 text-muted-foreground" aria-hidden="true" />
          <h2 id="tmp-files-title" className="text-base font-semibold">临时文件</h2>
          {data && (
            <span className="text-xs text-muted-foreground">
              共 {data.total_count} 个 · {bytes(data.total_bytes)}
              {data.truncated ? ' · 文件较多，仅显示最大的 500 个' : ''}
            </span>
          )}
          <div className="ml-auto flex shrink-0 flex-wrap gap-1.5">
            <button type="button" onClick={() => void load()} disabled={loading}
              className="glass-control inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs text-muted-foreground hover:text-foreground disabled:opacity-40">
              <RefreshCw size={12} className={loading ? 'animate-spin' : ''} aria-hidden="true" /> 刷新
            </button>
            {confirmCleanup ? (
              <>
                <span className="self-center text-[11px] text-red-500">只删已过期的命令外挂：</span>
                <button type="button" onClick={() => void cleanup()} disabled={busy !== null}
                  className="rounded-md bg-red-500 px-2.5 py-1 text-xs font-medium text-white disabled:opacity-40">
                  {busy === 'cleanup' ? '清理中…' : '确认清理'}
                </button>
                <button type="button" onClick={() => setConfirmCleanup(false)} disabled={busy !== null}
                  className="glass-control rounded-md px-2.5 py-1 text-xs text-muted-foreground">取消</button>
              </>
            ) : (
              <button type="button" onClick={() => { setConfirmCleanup(true); setFeedback(null); }}
                className="glass-control inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs text-amber-500 hover:bg-amber-500/10">
                <Trash2 size={12} aria-hidden="true" /> 删除已过期外挂
              </button>
            )}
          </div>
        </div>
        <p className="mb-3 text-xs leading-relaxed text-muted-foreground">
          命令输出截断时写在 <code className="rounded bg-muted/40 px-1 font-mono text-[11px]">~/.agentdock/tmp</code> 的完整输出在这里管理。
          自动清理只删已过期的命令外挂（<code className="rounded bg-muted/40 px-1 font-mono text-[11px]">command-output-*.txt</code>，按「命令溢出文件保留天数」）；
          其它文件请逐个删除。预览只看文本（上限 64 KiB），二进制文件不支持预览。
        </p>

        {feedback && (
          <div className={`mb-3 flex items-center gap-2 rounded-lg px-3 py-2 text-xs ${feedback.type === 'ok' ? 'bg-emerald-500/10 text-emerald-500' : 'bg-red-500/10 text-red-500'}`}>
            {feedback.type === 'ok' ? <CheckCircle2 size={13} className="shrink-0" /> : <AlertTriangle size={13} className="shrink-0" />}
            <span className="min-w-0">{feedback.text}</span>
          </div>
        )}

        {loading && !data ? (
          <div className="flex items-center gap-2 py-6 text-sm text-muted-foreground">
            <RefreshCw size={15} className="animate-spin" /> 正在加载临时文件…
          </div>
        ) : files.length === 0 ? (
          <p className="py-6 text-center text-sm text-muted-foreground">暂无临时文件</p>
        ) : (
          <ul className="divide-y divide-border/50">
            {files.map((file) => (
              <li key={file.name} className="min-w-0 py-2.5">
                <div className="flex min-w-0 items-center gap-2">
                  <CopyButton text={file.name} label={`复制文件名 ${file.name}`} title={`点击复制文件名 · ${file.name}`}
                    className="inline-flex min-w-0 max-w-full items-center gap-1.5 rounded text-left hover:text-primary focus-visible:outline focus-visible:outline-2 focus-visible:outline-ring">
                    <span className="min-w-0 truncate font-mono text-xs">{file.name}</span>
                  </CopyButton>
                  <span className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium ${file.kind === 'command-output' ? 'bg-sky-500/15 text-sky-600 dark:text-sky-400' : 'bg-muted text-muted-foreground'}`}>
                    {file.kind === 'command-output' ? '命令外挂' : '其它'}
                  </span>
                  <span className="shrink-0 text-[11px] tabular text-muted-foreground">{bytes(file.size)}</span>
                  <span className="shrink-0 text-[11px] text-muted-foreground/75" title={new Date(file.mod_time).toLocaleString('zh-CN')}>{relTime(file.mod_time)}</span>
                  <div className="ml-auto flex shrink-0 items-center gap-1.5">
                    <button type="button" onClick={() => void openPreview(file.name)} disabled={previewLoading !== null}
                      aria-expanded={preview?.name === file.name}
                      className="glass-control inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] text-muted-foreground hover:text-foreground disabled:opacity-40">
                      <Eye size={12} aria-hidden="true" /> {previewLoading === file.name ? '加载中…' : preview?.name === file.name ? '收起' : '预览'}
                    </button>
                    {confirmDelete === file.name ? (
                      <>
                        <span className="text-[11px] text-red-500">删除后不可恢复：</span>
                        <button type="button" onClick={() => void remove(file.name)} disabled={busy !== null}
                          className="rounded-md bg-red-500 px-2.5 py-1 text-[11px] font-medium text-white disabled:opacity-40">
                          {busy === file.name ? '删除中…' : '确认删除'}
                        </button>
                        <button type="button" onClick={() => setConfirmDelete(null)} disabled={busy !== null}
                          className="glass-control rounded-md px-2.5 py-1 text-[11px] text-muted-foreground">取消</button>
                      </>
                    ) : (
                      <button type="button" onClick={() => { setConfirmDelete(file.name); setFeedback(null); }} disabled={busy !== null}
                        aria-label={`删除 ${file.name}`}
                        className="glass-control inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] text-red-500 hover:bg-red-500/10 disabled:opacity-40">
                        <Trash2 size={12} aria-hidden="true" /> 删除
                      </button>
                    )}
                  </div>
                </div>
                {preview?.name === file.name && (
                  <div className="mt-2 min-w-0">
                    <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-border/50 bg-muted/20 p-3 font-mono text-[11px] leading-relaxed">{preview.content}</pre>
                    {preview.truncated && (
                      <p className="mt-1 text-[11px] text-muted-foreground">内容过长，只显示前 64 KiB（完整文件在 {file.name}）。</p>
                    )}
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>
    </Panel>
  );
}

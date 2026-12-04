import { useEffect, useRef, useState } from 'react';
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Copy,
  Eraser,
  Loader2,
  Wand2,
} from 'lucide-react';
import { api, type PrivacyMaskResult, type PrivacyUnmaskResult } from '../../api';
import { formatPrivacyError, kindLabel } from '../../lib/privacyUtils';
import { usePersistedState } from '../../lib/usePersistedState';
import { Panel } from '../../ui';

type PreviewState = {
  masked: PrivacyMaskResult | null;
  unmasked: PrivacyUnmaskResult | null;
};

export default function WorkbenchTab({
  modelReady,
  onAddIgnoreTerm,
}: {
  modelReady: boolean;
  onAddIgnoreTerm: (term: string) => void;
}) {
  const [mode, setMode] = usePersistedState<'mask' | 'unmask'>('privacy-preview-tab', 'mask');
  const [input, setInput] = useState('');
  const [out, setOut] = useState<PreviewState>({ masked: null, unmasked: null });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [persist, setPersist] = useState(true);
  const abortRef = useRef<AbortController | null>(null);

  useEffect(() => () => abortRef.current?.abort(), []);

  const runPreview = async (action: 'mask' | 'unmask') => {
    if (!input.trim()) return;
    if (action === 'mask' && !modelReady) return;
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;
    setBusy(true);
    setError(null);
    setOut({ masked: null, unmasked: null });
    try {
      const res = await api.privacyPreview(action, input, ctrl.signal, action === 'mask' && persist);
      if (ctrl.signal.aborted) return;
      if (res.action === 'mask') setOut({ masked: res, unmasked: null });
      else setOut({ masked: null, unmasked: res });
    } catch (err) {
      if (!ctrl.signal.aborted) setError(formatPrivacyError(err));
    } finally {
      if (abortRef.current === ctrl) setBusy(false);
    }
  };

  const cancel = () => {
    abortRef.current?.abort();
    setBusy(false);
    setError('已取消本次推理。');
  };

  const result = mode === 'mask' ? out.masked : out.unmasked;
  const blocked = mode === 'mask' && !modelReady;

  return (
    <Panel className="p-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Wand2 size={15} className="shrink-0 text-muted-foreground" />
          <h3 className="text-sm font-semibold">手动测试</h3>
          {mode === 'mask' && (
            <label className="flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground">
              <input
                type="checkbox"
                checked={persist}
                onChange={(e) => setPersist(e.target.checked)}
                className="size-3.5 accent-current"
              />
              保存映射（可还原）
            </label>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-0.5 rounded-lg bg-muted/40 p-0.5">
            {(['mask', 'unmask'] as const).map((item) => (
              <button
                key={item}
                type="button"
                onClick={() => {
                  setMode(item);
                  setOut({ masked: null, unmasked: null });
                  setError(null);
                }}
                aria-pressed={mode === item}
                className={`u-press rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                  mode === item ? 'glass-chosen text-foreground' : 'text-muted-foreground hover:text-foreground'
                }`}
              >
                {item === 'mask' ? '脱敏' : '还原'}
              </button>
            ))}
          </div>

          <button
            type="button"
            onClick={() => void runPreview(mode)}
            disabled={busy || !input.trim() || blocked}
            className="u-press glass-primary flex items-center gap-1 rounded-md px-3 py-1 text-xs font-medium text-primary-foreground disabled:opacity-40"
          >
            {busy ? <Loader2 size={12} className="animate-spin" /> : <Wand2 size={12} />}
            {busy ? '处理中…' : mode === 'mask' ? '执行脱敏' : '执行还原'}
          </button>
          {busy && (
            <button
              type="button"
              onClick={cancel}
              className="u-press glass-control rounded-md px-2.5 py-1 text-xs"
            >
              取消
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              setInput('');
              setOut({ masked: null, unmasked: null });
              setError(null);
            }}
            disabled={!input && !result}
            className="u-press glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs disabled:opacity-40"
          >
            <Eraser size={12} /> 清空
          </button>
          {result?.text && <CopyButton text={result.text} />}
        </div>
      </div>

      <div className="grid gap-3 lg:grid-cols-2">
        <textarea
          id="privacy-workbench-input"
          aria-label={mode === 'mask' ? '输入原文' : '输入含占位符的文本'}
          value={input}
          onChange={(e) => setInput(e.target.value)}
          rows={5}
          spellCheck={false}
          placeholder={
            mode === 'mask'
              ? '粘贴要脱敏的原文，例如：手机号 13800000000，邮箱 me@example.com'
              : '粘贴含 ⟨AD_PRIVATE_…⟩ 占位符的文本进行还原'
          }
          className="glass-control min-h-[120px] w-full resize-y rounded-lg px-3 py-2 font-mono text-xs leading-relaxed outline-none"
        />

        {!result ? (
          <div className="flex min-h-[120px] items-center justify-center rounded-lg border border-dashed border-border/50 px-3 text-xs text-muted-foreground">
            {busy ? '正在运行本地模型…' : blocked ? '本地模型未就位，暂无法执行脱敏' : '处理结果显示在此处'}
          </div>
        ) : (
          <pre className="min-h-[120px] max-h-56 overflow-auto whitespace-pre-wrap break-all rounded-lg border border-border/50 bg-card/50 px-3 py-2 font-mono text-xs leading-relaxed scrollbar-thin">
            {result.text || '（空）'}
          </pre>
        )}
      </div>

      {error && (
        <div className="mt-2.5 flex items-start gap-1.5 rounded-lg bg-red-500/10 px-2.5 py-1.5 text-xs text-red-500">
          <AlertTriangle size={13} className="mt-0.5 shrink-0" /> {error}
        </div>
      )}

      {mode === 'unmask' && out.unmasked && (
        <div className="mt-2.5 flex items-center gap-1.5 text-xs text-muted-foreground">
          {out.unmasked.restored > 0 ? (
            <>
              <CheckCircle2 size={13} className="text-emerald-500" />
              <span>已还原 {out.unmasked.restored} 处占位符。</span>
            </>
          ) : (
            <>
              <AlertTriangle size={13} className="text-amber-500" />
              <span>未找到可还原的占位符，可能来自已淘汰密钥或非本机签发。</span>
            </>
          )}
        </div>
      )}

      {mode === 'mask' && out.masked && (
        <div className="mt-3 border-t border-border/40 pt-2.5">
          {!out.masked.spans || out.masked.spans.length === 0 ? (
            <div className="text-xs text-muted-foreground">没有命中任何需要脱敏的内容。</div>
          ) : (
            <div className="max-h-44 overflow-auto rounded-lg border border-border/50 scrollbar-thin">
              <table className="w-full border-collapse text-left text-xs">
                <thead className="sticky top-0 bg-card/95 text-[11px] text-muted-foreground">
                  <tr className="border-b border-border/50">
                    <th className="px-2.5 py-1.5 font-medium">种类</th>
                    <th className="px-2.5 py-1.5 font-medium">占位符</th>
                    <th className="px-2.5 py-1.5 font-medium">原文</th>
                    <th className="px-2.5 py-1.5 font-medium">位置</th>
                    <th className="px-2.5 py-1.5 text-right font-medium">操作</th>
                  </tr>
                </thead>
                <tbody>
                  {out.masked.spans.map((span, i) => (
                    <tr key={`${span.placeholder}-${i}`} className="border-t border-border/40 hover:bg-card/40">
                      <td className="whitespace-nowrap px-2.5 py-1.5">{kindLabel(span.kind)}</td>
                      <td className="px-2.5 py-1.5 font-mono text-[11px] break-all">{span.placeholder}</td>
                      <td className="px-2.5 py-1.5 font-mono text-[11px] break-all">{span.original || '—'}</td>
                      <td className="tabular whitespace-nowrap px-2.5 py-1.5 text-[11px] text-muted-foreground">
                        {span.start}–{span.end}
                      </td>
                      <td className="px-2.5 py-1.5 text-right">
                        {span.original ? (
                          <button
                            type="button"
                            onClick={() => onAddIgnoreTerm(span.original!)}
                            className="u-press glass-control whitespace-nowrap rounded-md px-2 py-0.5 text-[11px]"
                          >
                            + 白名单
                          </button>
                        ) : (
                          <span className="text-muted-foreground">—</span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </Panel>
  );
}

function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
          setCopied(true);
          setTimeout(() => setCopied(false), 1600);
        } catch {
          setCopied(false);
        }
      }}
      className="u-press glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs"
    >
      {copied ? <Check size={12} className="text-emerald-500" /> : <Copy size={12} />}
      {copied ? '已复制' : '复制结果'}
    </button>
  );
}

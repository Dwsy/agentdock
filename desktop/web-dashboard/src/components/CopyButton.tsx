import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Check, Copy } from 'lucide-react';

async function writeClipboard(text: string) {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // The dashboard can also be served over HTTP or denied Clipboard API access.
    }
  }

  const activeElement = document.activeElement;
  const selection = document.getSelection();
  const ranges = selection ? Array.from({ length: selection.rangeCount }, (_, i) => selection.getRangeAt(i)) : [];
  const input = document.createElement('textarea');
  input.value = text;
  input.readOnly = true;
  input.className = 'fixed top-0 left-0 size-px opacity-0';
  document.body.append(input);
  try {
    input.focus({ preventScroll: true });
    input.select();
    if (!document.execCommand('copy')) throw new Error('Clipboard unavailable');
  } finally {
    input.remove();
    if (activeElement instanceof HTMLElement) activeElement.focus({ preventScroll: true });
    if (selection && ranges.length) {
      selection.removeAllRanges();
      ranges.forEach((range) => selection.addRange(range));
    }
  }
}

type CopyButtonProps = {
  text: string;
  label: string;
  className?: string;
  children?: ReactNode;
  showLabel?: boolean;
  title?: string;
};

export default function CopyButton({ text, label, className, children, showLabel, title }: CopyButtonProps) {
  const [status, setStatus] = useState<{ text: string; message: string; ok: boolean }>();
  const attempt = useRef(0);
  const timer = useRef<number | undefined>(undefined);
  const feedback = status?.text === text ? status : undefined;

  useEffect(() => () => {
    attempt.current++;
    window.clearTimeout(timer.current);
  }, []);

  const copy = async () => {
    const id = ++attempt.current;
    window.clearTimeout(timer.current);
    let ok = true;
    try {
      await writeClipboard(text);
    } catch {
      ok = false;
    }
    if (id !== attempt.current) return;
    setStatus({ text, message: ok ? '已复制' : '复制失败', ok });
    timer.current = window.setTimeout(() => setStatus(undefined), 1800);
  };

  const Icon = feedback?.ok ? Check : Copy;
  return (
    <button
      type="button"
      onClick={copy}
      aria-label={label}
      title={feedback?.message ?? title ?? label}
      className={className ?? 'glass-control inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] text-muted-foreground hover:text-foreground'}
    >
      {children}
      <Icon aria-hidden="true" size={12} className={`shrink-0 ${feedback?.ok ? 'text-emerald-500' : feedback ? 'text-red-500' : ''}`} />
      {showLabel && !feedback && label}
      <span role="status" className={showLabel || feedback ? 'shrink-0' : 'sr-only'}>{feedback?.message}</span>
    </button>
  );
}

export function FileNameCopy({ path, displayPath, className }: { path: string; displayPath?: string; className?: string }) {
  const filename = path.replace(/\/+$/, '').split('/').pop() || path;
  // Backslashes are ordinary filename characters on POSIX paths.
  const name = /^(?:[A-Za-z]:\\|\\\\)/.test(path) ? path.split(/[\\/]/).filter(Boolean).pop() || filename : filename;
  return (
    <CopyButton
      text={name}
      label={`复制文件名 ${name}`}
      title={`点击复制文件名 · ${path}`}
      className={`inline-flex min-w-0 max-w-full items-center gap-1.5 rounded text-left hover:text-primary focus-visible:outline focus-visible:outline-2 focus-visible:outline-ring ${className ?? ''}`}
    >
      <span className="min-w-0 truncate font-mono">{displayPath ?? name}</span>
    </CopyButton>
  );
}

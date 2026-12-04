import type { ElementType, ReactNode } from 'react';
import { XCircle } from 'lucide-react';
import { Panel } from '../../ui';

export function Toggle({
  checked,
  disabled,
  onChange,
  label,
  size = 'md',
}: {
  checked: boolean;
  disabled?: boolean;
  onChange: (next: boolean) => void;
  label: string;
  size?: 'sm' | 'md';
}) {
  const track = size === 'sm' ? 'h-5 w-9' : 'h-6 w-11';
  const knob = size === 'sm' ? 'h-4 w-4' : 'h-5 w-5';
  const pos = size === 'sm' ? (checked ? 'left-[18px]' : 'left-0.5') : checked ? 'left-[22px]' : 'left-0.5';

  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative shrink-0 rounded-full transition-colors disabled:opacity-40 ${track} ${
        checked ? 'bg-emerald-500/80' : 'bg-muted'
      }`}
    >
      <span className={`absolute top-0.5 rounded-full bg-white shadow transition-all ${knob} ${pos}`} />
    </button>
  );
}

export function Banner({
  tone,
  icon: Icon,
  title,
  children,
  action,
  onClose,
}: {
  tone: 'red' | 'amber' | 'green';
  icon: ElementType;
  title: string;
  children?: ReactNode;
  action?: ReactNode;
  onClose?: () => void;
}) {
  const toneClass = {
    red: 'border-red-500/30 bg-red-500/10 text-red-500',
    amber: 'border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-500',
    green: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-500',
  }[tone];

  return (
    <Panel className={`border px-3.5 py-2.5 ${toneClass}`}>
      <div className="flex flex-wrap items-center gap-2.5">
        <Icon size={15} className="shrink-0" />
        <div className="min-w-0 flex-1">
          <div className="text-xs font-medium leading-relaxed">{title}</div>
          {children && <p className="text-xs leading-relaxed opacity-90">{children}</p>}
        </div>
        {action && <div className="shrink-0">{action}</div>}
        {onClose && (
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭提示"
            className="u-press shrink-0 rounded p-1 opacity-70 hover:opacity-100"
          >
            <XCircle size={14} />
          </button>
        )}
      </div>
    </Panel>
  );
}

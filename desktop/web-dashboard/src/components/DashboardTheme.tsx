import { useRef } from 'react';
import { Monitor, Moon, Sun, X } from 'lucide-react';
import { THEME_CYCLE, THEME_PRESETS, themeModeLabel, type ThemeMode, type ThemePreset } from '../lib/theme';

type Props = {
  mode: ThemeMode;
  preset: ThemePreset;
  onModeChange: (mode: ThemeMode) => void;
  onPresetChange: (preset: ThemePreset) => void;
};

const modes = { system: Monitor, light: Sun, dark: Moon };
const choice = 'glass-control flex min-h-11 cursor-pointer items-center justify-center gap-1.5 rounded-lg px-2 text-sm font-medium has-checked:bg-[var(--glass-state)] has-checked:ring-1 has-checked:ring-ring has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-ring';

export default function DashboardTheme({ mode, preset, onModeChange, onPresetChange }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const ModeIcon = modes[mode];
  return (
    <>
      <button
        type="button"
        onClick={() => dialog.current?.showModal()}
        aria-label="主题设置"
        aria-haspopup="dialog"
        title={`主题设置：${themeModeLabel(mode)} · ${THEME_PRESETS[preset].label}`}
        className="u-press glass-control grid h-7 w-7 shrink-0 place-items-center rounded-[8px] text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2"
      >
        <ModeIcon size={14} aria-hidden="true" />
      </button>
      <dialog ref={dialog} className="appearance-dialog bg-popover text-popover-foreground" aria-labelledby="dashboard-theme-title">
        <header className="flex items-start justify-between gap-3">
          <div>
            <h2 id="dashboard-theme-title" className="text-base font-semibold">主题设置</h2>
            <p className="mt-1 text-sm text-muted-foreground">即时预览，偏好保存在当前浏览器。</p>
          </div>
          <button type="button" autoFocus aria-label="关闭主题设置" onClick={() => dialog.current?.close()} className="glass-control grid size-9 shrink-0 place-items-center rounded-lg">
            <X size={17} aria-hidden="true" />
          </button>
        </header>
        <fieldset className="min-w-0">
          <legend className="mb-2 text-sm font-medium">日夜模式</legend>
          <div className="grid grid-cols-3 gap-2">
            {THEME_CYCLE.map((option) => {
              const Icon = modes[option];
              return (
                <label key={option} className={choice}>
                  <input type="radio" name="dashboard-theme-mode" className="sr-only" checked={mode === option} onChange={() => onModeChange(option)} />
                  <Icon size={14} className="hidden shrink-0 sm:block" aria-hidden="true" />
                  {themeModeLabel(option)}
                </label>
              );
            })}
          </div>
        </fieldset>
        <fieldset className="min-w-0">
          <legend className="mb-2 text-sm font-medium">内置配色</legend>
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
            {(Object.keys(THEME_PRESETS) as ThemePreset[]).map((option) => {
              const { label, swatches } = THEME_PRESETS[option];
              return (
                <label key={option} className={choice}>
                  <input type="radio" name="dashboard-theme-preset" className="sr-only" checked={preset === option} onChange={() => onPresetChange(option)} />
                  <span className="flex h-4 w-7 shrink-0 overflow-hidden rounded-full border border-input" aria-hidden="true">
                    {swatches.map((color) => <span key={color} className="w-1/2" style={{ backgroundColor: color }} />)}
                  </span>
                  {label}
                </label>
              );
            })}
          </div>
        </fieldset>
      </dialog>
    </>
  );
}

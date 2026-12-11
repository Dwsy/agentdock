import { Fragment, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Check, ChevronDown, Clock3, FolderGit2, Search, X } from 'lucide-react';

export type DropdownOption = {
  value: string;
  label: string;
  disabled?: boolean;
  /** 右侧次要说明，例如任务 ID */
  hint?: string;
  /** 第二行左侧元信息，例如所属项目 */
  meta?: string;
  /** 第二行右侧时间，例如最近更新时间 */
  time?: string;
  /** 额外参与搜索匹配的文本 */
  keywords?: string;
  /** 分组标题：面板按组渲染小号 muted 标题行，标题不可选、不可聚焦；无值时平铺（向后兼容）。 */
  group?: string;
};

type Props = {
  value: string;
  options: DropdownOption[];
  onChange: (value: string) => void;
  /** 无障碍名称 */
  ariaLabel: string;
  /** 触发器额外的 class（尺寸/排版） */
  className?: string;
  /** 未选中任何项时的显示文本 */
  placeholder?: string;
  disabled?: boolean;
  /** 触发器里除文本外的前置内容 */
  leading?: ReactNode;
  /** 面板最大高度 */
  maxHeight?: number;
  /** 去掉触发器自带的外壳样式，用于嵌进已有的容器里 */
  bare?: boolean;
  /** 是否显示顶部搜索框（默认选项数 >= 8 时开启） */
  searchable?: boolean;
  /** 搜索框占位文本 */
  searchPlaceholder?: string;
  /** 覆盖触发器文案（不参与选中项匹配），用于分页等复合文案场景 */
  triggerLabel?: string;
};

/**
 * 自绘下拉选择器：替代原生 <select>。
 * - 触发器是 button，列表是 role=listbox，支持方向键 / Home / End / Enter / Esc / 搜索过滤
 * - 面板挂到 body，避免被滚动容器裁剪；位置随触发器滚动实时跟随
 * - 面板打开后接管焦点，键盘事件不依赖触发器
 */
export default function Dropdown({
  value,
  options,
  onChange,
  ariaLabel,
  className = '',
  placeholder = '请选择',
  disabled = false,
  leading,
  maxHeight = 360,
  bare = false,
  searchable,
  searchPlaceholder = '搜索选项…',
  triggerLabel,
}: Props) {
  const listId = useId();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(-1);
  const [search, setSearch] = useState('');
  const [rect, setRect] = useState<{ top: number; left: number; minWidth: number; maxWidth: number; openUp: boolean } | null>(null);
  const typeahead = useRef({ text: '', at: 0 });

  const isSearchable = searchable ?? options.length >= 8;
  const needle = search.trim().toLowerCase();

  const filteredOptions = useMemo(() => {
    if (!isSearchable || !needle) return options;
    return options.filter((option) => {
      const haystack = [option.label, option.value, option.hint, option.meta, option.keywords]
        .filter(Boolean)
        .join('\n')
        .toLowerCase();
      return haystack.includes(needle);
    });
  }, [isSearchable, needle, options]);

  // 分组展示顺序：按 group 的首次出现顺序稳定分区，组内保留原顺序。
  // 无 group 的选项（group 为空）自成一段平铺，向后兼容未传 group 的调用方；
  // 键盘导航/aria-activedescendant 统一以该展示顺序的下标为准，组标题不在 options 内、天然被跳过。
  const displayOptions = useMemo(() => {
    if (!filteredOptions.some((option) => option.group)) return filteredOptions;
    const order: string[] = [];
    const buckets = new Map<string, DropdownOption[]>();
    for (const option of filteredOptions) {
      const key = option.group ?? '';
      const bucket = buckets.get(key);
      if (bucket) bucket.push(option);
      else {
        buckets.set(key, [option]);
        order.push(key);
      }
    }
    return order.flatMap((key) => buckets.get(key) ?? []);
  }, [filteredOptions]);

  // options 常常每次渲染都是新数组，用稳定 key 避免 effect 反复重置高亮项。
  const optionsKey = useMemo(
    () => displayOptions.map((o) => `${o.value}\n${o.label}\n${o.group ?? ''}`).join('\r'),
    [displayOptions],
  );
  const optionsRef = useRef(displayOptions);
  optionsRef.current = displayOptions;

  const selected = options.find((option) => option.value === value);

  const close = useCallback((restoreFocus = true) => {
    setOpen(false);
    setActiveIndex(-1);
    setSearch('');
    if (restoreFocus) triggerRef.current?.focus();
  }, []);

  const syncRect = useCallback(() => {
    const trigger = triggerRef.current;
    if (!trigger) return;
    const box = trigger.getBoundingClientRect();
    const spaceBelow = window.innerHeight - box.bottom;
    const openUp = spaceBelow < 240 && box.top > spaceBelow;
    setRect({
      top: openUp ? box.top : box.bottom + 4,
      left: box.left,
      minWidth: Math.max(box.width, isSearchable ? 280 : 180),
      maxWidth: Math.max(240, Math.min(480, window.innerWidth - box.left - 12)),
      openUp,
    });
  }, [isSearchable]);

  // 打开时定位、聚焦面板，并把高亮落在当前值上。
  useLayoutEffect(() => {
    if (!open) return;
    syncRect();
    const index = optionsRef.current.findIndex((option) => option.value === value && !option.disabled);
    if (index >= 0) {
      setActiveIndex(index);
    } else {
      const first = optionsRef.current.findIndex((option) => !option.disabled);
      setActiveIndex(first);
    }
  }, [open, syncRect, value, optionsKey]);

  // 面板要等 rect 就绪才渲染，所以聚焦放在 rect 到位之后。
  useEffect(() => {
    if (!open || !rect) return;
    if (isSearchable) {
      searchInputRef.current?.focus();
    } else {
      panelRef.current?.focus();
    }
  }, [open, rect, isSearchable]);

  // 打开期间若值被外部改动，同步高亮项。
  useEffect(() => {
    if (!open) return;
    setActiveIndex((current) => {
      if (current >= 0 && current < optionsRef.current.length) return current;
      const index = optionsRef.current.findIndex((option) => option.value === value && !option.disabled);
      if (index >= 0) return index;
      return optionsRef.current.findIndex((option) => !option.disabled);
    });
  }, [value, open, optionsKey]);

  useEffect(() => {
    if (!open || activeIndex < 0) return;
    const el = document.getElementById(`${listId}-option-${activeIndex}`);
    el?.scrollIntoView({ block: 'nearest' });
  }, [open, activeIndex, listId]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node;
      if (panelRef.current?.contains(target) || triggerRef.current?.contains(target)) return;
      close(false);
    };
    const onScroll = (event: Event) => {
      if (event.target instanceof Node && panelRef.current?.contains(event.target)) return;
      syncRect();
    };
    document.addEventListener('pointerdown', onPointerDown, true);
    window.addEventListener('scroll', onScroll, true);
    window.addEventListener('resize', syncRect);
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true);
      window.removeEventListener('scroll', onScroll, true);
      window.removeEventListener('resize', syncRect);
    };
  }, [open, close, syncRect]);

  const commit = (index: number) => {
    const option = optionsRef.current[index];
    if (!option || option.disabled) return;
    onChange(option.value);
    close();
  };

  const move = (delta: number) => {
    setActiveIndex((current) => {
      const list = optionsRef.current;
      const count = list.length;
      if (count === 0) return -1;
      let next = current;
      for (let step = 0; step < count; step += 1) {
        next = (next + delta + count) % count;
        if (!list[next].disabled) return next;
      }
      return current;
    });
  };

  const onTriggerKeyDown = (event: React.KeyboardEvent) => {
    if (disabled) return;
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp' || event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      setOpen(true);
    }
  };

  const onPanelKeyDown = (event: React.KeyboardEvent) => {
    const inInput = document.activeElement === searchInputRef.current;
    switch (event.key) {
      case 'ArrowDown':
        event.preventDefault();
        move(1);
        break;
      case 'ArrowUp':
        event.preventDefault();
        move(-1);
        break;
      case 'Home':
        if (inInput) return;
        event.preventDefault();
        setActiveIndex(optionsRef.current.findIndex((option) => !option.disabled));
        break;
      case 'End': {
        if (inInput) return;
        event.preventDefault();
        const index = [...optionsRef.current].reverse().findIndex((option) => !option.disabled);
        setActiveIndex(index >= 0 ? optionsRef.current.length - 1 - index : -1);
        break;
      }
      case 'Enter':
        event.preventDefault();
        commit(activeIndex);
        break;
      case ' ':
        if (inInput) return;
        event.preventDefault();
        commit(activeIndex);
        break;
      case 'Escape':
        event.preventDefault();
        close();
        break;
      case 'Tab':
        close(false);
        break;
      default: {
        if (inInput || isSearchable) return;
        if (event.key.length !== 1 || event.metaKey || event.ctrlKey || event.altKey) return;
        const now = Date.now();
        const state = typeahead.current;
        state.text = now - state.at > 800 ? event.key : state.text + event.key;
        state.at = now;
        const q = state.text.toLowerCase();
        const list = optionsRef.current;
        const start = activeIndex >= 0 ? activeIndex : 0;
        const rotated = [...list.slice(start), ...list.slice(0, start)];
        const hit = rotated.findIndex((option) => !option.disabled && option.label.toLowerCase().startsWith(q));
        if (hit >= 0) setActiveIndex((start + hit) % list.length);
      }
    }
  };

  const activeOptionId = activeIndex >= 0 ? `${listId}-option-${activeIndex}` : undefined;

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        disabled={disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-label={ariaLabel}
        onClick={() => (open ? close() : setOpen(true))}
        onKeyDown={onTriggerKeyDown}
        className={`${bare ? '' : 'glass-control'} flex min-w-0 items-center gap-1.5 rounded-lg text-left text-foreground outline-none focus-visible:2 focus-visible:outline-offset-2 disabled:opacity-50 ${className}`}
      >
        {leading}
        <span className="min-w-0 flex-1 truncate">{triggerLabel ?? selected?.label ?? placeholder}</span>
        <ChevronDown size={12} aria-hidden="true" className={`shrink-0 text-muted-foreground transition-transform ${open ? 'rotate-180' : ''}`} />
      </button>

      {open && rect &&
        createPortal(
          <div
            ref={panelRef}
            id={listId}
            role="listbox"
            aria-label={ariaLabel}
            aria-activedescendant={activeOptionId}
            tabIndex={-1}
            onKeyDown={onPanelKeyDown}
            onMouseDown={(event) => {
              if ((event.target as HTMLElement).tagName === 'INPUT') return;
              event.preventDefault();
            }}
            style={{
              position: 'fixed',
              top: rect.openUp ? undefined : rect.top,
              bottom: rect.openUp ? window.innerHeight - rect.top + 4 : undefined,
              left: rect.left,
              minWidth: rect.minWidth,
              maxWidth: rect.maxWidth,
              maxHeight,
            }}
            className="glass-panel animate-float-in z-[60] flex flex-col overflow-hidden rounded-xl shadow-2xl outline-none"
          >
            {isSearchable && (
              <div className="flex shrink-0 items-center gap-1.5 border-b border-border/50 px-2.5 py-2">
                <Search size={12} aria-hidden="true" className="shrink-0 text-muted-foreground" />
                <input
                  ref={searchInputRef}
                  value={search}
                  onChange={(event) => setSearch(event.target.value)}
                  placeholder={searchPlaceholder}
                  aria-label={searchPlaceholder}
                  className="min-w-0 flex-1 bg-transparent text-xs text-foreground outline-none placeholder:text-muted-foreground"
                />
                {search && (
                  <button
                    type="button"
                    onClick={() => {
                      setSearch('');
                      searchInputRef.current?.focus();
                    }}
                    aria-label="清空搜索"
                    className="shrink-0 rounded p-0.5 text-muted-foreground hover:text-foreground"
                  >
                    <X size={11} aria-hidden="true" />
                  </button>
                )}
              </div>
            )}
            <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-1">
              {filteredOptions.length === 0 ? (
                <div className="px-2.5 py-2.5 text-center text-xs text-muted-foreground">
                  {needle ? '无匹配项' : '暂无选项'}
                </div>
              ) : (
                displayOptions.map((option, index) => {
                  const isSelected = option.value === value;
                  const isActive = index === activeIndex;
                  const hasSubline = Boolean(option.meta || option.time);
                  const showGroupHeader = Boolean(option.group) && (index === 0 || displayOptions[index - 1]?.group !== option.group);
                  return (
                    <Fragment key={option.value}>
                      {showGroupHeader && (
                        <div
                          aria-hidden="true"
                          className="px-2.5 pb-0.5 pt-2 text-[10px] font-medium tracking-wide text-muted-foreground/70 first:pt-1"
                        >
                          {option.group}
                        </div>
                      )}
                    <div
                      id={`${listId}-option-${index}`}
                      role="option"
                      aria-selected={isSelected}
                      aria-disabled={option.disabled || undefined}
                      onMouseEnter={() => setActiveIndex(index)}
                      onClick={() => commit(index)}
                      className={`flex min-w-0 cursor-pointer gap-2 rounded-lg px-2 py-1.5 text-xs ${
                        hasSubline ? 'items-start' : 'items-center'
                      } ${
                        isActive
                          ? 'bg-accent/90 text-foreground'
                          : isSelected
                            ? 'bg-accent/45 text-foreground'
                            : 'text-muted-foreground'
                      } ${option.disabled ? 'cursor-not-allowed opacity-50' : ''}`}
                    >
                      <Check
                        size={12}
                        aria-hidden="true"
                        className={`shrink-0 ${hasSubline ? 'mt-0.5' : ''} ${isSelected ? 'text-sky-500' : 'opacity-0'}`}
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex min-w-0 items-center gap-2">
                          <span className="min-w-0 flex-1 truncate text-foreground/95">{option.label}</span>
                          {option.hint && (
                            <span className="shrink-0 font-mono text-[10px] text-muted-foreground/75">{option.hint}</span>
                          )}
                        </div>
                        {hasSubline && (
                          <div className="mt-0.5 flex min-w-0 items-center justify-between gap-2 text-[10px] text-muted-foreground/80">
                            <span className="inline-flex min-w-0 items-center gap-1 truncate">
                              {option.meta && (
                                <>
                                  <FolderGit2 size={10} aria-hidden="true" className="shrink-0 opacity-75" />
                                  <span className="truncate">{option.meta}</span>
                                </>
                              )}
                            </span>
                            {option.time && (
                              <span className="inline-flex shrink-0 items-center gap-1 tabular-nums">
                                <Clock3 size={10} aria-hidden="true" className="shrink-0 opacity-75" />
                                <span>{option.time}</span>
                              </span>
                            )}
                          </div>
                        )}
                      </div>
                    </div>
                    </Fragment>
                  );
                })
              )}
            </div>
          </div>,
          document.body,
        )}
    </>
  );
}

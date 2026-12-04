import { useEffect, useMemo, useState } from 'react';
import { Ban, Cpu, Fingerprint, Loader2, Plus, Search, Server, SlidersHorizontal, X } from 'lucide-react';
import type { MCPServer, PrivacyKind, PrivacySettingsView } from '../../api';
import { THRESHOLD_DEFAULT, THRESHOLD_FLOOR, THRESHOLD_MIN } from '../../lib/privacyUtils';
import { Badge, Panel } from '../../ui';
import { Toggle } from './shared';

export default function PolicyTab({
  settings,
  servers,
  busy,
  onToggleKind,
  onSaveIgnoreTerms,
  onSaveThreshold,
  onToggleServerOptOut,
}: {
  settings: PrivacySettingsView;
  servers: MCPServer[] | null;
  busy: boolean;
  onToggleKind: (kind: PrivacyKind, enabled: boolean) => void;
  onSaveIgnoreTerms: (terms: string[]) => void;
  onSaveThreshold: (threshold: number) => void;
  onToggleServerOptOut: (server: string, optOut: boolean) => void;
}) {
  const enabledCount = settings.kinds.filter((k) => k.enabled).length;
  const terms = settings.ignore_terms ?? [];
  const optedOutCount = Object.values(settings.server_opt_out ?? {}).filter(Boolean).length;

  return (
    <Panel className="p-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <SlidersHorizontal size={15} className="shrink-0 text-muted-foreground" />
          <h3 className="text-sm font-semibold">脱敏策略与例外</h3>
        </div>
        <span className="text-xs text-muted-foreground">
          检测 {enabledCount}/{settings.kinds.length} 类 · 白名单 {terms.length} 条 · MCP 跳过 {optedOutCount} 个
        </span>
      </div>

      {/* 检测种类：10 个开关压缩为 5 列两行网格 */}
      <div>
        <div className="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
          <Fingerprint size={13} />
          <span>检测种类</span>
        </div>
        <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3 lg:grid-cols-5">
          {settings.kinds.map((kind) => (
            <div
              key={kind.name}
              title={kind.name}
              className={`flex items-center justify-between gap-2 rounded-lg border px-2.5 py-1.5 transition-colors ${
                kind.enabled
                  ? 'border-emerald-500/25 bg-card/60'
                  : 'border-border/50 bg-card/30 text-muted-foreground'
              }`}
            >
              <span className="min-w-0 truncate text-xs font-medium">{kind.label}</span>
              <Toggle
                size="sm"
                checked={kind.enabled}
                disabled={busy}
                onChange={(next) => onToggleKind(kind, next)}
                label={`${kind.label}脱敏`}
              />
            </div>
          ))}
        </div>
      </div>

      {/* 阈值、白名单与 MCP 例外三栏紧凑聚合 */}
      <div className="mt-3.5 grid gap-4 border-t border-border/40 pt-3.5 lg:grid-cols-12">
        <div className="lg:col-span-3">
          <ThresholdControl value={settings.threshold} busy={busy} onSave={onSaveThreshold} />
        </div>
        <div className="lg:border-l lg:border-border/40 lg:pl-4 lg:col-span-4">
          <IgnoreTermsControl terms={terms} busy={busy} onSave={onSaveIgnoreTerms} />
        </div>
        <div className="lg:border-l lg:border-border/40 lg:pl-4 lg:col-span-5">
          <ServerOptOutControl
            servers={servers}
            optOut={settings.server_opt_out ?? {}}
            busy={busy}
            onToggle={onToggleServerOptOut}
          />
        </div>
      </div>
    </Panel>
  );
}

function ThresholdControl({
  value,
  busy,
  onSave,
}: {
  value: number;
  busy: boolean;
  onSave: (threshold: number) => void;
}) {
  const initial = Number.isFinite(value) ? value : THRESHOLD_DEFAULT;
  const [draft, setDraft] = useState(initial);

  useEffect(() => {
    setDraft(Number.isFinite(value) ? value : THRESHOLD_DEFAULT);
  }, [value]);

  const changed = Math.abs(draft - initial) > 0.0001;
  const modeHint =
    draft <= THRESHOLD_MIN + 0.0001
      ? '最宽松'
      : draft >= 0.95 - 0.0001
        ? '最严格'
        : undefined;

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <span className="inline-flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
          <Cpu size={13} /> 置信度阈值
        </span>
        <div className="flex items-center gap-1.5">
          {modeHint && <Badge className="bg-sky-500/15 text-sky-500">{modeHint}</Badge>}
          <span className="tabular text-xs font-semibold">{draft.toFixed(2)}</span>
        </div>
      </div>

      <input
        type="range"
        min={THRESHOLD_MIN}
        max={THRESHOLD_FLOOR}
        step={0.01}
        value={draft}
        onChange={(e) => setDraft(Number(e.target.value))}
        aria-label="置信度阈值"
        className="h-1.5 w-full cursor-pointer appearance-none rounded-full bg-muted accent-emerald-500"
      />
      <div className="flex justify-between text-[11px] text-muted-foreground">
        <span>{THRESHOLD_MIN.toFixed(2)} 宽松</span>
        <span>默认 {THRESHOLD_DEFAULT.toFixed(2)}</span>
        <span>{THRESHOLD_FLOOR.toFixed(2)} 严格</span>
      </div>

      <p className="text-[11px] leading-relaxed text-muted-foreground">
        命中置信度达到阈值才脱敏，越高越保守。
      </p>

      {changed && (
        <div className="flex items-center gap-1.5 pt-0.5">
          <button
            type="button"
            onClick={() => setDraft(initial)}
            className="u-press glass-control rounded-md px-2 py-1 text-[11px]"
          >
            撤销
          </button>
          <button
            type="button"
            onClick={() => onSave(Number(draft.toFixed(2)))}
            disabled={busy}
            className="u-press glass-primary rounded-md px-2.5 py-1 text-[11px] font-medium text-primary-foreground disabled:opacity-40"
          >
            {busy ? '保存中…' : '保存阈值'}
          </button>
        </div>
      )}
    </div>
  );
}

function IgnoreTermsControl({
  terms,
  busy,
  onSave,
}: {
  terms: string[];
  busy: boolean;
  onSave: (terms: string[]) => void;
}) {
  const [draft, setDraft] = useState('');

  const add = () => {
    const found = draft
      .split(/[\n,，]/)
      .map((t) => t.trim())
      .filter(Boolean);
    if (found.length === 0) return;
    const seen = new Set(terms.map((t) => t.toLowerCase()));
    const next = [...terms];
    for (const term of found) {
      const key = term.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      next.push(term);
    }
    setDraft('');
    if (next.length !== terms.length) onSave(next);
  };

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <span className="inline-flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
          <Ban size={13} /> 白名单（从不脱敏）
        </span>
        <span className="tabular text-[11px] text-muted-foreground">{terms.length} / 200</span>
      </div>

      <div className="flex items-center gap-1.5">
        <input
          type="text"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
              e.preventDefault();
              add();
            }
          }}
          aria-label="添加白名单词条"
          placeholder="完全匹配时不脱敏，逗号分隔"
          className="glass-control min-w-0 flex-1 rounded-md px-2.5 py-1 text-xs outline-none"
        />
        <button
          type="button"
          onClick={add}
          disabled={busy || !draft.trim()}
          className="u-press glass-control inline-flex shrink-0 items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium disabled:opacity-40"
        >
          <Plus size={12} /> 添加
        </button>
      </div>

      {terms.length > 0 ? (
        <div className="flex max-h-24 flex-wrap gap-1 overflow-y-auto scrollbar-thin pr-1">
          {terms.map((term) => (
            <span
              key={term}
              className="inline-flex items-center gap-1 rounded-md bg-muted/50 px-2 py-0.5 text-[11px]"
            >
              <span>{term}</span>
              <button
                type="button"
                onClick={() => onSave(terms.filter((t) => t !== term))}
                disabled={busy}
                aria-label={`移除 ${term}`}
                className="u-press rounded p-0.5 text-muted-foreground hover:text-red-500 disabled:opacity-40"
              >
                <X size={11} />
              </button>
            </span>
          ))}
        </div>
      ) : (
        <div className="rounded-lg border border-dashed border-border/50 px-2.5 py-2 text-center text-[11px] text-muted-foreground">
          暂无白名单词条（适合公司名、内部域名）
        </div>
      )}
    </div>
  );
}

function ServerOptOutControl({
  servers,
  optOut,
  busy,
  onToggle,
}: {
  servers: MCPServer[] | null;
  optOut: Record<string, boolean>;
  busy: boolean;
  onToggle: (server: string, optOut: boolean) => void;
}) {
  const [query, setQuery] = useState('');
  const optedOut = Object.entries(optOut)
    .filter(([, off]) => off)
    .map(([name]) => name);
  const known = new Set((servers ?? []).map((s) => s.name));
  const orphans = optedOut.filter((name) => !known.has(name));

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!servers) return [];
    if (!q) return servers;
    return servers.filter(
      (s) =>
        s.name.toLowerCase().includes(q) ||
        (typeof s.description === 'string' && s.description.toLowerCase().includes(q)),
    );
  }, [servers, query]);

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="inline-flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
          <Server size={13} /> MCP 服务器例外
        </span>
        {servers && servers.length > 4 ? (
          <div className="glass-control flex items-center gap-1 rounded-md px-2 py-0.5">
            <Search size={12} className="text-muted-foreground" />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              aria-label="筛选 MCP 服务器"
              placeholder="筛选…"
              className="w-24 bg-transparent text-[11px] outline-none placeholder:text-muted-foreground"
            />
          </div>
        ) : (
          <span className="text-[11px] text-muted-foreground">开启即保留明文</span>
        )}
      </div>

      {servers === null ? (
        <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <Loader2 size={12} className="animate-spin" /> 读取服务器中…
        </div>
      ) : servers.length === 0 && orphans.length === 0 ? (
        <div className="rounded-lg border border-dashed border-border/50 px-2.5 py-2.5 text-center text-[11px] text-muted-foreground">
          暂无已配置的 MCP 服务器
        </div>
      ) : (
        <div className="max-h-28 space-y-1.5 overflow-y-auto scrollbar-thin pr-1">
          {filtered.length > 0 && (
            <div className="grid gap-1.5 sm:grid-cols-2">
              {filtered.map((server) => {
                const off = optOut[server.name] === true;
                return (
                  <div
                    key={server.name}
                    title={typeof server.description === 'string' ? server.description : server.name}
                    className={`flex items-center justify-between gap-2 rounded-lg border px-2.5 py-1.5 ${
                      off ? 'border-amber-500/35 bg-amber-500/10' : 'border-border/50 bg-card/30'
                    }`}
                  >
                    <span className="min-w-0 truncate font-mono text-[11px] font-medium">
                      {server.name}
                    </span>
                    <Toggle
                      size="sm"
                      checked={off}
                      disabled={busy}
                      onChange={(next) => onToggle(server.name, next)}
                      label={`${server.name} 跳过脱敏`}
                    />
                  </div>
                );
              })}
            </div>
          )}

          {filtered.length === 0 && servers.length > 0 && (
            <div className="rounded-lg border border-dashed border-border/50 px-2.5 py-2 text-center text-[11px] text-muted-foreground">
              无匹配服务器
            </div>
          )}

          {orphans.length > 0 && (
            <div className="flex flex-wrap gap-1.5 pt-1">
              {orphans.map((name) => (
                <span
                  key={name}
                  className="inline-flex items-center gap-1.5 rounded-md border border-dashed border-border/60 px-2 py-0.5 font-mono text-[11px] text-muted-foreground"
                >
                  <span>{name}（已移除）</span>
                  <button
                    type="button"
                    onClick={() => onToggle(name, false)}
                    disabled={busy}
                    className="text-foreground hover:text-red-500 disabled:opacity-40"
                  >
                    移除
                  </button>
                </span>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

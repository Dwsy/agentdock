import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { AlertTriangle, Plug, RefreshCw, Save } from 'lucide-react';
import { api, type ToolProfileAction, type ToolProfilesState } from '../api';
import { Panel, SectionTitle } from '../ui';
import Dropdown from './Dropdown';

type Request = { action: 'load' } | ToolProfileAction;
type Tool = ToolProfilesState['tools'][number];

const control = 'glass-control min-h-11 rounded-lg px-3 text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring';
const button = `${control} shrink-0 disabled:opacity-40`;

function profileLabel(name: string) {
  return name === 'default' ? '默认' : name;
}

function ToolRow({ tool, busy, updating, onToggle }: {
  tool: Tool;
  busy: boolean;
  updating: boolean;
  onToggle: () => void;
}) {
  const nameId = useId();
  const statusId = useId();
  return (
    <li className="flex items-center gap-3 rounded-lg border border-border/50 bg-card/40 px-3 py-1.5">
      <div className="min-w-0 flex-1 py-1 wrap-anywhere">
        <div id={nameId} className="text-sm font-medium">{tool.title || tool.name}</div>
        {tool.title && tool.title !== tool.name && <div className="font-mono text-xs text-muted-foreground">{tool.name}</div>}
        <div id={statusId} className="text-xs text-muted-foreground">
          {updating ? '更新中…' : !tool.available ? '前置配置未满足' : tool.enabled ? '已启用' : '已关闭'}
        </div>
      </div>
      <button
        type="button"
        role="switch"
        aria-labelledby={nameId}
        aria-describedby={statusId}
        aria-checked={tool.enabled}
        aria-disabled={busy}
        onClick={onToggle}
        className="flex size-11 shrink-0 items-center justify-center rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring aria-disabled:opacity-60"
      >
        <span aria-hidden="true" className={`relative h-6 w-11 rounded-full motion-safe:transition-colors ${tool.enabled ? 'bg-emerald-500/80' : 'bg-muted'}`}>
          <span className={`absolute top-0.5 left-0.5 size-5 rounded-full bg-white shadow motion-safe:transition-transform ${tool.enabled ? 'translate-x-5' : ''}`} />
        </span>
      </button>
    </li>
  );
}

export default function ToolProfiles() {
  const [state, setState] = useState<ToolProfilesState | null>(null);
  const [pending, setPending] = useState<Request | null>({ action: 'load' });
  const [error, setError] = useState('');
  const [query, setQuery] = useState('');
  const [draftName, setDraftName] = useState('');
  const [targetProfile, setTargetProfile] = useState('');
  const inFlight = useRef<{ signal?: AbortSignal } | null>(null);

  const run = useCallback(async (request: Request, signal?: AbortSignal) => {
    if (inFlight.current && !inFlight.current.signal?.aborted) return false;
    const flight = { signal };
    inFlight.current = flight;
    setPending(request);
    setError('');
    try {
      const next = request.action === 'load'
        ? await api.toolProfiles(signal)
        : await api.updateToolProfiles(request);
      if (signal?.aborted) return false;
      setState(next);
      return true;
    } catch (err) {
      if (!signal?.aborted) {
        const prefix = { load: '加载失败', toggle: '工具开关更新失败', save: '保存 Profile 失败', activate: '切换 Profile 失败' };
        setError(`${prefix[request.action]}：${err instanceof Error ? err.message : String(err)}`);
      }
      return false;
    } finally {
      if (inFlight.current === flight) {
        inFlight.current = null;
        if (!signal?.aborted) setPending(null);
      }
    }
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    void run({ action: 'load' }, controller.signal);
    return () => controller.abort();
  }, [run]);

  const activeProfile = state?.active_profile ?? '';
  const selectedProfile = state?.profiles.includes(targetProfile) ? targetProfile : activeProfile;
  const name = draftName.trim();
  const reserved = name.toLowerCase() === 'default';
  const busy = pending !== null;
  const search = query.trim().toLowerCase();
  const visibleTools = state?.tools.filter(({ name, title }) =>
    name.toLowerCase().includes(search) || title.toLowerCase().includes(search)) ?? [];
  const enabledCount = state?.tools.filter(({ available, enabled }) => available && enabled).length ?? 0;

  const save = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!state || busy || !name || reserved) return;
    const exists = state.profiles.includes(name);
    if (exists && !window.confirm(`已存在 Profile「${name}」。要用当前工具选择覆盖它吗？取消后可以修改名称。`)) return;
    if (await run(exists ? { action: 'save', name, replace: true } : { action: 'save', name })) {
      setDraftName((current) => current === draftName ? '' : current);
    }
  };

  const activate = async () => {
    if (!selectedProfile || selectedProfile === activeProfile) return;
    if (await run({ action: 'activate', name: selectedProfile })) setTargetProfile('');
  };

  return (
    <Panel className="min-w-0 p-4 sm:p-5">
      <SectionTitle icon={Plug} title="MCP 工具" />
      {state && (
        <>
          <p role="status" className="mb-3 flex flex-wrap items-baseline gap-x-3 gap-y-1 text-sm wrap-anywhere">
            <span>{activeProfile ? <>当前 Profile <strong className="font-medium">{profileLabel(activeProfile)}</strong></> : '当前组合已生效，尚未保存为 Profile'}</span>
            <span className="text-xs text-muted-foreground">实际启用 {enabledCount} / {state.tools.length} 项</span>
          </p>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="min-w-0 space-y-1">
              <span className="block text-xs font-medium">切换 Profile</span>
              <div className="flex gap-2">
                <Dropdown
                  ariaLabel="切换 Profile"
                  className={`${control} w-full min-w-0`}
                  value={selectedProfile}
                  disabled={busy}
                  onChange={(next) => setTargetProfile(next === activeProfile ? '' : next)}
                  options={state.profiles.map((profile) => ({ value: profile, label: profileLabel(profile) }))}
                  placeholder={activeProfile ? '选择 Profile' : '选择 Profile'}
                />
                <button type="button" className={button} onClick={activate} disabled={busy || !selectedProfile || selectedProfile === activeProfile}>
                  {pending?.action === 'activate' ? '切换中…' : '切换'}
                </button>
              </div>
            </div>
            <form className="min-w-0 space-y-1" onSubmit={save}>
              <label className="block text-xs font-medium" htmlFor="mcp-profile-name">将当前组合保存为 Profile</label>
              <div className="flex gap-2">
                <input id="mcp-profile-name" className={`${control} w-full min-w-0`} placeholder="输入 Profile 名称" value={draftName} onChange={(event) => setDraftName(event.target.value)} aria-invalid={reserved} aria-describedby={reserved ? 'mcp-profile-name-error' : undefined} />
                <button type="submit" className="glass-primary flex min-h-11 shrink-0 items-center gap-1.5 rounded-lg px-3 text-sm font-medium text-primary-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-40" disabled={busy || !name || reserved}>
                  <Save size={14} aria-hidden="true" /> {pending?.action === 'save' ? '保存中…' : '保存'}
                </button>
              </div>
              {reserved && <p id="mcp-profile-name-error" className="text-xs text-destructive">默认 Profile 为保留项，请换一个名称。</p>}
            </form>
          </div>
        </>
      )}
      {pending?.action === 'load' && <p role="status" className="text-sm text-muted-foreground">正在加载 MCP 工具配置…</p>}
      {error && (
        <div className="mt-3 flex flex-wrap items-center gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-sm">
          <div role="alert" className="flex min-w-0 flex-1 items-start gap-2 text-destructive wrap-anywhere">
            <AlertTriangle size={15} aria-hidden="true" className="mt-0.5 shrink-0" />
            <span>{error}</span>
          </div>
          <button type="button" className={`${button} flex items-center gap-1.5`} onClick={() => void run({ action: 'load' })} disabled={busy}>
            <RefreshCw size={14} aria-hidden="true" /> 重新读取
          </button>
        </div>
      )}
      {state && (
        <div className="mt-4 space-y-2">
          <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
            <label className="text-xs font-medium" htmlFor="mcp-tool-search">筛选工具</label>
            <p className="text-xs text-muted-foreground">开关立即生效，可将组合保存以便切回。</p>
          </div>
          <input id="mcp-tool-search" type="search" className={`${control} w-full sm:max-w-xs`} placeholder="搜索工具名称或标题" value={query} onChange={(event) => setQuery(event.target.value)} />
          {search && <p role="status" className="text-xs text-muted-foreground">匹配 {visibleTools.length} / {state.tools.length} 项</p>}
          {visibleTools.length === 0 ? (
            <p className="py-2 text-sm text-muted-foreground">{search ? '没有匹配的工具' : '暂无登记工具'}</p>
          ) : (
            <ul aria-label="MCP 工具列表" tabIndex={0} className="max-h-72 space-y-2 overflow-y-auto rounded-lg pr-1 [scrollbar-gutter:stable] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring">
              {visibleTools.map((tool) => (
                <ToolRow
                  key={tool.name}
                  tool={tool}
                  busy={busy}
                  updating={pending?.action === 'toggle' && pending.name === tool.name}
                  onToggle={() => void run({ action: 'toggle', name: tool.name, enabled: !tool.enabled })}
                />
              ))}
            </ul>
          )}
        </div>
      )}
    </Panel>
  );
}

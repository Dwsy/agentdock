import { useEffect, useState, type FormEvent } from 'react';
import { ArrowLeft, ChevronRight, ExternalLink, Plug, Plus, RefreshCw } from 'lucide-react';
import { api, type MCPAction, type MCPCallbackOption, type MCPEnvItem, type MCPServer, type MCPServerDetail, type MCPToolSummary } from '../api';
import { Badge, EmptyState, Panel, SectionTitle } from '../ui';
import MCPServerForm from './MCPServerForm';

const button = 'glass-control inline-flex min-h-9 items-center justify-center gap-1.5 rounded-lg px-3 text-xs font-medium disabled:opacity-50';
const primary = 'glass-primary inline-flex min-h-9 items-center justify-center gap-1.5 rounded-lg px-3 text-xs font-medium text-primary-foreground disabled:opacity-50';
const input = 'glass-control w-full min-w-0 rounded-lg px-3 py-2 font-mono text-sm';
const errorStyle = 'break-words text-sm text-red-600 dark:text-red-400';
const destructive = 'text-red-600 dark:text-red-400';

const statuses: Record<string, { label: string; tone: string }> = {
  disabled: { label: '已停用', tone: 'bg-muted/20 text-muted-foreground' },
  idle: { label: '待连接', tone: 'bg-muted/20 text-muted-foreground' },
  ready: { label: '已连接', tone: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400' },
  error: { label: '连接异常', tone: 'bg-red-500/10 text-red-600 dark:text-red-400' },
  auth_required: { label: '需要授权', tone: 'bg-amber-500/10 text-amber-600 dark:text-amber-400' },
  authorizing: { label: '等待授权', tone: 'bg-amber-500/10 text-amber-600 dark:text-amber-400' },
};

function ServerStatus({ server }: { server: MCPServer }) {
  const status = statuses[server.status] ?? statuses[server.enabled ? 'idle' : 'disabled'];
  return <Badge className={`shrink-0 ${status.tone}`}>{status.label}</Badge>;
}

function transportName(server: MCPServer): string {
  return server.transport === 'stdio' ? 'stdio' : 'Streamable HTTP';
}

function oauthLink(value?: string): string | undefined {
  if (!value || !URL.canParse(value)) return undefined;
  const url = new URL(value);
  return ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password ? url.href : undefined;
}

type View = { kind: 'list' } | { kind: 'detail'; name: string } | { kind: 'edit'; detail?: MCPServerDetail };

export default function MCPSettings() {
  const [servers, setServers] = useState<MCPServer[] | null>(null);
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  const [view, setView] = useState<View>({ kind: 'list' });
  const [notice, setNotice] = useState('');
  const reload = () => setRevision((value) => value + 1);
  const showList = () => setView({ kind: 'list' });
  const showDetail = (name: string) => setView({ kind: 'detail', name });

  useEffect(() => {
    const controller = new AbortController();
    setError('');
    api.mcp(controller.signal)
      .then((data) => setServers(data.servers ?? []))
      .catch((err: Error) => { if (!controller.signal.aborted) setError(err.message); });
    return () => controller.abort();
  }, [revision]);

  return (
    <Panel className="p-4 sm:p-5">
      {notice && <p role="status" className="mb-4 rounded-lg bg-emerald-500/10 px-3 py-2 text-sm text-emerald-600 dark:text-emerald-400">{notice}</p>}
      {view.kind === 'list' && (
        <>
          <SectionTitle icon={Plug} title="MCP 服务器" action={
            <div className="flex flex-wrap gap-2">
              <button type="button" className={button} onClick={reload}><RefreshCw size={13} aria-hidden="true" /> 刷新</button>
              <button type="button" className={primary} onClick={() => { setNotice(''); setView({ kind: 'edit' }); }}><Plus size={14} aria-hidden="true" /> 新增服务器</button>
            </div>
          } />
          {error && <p role="alert" className={`mb-3 ${errorStyle}`}>加载 MCP 服务器失败。{error}</p>}
          {servers === null && !error && <p role="status" className="py-8 text-center text-sm text-muted-foreground">正在加载服务器…</p>}
          {servers?.length === 0 && <EmptyState icon={Plug} title="还没有配置 MCP 服务器" />}
          {!!servers?.length && (
            <ul className="space-y-2">
              {servers.map((server) => (
                <li key={server.name}>
                  <button type="button" className="glass-control flex w-full min-w-0 items-center gap-3 rounded-lg px-3 py-3 text-left" onClick={() => { setNotice(''); showDetail(server.name); }}>
                    <div className="min-w-0 flex-1">
                      <div className="break-all text-sm font-semibold">{server.display_name || server.name}</div>
                      <div className="mt-1 break-words text-xs text-muted-foreground">
                        {transportName(server)} · {server.tool_count} 个工具{server.plugin_name && ` · ${server.plugin_name}`}
                      </div>
                    </div>
                    <ServerStatus server={server} />
                    <ChevronRight size={14} className="shrink-0 text-muted-foreground" aria-hidden="true" />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {view.kind === 'detail' && (
        <ServerDetails
          key={view.name}
          name={view.name}
          onBack={() => { reload(); showList(); }}
          onEdit={(detail) => { setNotice(''); setView({ kind: 'edit', detail }); }}
          onRemove={() => { setNotice(`已移除 ${view.name}。`); reload(); showList(); }}
        />
      )}
      {view.kind === 'edit' && (
        <MCPServerForm detail={view.detail} onCancel={() => view.detail ? showDetail(view.detail.server.name) : showList()} onSaved={(name) => {
          setNotice(`已保存 ${name}。`);
          reload();
          showDetail(name);
        }} />
      )}
    </Panel>
  );
}

function ServerDetails({ name, onBack, onEdit, onRemove }: {
  name: string;
  onBack: () => void;
  onEdit: (detail: MCPServerDetail) => void;
  onRemove: () => void;
}) {
  const [detail, setDetail] = useState<MCPServerDetail | null>(null);
  const [revision, setRevision] = useState(0);
  const [tools, setTools] = useState<MCPToolSummary[] | null>(null);
  const [authorization, setAuthorization] = useState<{ url: string; expiresAt?: string } | null>(null);
  const [options, setOptions] = useState<MCPCallbackOption[]>([]);
  const [busy, setBusy] = useState<MCPAction['action'] | null>(null);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const waitingForOAuth = detail?.server.status === 'authorizing';

  useEffect(() => {
    const controller = new AbortController();
    setError('');
    api.mcpServer(name, controller.signal)
      .then(setDetail)
      .catch((err: Error) => { if (!controller.signal.aborted) setError(err.message); });
    return () => controller.abort();
  }, [name, revision]);

  useEffect(() => {
    if (!waitingForOAuth || busy) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    const check = async () => {
      try {
        if (document.visibilityState === 'visible') {
          const value = await api.mcpServer(name, controller.signal);
          if (controller.signal.aborted) return;
          setDetail(value);
          if (value.server.status !== 'authorizing') {
            setAuthorization(null);
            return;
          }
        }
      } catch {
        // 短暂断线时保留上次状态，下次继续读取。
      }
      if (!controller.signal.aborted) timer = setTimeout(() => void check(), 2500);
    };
    timer = setTimeout(() => void check(), 2500);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [name, waitingForOAuth, busy]);

  const act = async (request: MCPAction) => {
    if (busy) return;
    setBusy(request.action);
    setError('');
    setNotice('');
    try {
      const result = await api.manageMCP(request);
      switch (request.action) {
        case 'remove':
          onRemove();
          return;
        case 'refresh':
          setTools(result.tools ?? []);
          setNotice('已刷新工具列表。');
          break;
        case 'authorize': {
          const url = oauthLink(result.authorization_url);
          if (result.authorization_url && !url) throw new Error('Core 返回的授权地址无效。');
          setOptions(result.callback_options ?? []);
          setAuthorization(url ? { url, expiresAt: result.expires_at } : null);
          break;
        }
        case 'auth_clear':
          setAuthorization(null);
          setOptions([]);
          setTools(null);
          setNotice('已清除授权。');
          break;
        case 'enable':
        case 'disable':
          setAuthorization(null);
          setOptions([]);
          setTools(null);
          setNotice(request.action === 'enable' ? '已启用服务器。' : '已停用服务器。');
          break;
      }
      if (result.server) {
        setDetail((value) => value ? { ...value, server: result.server! } : value);
      } else {
        setDetail(await api.mcpServer(name));
      }
    } catch (err) {
      setError((err as Error).message);
      if (request.action === 'refresh') {
        setTools(null);
        try { setDetail(await api.mcpServer(name)); } catch { /* 保留连接错误。 */ }
      }
    } finally {
      setBusy(null);
    }
  };

  const server = detail?.server;
  const http = server?.transport === 'streamable_http';
  const managedByPlugin = server?.source_type === 'plugin';
  const locked = busy !== null;

  return (
    <>
      <SectionTitle icon={Plug} title="MCP 服务器详情" action={<button type="button" className={button} disabled={locked} onClick={onBack}><ArrowLeft size={14} aria-hidden="true" /> 返回列表</button>} />
      {error && <p role="alert" className={`mb-3 ${errorStyle}`}>{error}</p>}
      {notice && <p role="status" className="mb-3 text-sm text-emerald-600 dark:text-emerald-400">{notice}</p>}
      {(!detail || !server) && (error
        ? <button type="button" className={button} onClick={() => setRevision((value) => value + 1)}>重试</button>
        : <p role="status" className="text-sm text-muted-foreground">正在加载 {name}…</p>)}
      {detail && server && (
        <div className="space-y-5 break-words [overflow-wrap:anywhere]">
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <h3 className="text-base font-semibold">{server.display_name || server.name}</h3>
              <ServerStatus server={server} />
              <Badge className="bg-muted/30 text-muted-foreground">{transportName(server)}</Badge>
            </div>
            <p className="text-sm text-muted-foreground">{server.description}</p>
            <div className="space-y-1 text-xs text-muted-foreground">
              {managedByPlugin && <p>由插件 <strong className="text-foreground">{server.plugin_name}</strong> 管理</p>}
              <p><code>{http ? detail.config.url : detail.config.command}</code></p>
              <p>{server.tool_count} 个工具{server.refreshed_at && ` · ${new Date(server.refreshed_at).toLocaleString()}`}</p>
            </div>
            {server.last_error && <p className="rounded-lg bg-amber-500/10 p-2.5 text-xs text-amber-700 dark:text-amber-400">{server.last_error}</p>}
          </div>
          <div className="flex flex-wrap gap-2">
            <button type="button" className={primary} disabled={locked || !server.enabled} onClick={() => void act({ action: 'refresh', name })}><RefreshCw size={14} aria-hidden="true" /> {busy === 'refresh' ? '正在连接…' : '刷新工具'}</button>
            {!managedByPlugin && (
              <>
                <button type="button" className={button} disabled={locked} onClick={() => onEdit(detail)}>编辑配置</button>
                <button type="button" className={button} disabled={locked} onClick={() => void act({ action: server.enabled ? 'disable' : 'enable', name })}>{server.enabled ? '停用' : '启用'}</button>
                <button type="button" className={`${button} ${destructive}`} disabled={locked} onClick={() => { if (window.confirm(`移除 MCP 服务器 ${name}？`)) void act({ action: 'remove', name }); }}>移除</button>
              </>
            )}
          </div>
          {tools !== null && (
            <section className="space-y-2 border-t border-border/60 pt-4" aria-label="MCP 工具">
              <h3 className="text-sm font-semibold">已发现的工具（{tools.length}）</h3>
              {tools.length === 0 && <p className="text-xs text-muted-foreground">服务器当前未公开工具。</p>}
              {!!tools.length && <ul className="max-h-72 space-y-2 overflow-y-auto">{tools.map((tool) => (
                <li key={tool.qualified_name} className="rounded-lg border border-border/60 px-3 py-2 text-xs">
                  <code className="font-semibold">{tool.qualified_name}</code>
                  {tool.description && <p className="mt-1 text-muted-foreground">{tool.description}</p>}
                </li>
              ))}</ul>}
            </section>
          )}
          {http && (
            <section className="space-y-3 border-t border-border/60 pt-4" aria-label="OAuth 授权">
              <h3 className="text-sm font-semibold">OAuth 授权</h3>
              <div className="flex flex-wrap gap-2">
                <button type="button" className={button} disabled={locked || !server.enabled} onClick={() => void act({ action: 'authorize', name })}>{busy === 'authorize' ? '正在准备…' : '开始授权'}</button>
                <button type="button" className={button} disabled={locked} onClick={() => { if (window.confirm(`清除 ${name} 已保存的 OAuth 授权？`)) void act({ action: 'auth_clear', name }); }}>清除授权</button>
              </div>
              {!!options.length && (
                <div className="space-y-2">
                  <p className="text-xs text-muted-foreground">选择 OAuth 回调方式</p>
                  <div className="flex flex-wrap gap-2">{options.map((option) => <button type="button" disabled={locked} key={option.id} className={button} onClick={() => void act({ action: 'authorize', name, callback_id: option.id })}>{option.label}</button>)}</div>
                </div>
              )}
              {authorization && (
                <div className="flex flex-wrap items-center gap-2">
                  <a className={primary} href={authorization.url} target="_blank" rel="noopener noreferrer">打开授权页面 <ExternalLink size={13} aria-hidden="true" /></a>
                  {authorization.expiresAt && <span className="text-xs text-muted-foreground">{new Date(authorization.expiresAt).toLocaleTimeString()} 过期</span>}
                </div>
              )}
            </section>
          )}
          <ServerEnvironment name={name} disabled={locked} />
        </div>
      )}
    </>
  );
}

function ServerEnvironment({ name, disabled }: { name: string; disabled: boolean }) {
  const [items, setItems] = useState<MCPEnvItem[] | null>(null);
  const [revision, setRevision] = useState(0);
  const [key, setKey] = useState('');
  const [value, setValue] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  useEffect(() => {
    const controller = new AbortController();
    setError('');
    api.manageMCP({ action: 'env_list', name }, controller.signal)
      .then((response) => setItems(response.items ?? []))
      .catch((err: Error) => { if (!controller.signal.aborted) setError(err.message); });
    return () => controller.abort();
  }, [name, revision]);

  const write = async (request: MCPAction) => {
    if (busy || disabled) return;
    setBusy(true);
    setError('');
    setNotice('');
    try {
      await api.manageMCP(request);
      if (request.action === 'env_set') {
        setKey('');
        setValue('');
      }
      setNotice(request.action === 'env_unset' ? '环境变量已移除。刷新工具以重新连接。' : '环境变量已保存。刷新工具以重新连接。');
      setRevision((value) => value + 1);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const save = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (key.trim()) void write({ action: 'env_set', name, key: key.trim(), value });
  };

  return (
    <section aria-label="环境变量" className="space-y-3 border-t border-border/60 pt-4">
      <h3 className="text-sm font-semibold">环境变量</h3>
      {error && <div role="alert" className={errorStyle}>{error} <button type="button" className="underline" onClick={() => setRevision((value) => value + 1)}>重试读取</button></div>}
      {notice && <p role="status" className="text-xs text-emerald-600 dark:text-emerald-400">{notice}</p>}
      {items === null && !error && <p role="status" className="text-xs text-muted-foreground">正在加载环境变量…</p>}
      {items?.length === 0 && <p className="text-xs text-muted-foreground">尚未设置隔离环境变量。</p>}
      {!!items?.length && (
        <ul className="space-y-2">{items.map((item) => (
          <li key={item.key} className="flex flex-wrap items-center gap-2 text-xs">
            <code className="min-w-0 flex-1">{item.key}</code>
            <span className="text-muted-foreground">{item.configured ? '已设置' : '空值'}</span>
            <button type="button" className={button} disabled={busy || disabled} onClick={() => { setKey(item.key); setValue(''); }}>修改</button>
            <button type="button" aria-label={`移除变量 ${item.key}`} className={`${button} ${destructive}`} disabled={busy || disabled} onClick={() => { if (window.confirm(`移除环境变量 ${item.key}？`)) void write({ action: 'env_unset', name, key: item.key }); }}>移除</button>
          </li>
        ))}</ul>
      )}
      <form onSubmit={save}>
        <fieldset disabled={busy || disabled} className="grid min-w-0 items-end gap-2 sm:grid-cols-[1fr_1fr_auto]">
          <label className="block min-w-0 space-y-1 text-xs font-medium"><span>变量名</span><input className={input} autoComplete="off" spellCheck={false} required value={key} onChange={(event) => setKey(event.target.value)} /></label>
          <label className="block min-w-0 space-y-1 text-xs font-medium"><span>新值</span><input className={input} type="password" autoComplete="new-password" value={value} onChange={(event) => setValue(event.target.value)} /></label>
          <button type="submit" className={button}>{busy ? '正在保存…' : '保存变量'}</button>
        </fieldset>
      </form>
    </section>
  );
}

import { useState, type FormEvent } from 'react';
import { ArrowLeft, Plug } from 'lucide-react';
import { api, type MCPBinding, type MCPConfigAction, type MCPServerDetail, type MCPTransport } from '../api';
import { SectionTitle } from '../ui';
import Dropdown from './Dropdown';

const control = 'glass-control w-full min-w-0 rounded-lg px-3 py-2 font-mono text-sm';

type Draft = {
  name: string;
  description: string;
  transport: MCPTransport;
  url: string;
  command: string;
  args: string;
  cwd: string;
  headers: string;
  environment: string;
  timeout: string;
  enabled: boolean;
};

function bindingText(bindings?: MCPBinding[]): string {
  return (bindings ?? []).map(({ target, variable }) => `${target}=${variable}`).join('\n');
}

function draftFrom(detail?: MCPServerDetail): Draft {
  const config = detail?.config;
  return {
    name: config?.name ?? '',
    description: config?.description ?? '',
    transport: config?.transport ?? 'streamable_http',
    url: config?.url ?? '',
    command: config?.command ?? '',
    args: JSON.stringify(config?.args ?? []),
    cwd: config?.cwd ?? '',
    headers: bindingText(detail?.header_bindings),
    environment: bindingText(detail?.env_bindings),
    timeout: String(config?.timeout_ms ?? 30_000),
    enabled: config?.enabled ?? true,
  };
}

function parseBindings(text: string, http: boolean): Record<string, string> {
  const lines = text.split('\n').map((line) => line.trim()).filter(Boolean);
  const bindings = lines.map((line) => {
    const [target, variable, extra] = line.split('=').map((part) => part.trim());
    if (!target || !variable || extra !== undefined || !/^[A-Z_][A-Z0-9_]*$/i.test(variable)) {
      throw new Error('绑定格式为每行一项，等号右侧填写环境变量名。');
    }
    return [target, variable] as const;
  });
  const names = bindings.map(([target]) => http ? target.toLowerCase() : target);
  if (new Set(names).size !== names.length) throw new Error('绑定的目标名称不能重复。');
  return Object.fromEntries(bindings);
}

function parseArgs(text: string): string[] {
  let value: unknown;
  try {
    value = JSON.parse(text.trim() || '[]');
  } catch {
    throw new Error('启动参数须为 JSON 字符串数组。');
  }
  if (!Array.isArray(value) || value.some((item) => typeof item !== 'string')) {
    throw new Error('启动参数须为 JSON 字符串数组。');
  }
  return value;
}

function configAction(draft: Draft, editing: boolean): MCPConfigAction {
  const name = draft.name.trim();
  const description = draft.description.trim();
  const timeout = Number(draft.timeout);
  if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(name)) throw new Error('名称须以字母或数字开头，最多 64 字符，可包含点、下划线和连字符。');
  if (!description) throw new Error('请填写用途说明。');
  if (!Number.isInteger(timeout) || timeout < 1 || timeout > 300_000) throw new Error('超时须为 1–300,000 毫秒。');
  const request: MCPConfigAction = { action: editing ? 'update' : 'add', name, description, transport: draft.transport, timeout_ms: timeout };
  if (!editing) request.enabled = draft.enabled;
  if (draft.transport === 'streamable_http') {
    const url = draft.url.trim();
    const parsed = URL.canParse(url) ? new URL(url) : null;
    if (!parsed || !['http:', 'https:'].includes(parsed.protocol) || parsed.username || parsed.password || parsed.hash) {
      throw new Error('请输入有效的 HTTP 或 HTTPS 端点地址，凭据通过请求头绑定配置。');
    }
    return { ...request, url, header_env: parseBindings(draft.headers, true) };
  }
  const command = draft.command.trim();
  if (!command) throw new Error('请填写启动命令。');
  return { ...request, command, args: parseArgs(draft.args), cwd: draft.cwd.trim(), env_from_env: parseBindings(draft.environment, false) };
}

export default function MCPServerForm({ detail, onCancel, onSaved }: {
  detail?: MCPServerDetail;
  onCancel: () => void;
  onSaved: (name: string) => void;
}) {
  const [draft, setDraft] = useState(() => draftFrom(detail));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const setField = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft((current) => ({ ...current, [key]: value }));
  const http = draft.transport === 'streamable_http';

  const save = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (busy) return;
    setError('');
    setBusy(true);
    try {
      const request = configAction(draft, !!detail);
      await api.manageMCP(request);
      onSaved(request.name);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <SectionTitle icon={Plug} title={detail ? `编辑 ${detail.server.name}` : '新增 MCP 服务器'} action={
        <button type="button" disabled={busy} onClick={onCancel} className="glass-control inline-flex min-h-9 items-center gap-1.5 rounded-lg px-3 text-xs disabled:opacity-50">
          <ArrowLeft size={14} aria-hidden="true" /> 返回
        </button>
      } />
      <form onSubmit={(event) => void save(event)}>
        <fieldset disabled={busy} className="min-w-0 space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <label className="block space-y-1.5 text-sm font-medium">
              <span>服务器名称</span>
              <input className={control} value={draft.name} onChange={(event) => setField('name', event.target.value)} required readOnly={!!detail} maxLength={64} autoComplete="off" />
            </label>
            <label className="block space-y-1.5 text-sm font-medium">
              <span>传输方式</span>
              <Dropdown
                ariaLabel="传输方式"
                className={control}
                value={draft.transport}
                onChange={(next) => setField('transport', next as MCPTransport)}
                options={[
                  { value: 'streamable_http', label: 'Streamable HTTP' },
                  { value: 'stdio', label: 'stdio' },
                ]}
              />
            </label>
          </div>
          <label className="block space-y-1.5 text-sm font-medium">
            <span>用途说明</span>
            <input className={control} value={draft.description} onChange={(event) => setField('description', event.target.value)} required />
          </label>
          {http ? (
            <label className="block space-y-1.5 text-sm font-medium">
              <span>MCP 端点 URL</span>
              <input type="url" className={control} value={draft.url} onChange={(event) => setField('url', event.target.value)} required placeholder="https://example.com/mcp" autoComplete="off" />
            </label>
          ) : (
            <>
              <label className="block space-y-1.5 text-sm font-medium">
                <span>启动命令</span>
                <input className={control} value={draft.command} onChange={(event) => setField('command', event.target.value)} required autoComplete="off" />
                <span className="block text-xs font-normal text-muted-foreground">命令在 AgentDock 所在设备运行。</span>
              </label>
              <label className="block space-y-1.5 text-sm font-medium">
                <span>启动参数（JSON 字符串数组）</span>
                <textarea rows={2} className={control} value={draft.args} onChange={(event) => setField('args', event.target.value)} spellCheck={false} />
              </label>
              <label className="block space-y-1.5 text-sm font-medium">
                <span>工作目录（可选，绝对路径）</span>
                <input className={control} value={draft.cwd} onChange={(event) => setField('cwd', event.target.value)} autoComplete="off" />
              </label>
            </>
          )}
          <label className="block space-y-1.5 text-sm font-medium">
            <span>{http ? '请求头绑定（可选）' : '环境变量绑定（可选）'}</span>
            <textarea
              rows={2}
              className={control}
              value={http ? draft.headers : draft.environment}
              onChange={(event) => setField(http ? 'headers' : 'environment', event.target.value)}
              placeholder={http ? 'Authorization=MCP_AUTH_HEADER' : 'API_KEY=MCP_API_KEY'}
              spellCheck={false}
            />
            <span className="block text-xs font-normal text-muted-foreground">
              {http ? '每行一项，等号右侧填写变量名。保存后可在服务器详情设置变量值。' : '每行一项，等号右侧引用 Core 进程的变量。也可以在服务器详情直接为子进程设置变量。'}
            </span>
          </label>
          <div className="flex flex-wrap items-end gap-4">
            <label className="block w-44 max-w-full space-y-1.5 text-sm font-medium">
              <span>请求超时（毫秒）</span>
              <input className={control} type="number" min={1} max={300_000} value={draft.timeout} onChange={(event) => setField('timeout', event.target.value)} required />
            </label>
            {!detail && <label className="flex min-h-9 items-center gap-2 text-sm"><input type="checkbox" checked={draft.enabled} onChange={(event) => setField('enabled', event.target.checked)} /> 保存后启用</label>}
          </div>
          {error && <p role="alert" className="break-words text-sm text-red-600 dark:text-red-400">{error}</p>}
          <button type="submit" className="glass-primary min-h-9 rounded-lg px-3 text-sm font-medium text-primary-foreground disabled:opacity-50">{busy ? '正在保存…' : '保存服务器'}</button>
        </fieldset>
      </form>
    </>
  );
}

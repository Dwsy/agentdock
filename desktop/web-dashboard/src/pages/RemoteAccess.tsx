import { useCallback, useEffect, useRef, useState } from 'react';
import {
  KeyRound, Link2, Cloud, RefreshCw, Save, RotateCw, CheckCircle2,
  AlertTriangle, Shuffle, Copy, Server, Star, Trash2,
} from 'lucide-react';
import { api, nexusLinks, type NexusLink, type RemoteAccess } from '../api';
import { Panel, SectionTitle } from '../ui';
import Dropdown from '../components/Dropdown';

/** 32 字节随机 hex，与桌面安装器生成的 token 形态一致。 */
function randomToken(): string {
  const bytes = new Uint8Array(32);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

function StatusChip({ ok, text }: { ok: boolean; text: string }) {
  return (
    <span className={`rounded px-2 py-0.5 text-[11px] ${ok ? 'bg-emerald-500/15 text-emerald-500' : 'bg-red-500/10 text-red-500'}`}>
      {text}
    </span>
  );
}

type LinkTone = 'ok' | 'warn' | 'off' | 'unknown';

const linkToneCls: Record<LinkTone, string> = {
  ok: 'bg-emerald-500/15 text-emerald-500',
  warn: 'bg-amber-500/15 text-amber-500',
  off: 'bg-red-500/10 text-red-500',
  unknown: 'bg-muted/40 text-muted-foreground',
};

function LinkChip({ tone, text, title }: { tone: LinkTone; text: string; title?: string }) {
  return (
    <span title={title} className={`shrink-0 rounded px-2 py-0.5 text-[11px] ${linkToneCls[tone]}`}>
      {text}
    </span>
  );
}

/**
 * 连接状态由三个量推出：已连接 = 桥接握手成功；离线 = 设备凭据不在本机，
 * 必然连不上；未连接 = 凭据在位但桥接还没握手。契约只给 connected 一个布尔量，
 * 「离线」与「未连接」的区分就落在 device_token_stored 上。
 * 旧 Core 归一化出的条目没有 connected 语义，标为「状态未知」。
 */
function linkState(entry: NexusLink): { tone: LinkTone; text: string; title?: string } {
  if (!entry.id) return { tone: 'unknown', text: '状态未知', title: '当前 Core 未下发多 Nexus 连接状态' };
  if (entry.connected) return { tone: 'ok', text: '已连接' };
  if (!entry.device_token_stored) return { tone: 'off', text: '离线', title: '设备凭据未存储，无法建立连接' };
  return { tone: 'warn', text: '未连接', title: '桥接尚未握手成功' };
}

/** 列表里一行已配对的 nexus。 */
function NexusRow({
  entry,
  busy,
  onUse,
  onUnpair,
  copyText,
}: {
  entry: NexusLink;
  /** `${id}:use` / `${id}:unpair`，用于按钮上的等待态。 */
  busy: string | null;
  onUse: (entry: NexusLink) => void;
  onUnpair: (entry: NexusLink) => void;
  copyText: (text: string) => void;
}) {
  const state = linkState(entry);
  // 昵称为空时用 endpoint 当标题，避免出现无名条目。
  const label = entry.alias?.trim() || entry.endpoint || entry.id;
  const using = busy === `${entry.id}:use`;
  const unpairing = busy === `${entry.id}:unpair`;
  const version = [
    entry.server_edition ? `edition ${entry.server_edition}` : '',
    entry.server_version ? `version ${entry.server_version}` : '',
  ].filter(Boolean).join(' · ');

  return (
    <div className="rounded-lg border border-border/50 bg-card/40 px-3 py-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-xs font-medium">{label}</span>
        {entry.active && (
          <span className="shrink-0 rounded bg-primary/15 px-1.5 py-0.5 text-[10px] text-primary">默认</span>
        )}
        <LinkChip tone={state.tone} text={state.text} title={state.title} />
        <div className="ml-auto flex shrink-0 items-center gap-1.5">
          <button
            onClick={() => onUse(entry)}
            disabled={entry.active || !entry.id || using}
            className="glass-control flex items-center gap-1 rounded-md px-2 py-1 text-[11px] text-muted-foreground hover:text-foreground disabled:opacity-40"
          >
            <Star size={11} /> {using ? '设置中…' : '设为默认'}
          </button>
          <button
            onClick={() => onUnpair(entry)}
            disabled={!entry.id || unpairing}
            className="glass-control flex items-center gap-1 rounded-md px-2 py-1 text-[11px] text-red-500 disabled:opacity-40"
          >
            <Trash2 size={11} /> {unpairing ? '解绑中…' : '解绑'}
          </button>
        </div>
      </div>
      <div className="mt-2 space-y-1 text-[11px] text-muted-foreground">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="shrink-0">endpoint</span>
          <span className="min-w-0 truncate font-mono">{entry.endpoint || '—'}</span>
          {entry.endpoint && (
            <button onClick={() => copyText(entry.endpoint)} className="glass-control shrink-0 rounded p-1" title="复制地址">
              <Copy size={11} />
            </button>
          )}
        </div>
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="shrink-0">node_id</span>
          <span className="min-w-0 truncate font-mono">{entry.node_id || '—'}</span>
        </div>
        {version && <div className="truncate">{version}</div>}
      </div>
    </div>
  );
}

function FieldRow({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border/50 bg-card/40 px-3 py-2.5">
      <div className="min-w-0 flex-1">
        <div className="text-xs font-medium">{label}</div>
        {hint && <div className="mt-0.5 text-[11px] text-muted-foreground">{hint}</div>}
      </div>
      {children}
    </div>
  );
}

const inputCls = 'glass-control w-64 shrink-0 rounded-md px-2 py-1.5 font-mono text-xs outline-none';

export default function RemoteAccessPage() {
  const [state, setState] = useState<RemoteAccess | null>(null);
  const [loading, setLoading] = useState(true);
  const [msg, setMsg] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);
  const [savingToken, setSavingToken] = useState(false);
  const [pairing, setPairing] = useState(false);
  const [applyingTunnel, setApplyingTunnel] = useState(false);
  const [restarting, setRestarting] = useState(false);
  /** 正在执行的 nexus 行操作，格式 `${id}:${action}`。 */
  const [busyLink, setBusyLink] = useState<string | null>(null);

  const [tokenDraft, setTokenDraft] = useState('');
  const [pairEndpoint, setPairEndpoint] = useState('');
  const [pairCode, setPairCode] = useState('');
  const [pairAlias, setPairAlias] = useState('');
  const [deviceName, setDeviceName] = useState('');
  const [tunnelMode, setTunnelMode] = useState('none');
  const [serverUrl, setServerUrl] = useState('');
  const [tunnelToken, setTunnelToken] = useState('');
  const statusRequest = useRef<AbortController | null>(null);
  const links = nexusLinks(state);
  const hasPendingConnection = links.some((entry) => entry.id && entry.device_token_stored && !entry.connected);

  const load = useCallback(async (background = false) => {
    if (background && statusRequest.current) return;
    statusRequest.current?.abort();
    const request = new AbortController();
    statusRequest.current = request;
    if (!background) setLoading(true);
    try {
      const remote = await api.remoteAccess(request.signal);
      if (request.signal.aborted) return;
      setState(remote);
      if (!background) {
        setTunnelMode(remote.tunnel?.mode ?? 'none');
        if (remote.tunnel?.mode === 'named') {
          const publicURL = remote.tunnel.public_url;
          if (publicURL) setServerUrl((draft) => draft || publicURL);
        }
      }
    } catch (e: any) {
      if (!background && !request.signal.aborted) {
        setMsg({ type: 'err', text: `加载远程访问状态失败：${e?.message || e}` });
      }
    } finally {
      if (statusRequest.current === request) {
        statusRequest.current = null;
        if (!background) setLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    void load();
    return () => statusRequest.current?.abort();
  }, [load]);

  useEffect(() => {
    if (!hasPendingConnection) return;
    const timer = window.setInterval(() => {
      if (!document.hidden) void load(true);
    }, 2_000);
    return () => window.clearInterval(timer);
  }, [hasPendingConnection, load]);

  const saveToken = async () => {
    if (!tokenDraft.trim()) return;
    if (!window.confirm('轮换访问令牌后，旧的 Bearer 调用方会全部失效，确定继续？')) return;
    setSavingToken(true);
    setMsg(null);
    try {
      const r = await api.remoteTokenUpdate(tokenDraft.trim());
      setMsg({ type: 'ok', text: r.restart_hint || '访问令牌已保存。' });
      setTokenDraft('');
    } catch (e: any) {
      setMsg({ type: 'err', text: `保存失败：${e?.message || e}` });
    } finally {
      setSavingToken(false);
    }
  };

  const doPair = async () => {
    setPairing(true);
    setMsg(null);
    try {
      const r = await api.nexusPair(
        pairEndpoint.trim(),
        pairCode.trim(),
        deviceName.trim() || undefined,
        pairAlias.trim() || undefined,
      );
      setMsg({ type: 'ok', text: `已配对到 ${r.endpoint || pairEndpoint}。${r.restart_hint || ''}` });
      setPairCode('');
      await load();
    } catch (e: any) {
      setMsg({ type: 'err', text: `配对失败：${e?.message || e}` });
    } finally {
      setPairing(false);
    }
  };

  const doUse = async (entry: NexusLink) => {
    const label = entry.alias?.trim() || entry.endpoint;
    setBusyLink(`${entry.id}:use`);
    setMsg(null);
    try {
      await api.nexusUse(entry.id);
      setMsg({ type: 'ok', text: `已把 ${label} 设为默认 Nexus。` });
      await load();
    } catch (e: any) {
      setMsg({ type: 'err', text: `设为默认失败：${e?.message || e}` });
    } finally {
      setBusyLink(null);
    }
  };

  const doUnpair = async (entry: NexusLink) => {
    const label = entry.alias?.trim() || entry.endpoint;
    const tail = entry.active ? '解绑后默认 Nexus 会改选其它条目。' : '';
    if (!window.confirm(`解绑 ${label}？该 Nexus 的凭据将从本机移除。${tail}`)) return;
    setBusyLink(`${entry.id}:unpair`);
    setMsg(null);
    try {
      await api.nexusUnpair(entry.id);
      setMsg({ type: 'ok', text: `已解绑 ${label}。` });
      await load();
    } catch (e: any) {
      setMsg({ type: 'err', text: `解绑失败：${e?.message || e}` });
    } finally {
      setBusyLink(null);
    }
  };

  const applyTunnel = async () => {
    setApplyingTunnel(true);
    setMsg(null);
    try {
      const r = await api.tunnelConfigure(tunnelMode, serverUrl.trim(), tunnelToken.trim() || undefined);
      setMsg({ type: 'ok', text: r.restart_hint || 'Tunnel 配置已应用。' });
      setTunnelToken('');
      setTimeout(load, 1500);
    } catch (e: any) {
      setMsg({ type: 'err', text: `应用失败：${e?.message || e}` });
    } finally {
      setApplyingTunnel(false);
    }
  };

  const restart = async () => {
    if (!window.confirm('重启 Core 会中断当前正在运行的任务，确定继续？')) return;
    setRestarting(true);
    setMsg(null);
    try {
      const r = await api.configRestart();
      setMsg({ type: 'ok', text: r.message || 'Core 正在重启' });
      setTimeout(load, 2500);
    } catch (e: any) {
      setMsg({ type: 'err', text: `重启失败：${e?.message || e}` });
    } finally {
      setRestarting(false);
    }
  };

  if (loading && !state) {
    return <div className="flex items-center justify-center py-24 text-muted-foreground"><RefreshCw size={18} className="mr-3 animate-spin" /> 加载远程访问状态…</div>;
  }
  if (!state) {
    return (
      <Panel className="p-8 text-center">
        <AlertTriangle size={28} className="mx-auto text-red-500" />
        <div className="mt-3 text-sm">{msg?.text || '远程访问状态不可用'}</div>
        <button onClick={() => void load()} className="glass-control mt-4 rounded-lg px-4 py-2 text-sm">重试</button>
      </Panel>
    );
  }

  const nexus = state.nexus;
  const tunnel = state.tunnel;
  const copyText = async (text: string) => { try { await navigator.clipboard.writeText(text); } catch { /* 剪贴板被拒绝时静默 */ } };

  return (
    <div className="space-y-5">
      <Panel className="p-5">
        <div className="flex flex-wrap items-start gap-3">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <h2 className="text-base font-semibold">远程访问</h2>
              <StatusChip ok={state.configurable} text={state.configurable ? '本机直连' : '不可写入'} />
            </div>
            <p className="mt-1.5 text-xs text-muted-foreground">
              访问令牌、Nexus 配对与 Cloudflare 隧道均写入本机配置；密钥值不会在此回显。
            </p>
            {state.agentdock_home && <p className="mt-1 font-mono text-[11px] text-muted-foreground/70">{state.agentdock_home}</p>}
          </div>
          <div className="flex gap-2">
            <button onClick={() => void load()} className="glass-control flex items-center gap-1.5 rounded-lg px-3 py-2 text-xs text-muted-foreground hover:text-foreground">
              <RefreshCw size={13} /> 重新加载
            </button>
            <button onClick={restart} disabled={restarting} className="glass-control flex items-center gap-1.5 rounded-lg px-3 py-2 text-xs text-amber-500 disabled:opacity-40">
              <RotateCw size={13} /> {restarting ? '重启中…' : '重启 Core'}
            </button>
          </div>
        </div>
        {msg && (
          <div className={`mt-4 flex items-center gap-2 rounded-lg px-3 py-2 text-xs ${msg.type === 'ok' ? 'bg-emerald-500/10 text-emerald-500' : 'bg-red-500/10 text-red-500'}`}>
            {msg.type === 'ok' ? <CheckCircle2 size={13} /> : <AlertTriangle size={13} />} {msg.text}
          </div>
        )}
      </Panel>

      <div className="grid gap-5 lg:grid-cols-2">
        <Panel className="p-5">
          <SectionTitle icon={KeyRound} title="访问令牌" hint={state.auth_token_configured ? '已配置' : '未配置'} />
          <div className="space-y-2">
            <FieldRow label="AGENTDOCK_AUTH_TOKEN" hint="公网 Tunnel 下必须设置；此页只显示已配置与否，不回显当前值">
              <div className="flex shrink-0 items-center gap-2">
                <StatusChip ok={state.auth_token_configured} text={state.auth_token_configured ? '已配置' : '未配置'} />
              </div>
            </FieldRow>
            <FieldRow label="轮换令牌" hint="至少 16 个字符；留空不改动">
              <div className="flex shrink-0 items-center gap-2">
                <input
                  type="password"
                  value={tokenDraft}
                  onChange={(e) => setTokenDraft(e.target.value)}
                  placeholder="新令牌"
                  className={`${inputCls} w-44`}
                />
                <button
                  onClick={() => setTokenDraft(randomToken())}
                  className="glass-control flex items-center gap-1 rounded-md px-2 py-1.5 text-[11px] text-muted-foreground hover:text-foreground"
                  title="随机生成 64 位 hex"
                >
                  <Shuffle size={12} /> 随机
                </button>
              </div>
            </FieldRow>
            <button
              onClick={saveToken}
              disabled={!state.configurable || savingToken || !tokenDraft.trim()}
              className="glass-primary flex items-center gap-1.5 rounded-lg px-3 py-2 text-xs font-medium text-primary-foreground disabled:opacity-40"
            >
              <Save size={13} /> {savingToken ? '保存中…' : '保存并轮换'}
            </button>
            <p className="text-[11px] text-muted-foreground">新令牌重启 Core 后生效，旧令牌随之失效。</p>
          </div>
        </Panel>

        <Panel className="p-5">
          <SectionTitle icon={Link2} title="Nexus 配对" hint={links.length > 0 ? `已配对 ${links.length} 个` : '未配对'} />
          <div className="space-y-2">
            <FieldRow label="Nexus 地址" hint="自建服务填自己的 Base URL，例如 https://nexus.example.com">
              <input value={pairEndpoint} onChange={(e) => setPairEndpoint(e.target.value)} placeholder="https://…" className={inputCls} />
            </FieldRow>
            <FieldRow label="一次性配对码" hint="服务端生成，用后即焚">
              <input value={pairCode} onChange={(e) => setPairCode(e.target.value)} placeholder="配对码" className={`${inputCls} w-40`} />
            </FieldRow>
            <FieldRow label="昵称（可选）" hint="本地标识这条 Nexus，列表里显示">
              <input value={pairAlias} onChange={(e) => setPairAlias(e.target.value)} placeholder="昵称" className={`${inputCls} w-40`} />
            </FieldRow>
            <FieldRow label="设备名称（可选）" hint="默认使用主机名">
              <input value={deviceName} onChange={(e) => setDeviceName(e.target.value)} placeholder="名称" className={`${inputCls} w-40`} />
            </FieldRow>
            <button
              onClick={doPair}
              disabled={!state.configurable || pairing || !pairEndpoint.trim() || !pairCode.trim()}
              className="glass-primary flex items-center gap-1.5 rounded-lg px-3 py-2 text-xs font-medium text-primary-foreground disabled:opacity-40"
            >
              <Link2 size={13} /> {pairing ? '配对中…' : '配对'}
            </button>
            <p className="text-[11px] text-muted-foreground">
              Core 会在配对后自动连接。再次配对同一地址会更新原条目并设为默认。
            </p>
          </div>
        </Panel>

        <Panel className="p-5 lg:col-span-2">
          <SectionTitle icon={Server} title="已配对 Nexus" hint={links.length > 0 ? `${links.length} 个` : '暂无'} />
          <div className="space-y-2">
            {nexus.error && (
              <div className="flex items-center gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-xs text-red-500">
                <AlertTriangle size={13} /> {nexus.error}
              </div>
            )}
            {links.length === 0 ? (
              <p className="text-[11px] text-muted-foreground">
                Nexus 是设备接入远端控制台（NexusDock）的通道，支持官方或自建服务；在服务端生成一次性配对码后填入下方。
              </p>
            ) : (
              <>
                <div className="space-y-2">
                  {links.map((entry) => (
                    <NexusRow
                      key={entry.id || entry.endpoint}
                      entry={entry}
                      busy={busyLink}
                      onUse={doUse}
                      onUnpair={doUnpair}
                      copyText={copyText}
                    />
                  ))}
                </div>
                <p className="text-[11px] text-muted-foreground">
                  默认 Nexus 承担 recall 记忆、evolution、task 与资源库等后端型功能；凭据文件：{state.nexus_device_identity}
                </p>
                {links.some((entry) => !entry.id) && (
                  <p className="text-[11px] text-muted-foreground">
                    当前 Core 未下发多 Nexus 状态，只能显示默认的那一条。
                  </p>
                )}
              </>
            )}
          </div>
        </Panel>

        <Panel className="p-5 lg:col-span-2">
          <SectionTitle icon={Cloud} title="Cloudflare 隧道" hint={tunnel?.mode ? `当前：${tunnel.mode}` : '状态不可用'} />
          {tunnel_error_block(state.tunnel_error)}
          {tunnel && (
            <div className="mb-3 grid gap-2 sm:grid-cols-2">
              <FieldRow label="运行状态">
                <StatusChip ok={!!tunnel.running} text={tunnel.running ? '运行中' : '未运行'} />
              </FieldRow>
              <FieldRow label="公网地址" hint={tunnel.public_url || '尚未生成'}>
                {tunnel.public_url ? (
                  <div className="flex shrink-0 items-center gap-2">
                    <a href={tunnel.public_url} target="_blank" rel="noreferrer" className="font-mono text-[11px] text-primary hover:underline">{tunnel.public_url}</a>
                    <button onClick={() => copyText(tunnel.public_url || '')} className="glass-control rounded p-1" title="复制地址"><Copy size={11} /></button>
                  </div>
                ) : (
                  <span className="shrink-0 text-[11px] text-muted-foreground">—</span>
                )}
              </FieldRow>
            </div>
          )}
          <div className="space-y-2">
            <FieldRow label="隧道模式" hint="none 仅本地 · quick 临时地址（重启会变）· named 固定域名">
              <Dropdown
                ariaLabel="隧道模式"
                value={tunnelMode}
                onChange={setTunnelMode}
                options={[
                  { value: 'none', label: 'none（仅本地）' },
                  { value: 'quick', label: 'quick（临时隧道）' },
                  { value: 'named', label: 'named（固定域名）' },
                ]}
                className="shrink-0 px-2 py-1.5 text-xs"
              />
            </FieldRow>
            {tunnelMode === 'named' && (
              <>
                <FieldRow label="HTTPS Origin" hint="Named Tunnel 对外的固定地址">
                  <input value={serverUrl} onChange={(e) => setServerUrl(e.target.value)} placeholder="https://agent.example.com" className={inputCls} />
                </FieldRow>
                <FieldRow label="Tunnel Token" hint="Cloudflare 侧创建 Tunnel 后获得的 Token">
                  <input type="password" value={tunnelToken} onChange={(e) => setTunnelToken(e.target.value)} placeholder="ey…" className={inputCls} />
                </FieldRow>
              </>
            )}
            <button
              onClick={applyTunnel}
              disabled={!state.configurable || applyingTunnel || (tunnelMode === 'named' && (!serverUrl.trim() || !tunnelToken.trim()))}
              className="glass-primary flex items-center gap-1.5 rounded-lg px-3 py-2 text-xs font-medium text-primary-foreground disabled:opacity-40"
            >
              <Cloud size={13} /> {applyingTunnel ? '应用中…' : '应用隧道配置'}
            </button>
            <p className="text-[11px] text-muted-foreground">
              none/quick 即时生效；named 会写入 SERVER_URL 与 OAuth 开关，重启 Core 后生效。
            </p>
          </div>
        </Panel>
      </div>
    </div>
  );
}

function tunnel_error_block(error?: string) {
  if (!error) return null;
  return (
    <div className="mb-3 flex items-center gap-2 rounded-lg bg-amber-500/10 px-3 py-2 text-xs text-amber-500">
      <AlertTriangle size={13} /> 隧道状态读取失败：{error}
    </div>
  );
}

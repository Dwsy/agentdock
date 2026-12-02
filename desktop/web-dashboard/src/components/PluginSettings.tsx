import { useEffect, useState, type FormEvent } from 'react';
import { ArrowLeft, ChevronRight, Plus, Puzzle, RefreshCw } from 'lucide-react';
import { api, type PluginDetail, type PluginItem, type PluginReview } from '../api';
import { Badge, EmptyState, Panel, SectionTitle } from '../ui';

const button = 'glass-control inline-flex min-h-9 items-center justify-center gap-1.5 rounded-lg px-3 text-xs font-medium disabled:opacity-50';
const primary = 'glass-primary inline-flex min-h-9 items-center justify-center gap-1.5 rounded-lg px-3 text-xs font-medium text-primary-foreground disabled:opacity-50';
const input = 'glass-control w-full min-w-0 rounded-lg px-3 py-2 font-mono text-sm';

type View = { kind: 'list' } | { kind: 'detail'; name: string } | { kind: 'source'; name?: string };

function Enabled({ value }: { value: boolean }) {
  return <Badge className={value ? 'bg-emerald-500/10 text-emerald-500' : 'bg-muted/20 text-muted-foreground'}>{value ? '已启用' : '已停用'}</Badge>;
}

function Manifest({ plugin }: { plugin: PluginDetail | PluginReview }) {
  return (
    <div className="space-y-3 break-words text-sm [overflow-wrap:anywhere]">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-semibold">{plugin.name}</span>
        {plugin.version && <Badge className="bg-muted/30 text-muted-foreground">{plugin.version}</Badge>}
        {plugin.format && <Badge className="bg-muted/30 text-muted-foreground">{plugin.format}</Badge>}
        {'enabled' in plugin && <Enabled value={plugin.enabled} />}
      </div>
      {plugin.description && <p className="text-muted-foreground">{plugin.description}</p>}
      {plugin.provenance && (
        <dl className="space-y-1 text-xs text-muted-foreground">
          <div><dt className="inline">来源</dt> <dd className="inline font-mono">{plugin.provenance.origin}</dd></div>
          {(plugin.provenance.revision || plugin.provenance.ref) && <div><dt className="inline">版本引用</dt> <dd className="inline font-mono">{plugin.provenance.revision || plugin.provenance.ref}</dd></div>}
          {plugin.provenance.subdir && <div><dt className="inline">子目录</dt> <dd className="inline font-mono">{plugin.provenance.subdir}</dd></div>}
        </dl>
      )}
      {!!plugin.skills?.length && (
        <div>
          <h3 className="text-xs font-semibold">Skill</h3>
          <ul className="mt-1 space-y-1 text-xs text-muted-foreground">
            {plugin.skills.map((skill) => <li key={skill.path}><span className="font-medium text-foreground">{skill.name}</span> <code>{skill.path}</code></li>)}
          </ul>
        </div>
      )}
      {!!plugin.mcp?.length && (
        <div>
          <h3 className="text-xs font-semibold">MCP 服务器</h3>
          <ul className="mt-1 space-y-2 text-xs text-muted-foreground">
            {plugin.mcp.map((server) => (
              <li key={server.runtime_name} className="rounded-lg border border-border/60 px-3 py-2">
                <div><span className="font-medium text-foreground">{server.name}</span> · {server.transport === 'stdio' ? 'stdio' : 'Streamable HTTP'}</div>
                {(server.url || server.command) && <div className="mt-1 font-mono">{server.url || server.command}</div>}
                {server.cwd && <div className="mt-1">工作目录 <code>{server.cwd}</code></div>}
                {!!server.environment_names?.length && <div className="mt-1">环境变量 <code>{server.environment_names.join(', ')}</code></div>}
                {!!server.header_names?.length && <div className="mt-1">请求头 <code>{server.header_names.join(', ')}</code></div>}
              </li>
            ))}
          </ul>
        </div>
      )}
      {!!plugin.executables?.length && (
        <div>
          <h3 className="text-xs font-semibold">可执行文件</h3>
          <ul className="mt-1 space-y-1 font-mono text-xs text-muted-foreground">
            {plugin.executables.map((path) => <li key={path}>{path}</li>)}
          </ul>
        </div>
      )}
      {!!plugin.warnings?.length && <ul className="space-y-1 rounded-lg bg-amber-500/10 p-3 text-xs text-amber-600 dark:text-amber-400">{plugin.warnings.map((warning, i) => <li key={i}>{warning}</li>)}</ul>}
      {'issues' in plugin && !!plugin.issues?.length && <ul role="alert" className="space-y-1 rounded-lg bg-red-500/10 p-3 text-xs text-red-600 dark:text-red-400">{plugin.issues.map((issue, i) => <li key={i}>{issue}</li>)}</ul>}
    </div>
  );
}

export default function PluginSettings() {
  const [plugins, setPlugins] = useState<PluginItem[] | null>(null);
  const [listError, setListError] = useState('');
  const [revision, setRevision] = useState(0);
  const [view, setView] = useState<View>({ kind: 'list' });
  const [notice, setNotice] = useState('');
  const reload = () => setRevision((value) => value + 1);

  useEffect(() => {
    const controller = new AbortController();
    setListError('');
    api.plugins(controller.signal)
      .then((data) => setPlugins(data.plugins ?? []))
      .catch((error: Error) => { if (!controller.signal.aborted) setListError(error.message); });
    return () => controller.abort();
  }, [revision]);

  const back = () => setView({ kind: 'list' });

  return (
    <Panel className="p-4 sm:p-5">
      {notice && <p role="status" className="mb-4 rounded-lg bg-emerald-500/10 px-3 py-2 text-sm text-emerald-600 dark:text-emerald-400">{notice}</p>}
      {view.kind === 'list' && (
        <>
          <SectionTitle icon={Puzzle} title="插件" action={
            <div className="flex flex-wrap gap-2">
              <button type="button" className={button} onClick={reload}><RefreshCw size={13} aria-hidden="true" /> 刷新</button>
              <button type="button" className={primary} onClick={() => { setNotice(''); setView({ kind: 'source' }); }}><Plus size={14} aria-hidden="true" /> 安装插件</button>
            </div>
          } />
          {listError && <p role="alert" className="mb-3 break-words text-sm text-red-600 dark:text-red-400">加载插件失败。{listError}</p>}
          {plugins === null && !listError && <p role="status" className="py-8 text-center text-sm text-muted-foreground">正在加载插件…</p>}
          {plugins?.length === 0 && <EmptyState icon={Puzzle} title="还没有安装插件" />}
          {!!plugins?.length && (
            <ul className="space-y-2">
              {plugins.map((plugin) => (
                <li key={plugin.name}>
                  <button type="button" className="glass-control flex w-full min-w-0 items-center gap-3 rounded-lg px-3 py-3 text-left" onClick={() => { setNotice(''); setView({ kind: 'detail', name: plugin.name }); }}>
                    <div className="min-w-0 flex-1">
                      <div className="break-all text-sm font-semibold">{plugin.name}</div>
                      <div className="mt-1 text-xs text-muted-foreground">{plugin.version} · {plugin.skill_count} 个 Skill · {plugin.mcp_count} 个 MCP</div>
                    </div>
                    <Enabled value={plugin.enabled} />
                    <ChevronRight size={14} className="shrink-0 text-muted-foreground" aria-hidden="true" />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {view.kind === 'detail' && (
        <PluginDetails
          key={view.name}
          name={view.name}
          onBack={back}
          onUpdate={() => { setNotice(''); setView({ kind: 'source', name: view.name }); }}
          onChange={reload}
          onRemove={() => { setNotice(`已卸载 ${view.name}。`); reload(); back(); }}
        />
      )}
      {view.kind === 'source' && (
        <PluginSource
          name={view.name}
          onCancel={() => setView(view.name ? { kind: 'detail', name: view.name } : { kind: 'list' })}
          onSaved={(name, changed) => {
            setNotice(changed ? `${view.name ? '已更新' : '已安装'} ${name}。` : `${name} 已是当前版本。`);
            reload();
            setView({ kind: 'detail', name });
          }}
        />
      )}
    </Panel>
  );
}

function PluginDetails({ name, onBack, onUpdate, onChange, onRemove }: {
  name: string; onBack: () => void; onUpdate: () => void; onChange: () => void; onRemove: () => void;
}) {
  const [detail, setDetail] = useState<PluginDetail | null>(null);
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [purge, setPurge] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    setError('');
    api.plugin(name, controller.signal)
      .then(({ plugin }) => setDetail(plugin))
      .catch((err: Error) => { if (!controller.signal.aborted) setError(err.message); });
    return () => controller.abort();
  }, [name, revision]);

  const toggle = async () => {
    if (!detail) return;
    setBusy(true);
    setError('');
    try {
      const result = await api.managePlugin({ action: detail.enabled ? 'disable' : 'enable', name });
      setDetail({ ...detail, enabled: result.enabled ?? !detail.enabled });
      onChange();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    setBusy(true);
    setError('');
    try {
      await api.managePlugin({ action: 'remove', name, data_policy: purge ? 'purge' : 'keep' });
      onRemove();
    } catch (err) {
      setError((err as Error).message);
      setBusy(false);
    }
  };

  return (
    <>
      <SectionTitle icon={Puzzle} title="插件详情" action={<button type="button" className={button} disabled={busy} onClick={onBack}><ArrowLeft size={14} aria-hidden="true" /> 返回列表</button>} />
      {error && <p role="alert" className="mb-3 break-words text-sm text-red-600 dark:text-red-400">{error}</p>}
      {!detail && !error && <p role="status" className="text-sm text-muted-foreground">正在加载 {name}…</p>}
      {!detail && error && <button type="button" className={button} onClick={() => setRevision((value) => value + 1)}>重试</button>}
      {detail && <Manifest plugin={detail} />}
      <div className="mt-4 flex flex-wrap gap-2">
        {detail && <button type="button" className={button} disabled={busy || removing} onClick={() => void toggle()}>{detail.enabled ? '停用' : '启用'}</button>}
        <button type="button" className={button} disabled={busy || removing} onClick={onUpdate}>更新插件</button>
        <button type="button" className={`${button} text-red-600 dark:text-red-400`} disabled={busy || removing} onClick={() => { setPurge(false); setRemoving(true); }}>卸载</button>
      </div>
      {removing && (
        <fieldset disabled={busy} className="mt-4 min-w-0 space-y-3 rounded-lg border border-border/60 p-3 text-sm">
          <legend className="px-1 font-medium">卸载 {name}</legend>
          <label className="flex items-start gap-2"><input type="radio" name="plugin-data-policy" checked={!purge} onChange={() => setPurge(false)} className="mt-1" /> 保留插件数据和 MCP 环境变量</label>
          <label className="flex items-start gap-2"><input type="radio" name="plugin-data-policy" checked={purge} onChange={() => setPurge(true)} className="mt-1" /> 永久删除插件数据和 MCP 环境变量</label>
          <div className="flex flex-wrap gap-2">
            <button type="button" className={`${button} text-red-600 dark:text-red-400`} onClick={() => void remove()}>{busy ? '正在卸载…' : '确认卸载'}</button>
            <button type="button" className={button} onClick={() => setRemoving(false)}>取消</button>
          </div>
        </fieldset>
      )}
    </>
  );
}

function PluginSource({ name, onCancel, onSaved }: { name?: string; onCancel: () => void; onSaved: (name: string, changed: boolean) => void }) {
  const [source, setSource] = useState('');
  const [review, setReview] = useState<PluginReview | null>(null);
  const [enabled, setEnabled] = useState(true);
  const [busy, setBusy] = useState<'validate' | 'apply' | null>(null);
  const [error, setError] = useState('');
  const mismatch = review?.valid && name !== undefined && name !== review.name;

  const validate = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!source.trim() || busy) return;
    setReview(null);
    setError('');
    setBusy('validate');
    try {
      const result = await api.managePlugin({ action: 'validate', source: source.trim() });
      if (!result.review) throw new Error('Core 未返回插件审核报告。');
      setReview(result.review);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  };

  const apply = async () => {
    if (!review?.valid || !review.review_token || !review.name || mismatch || busy) return;
    setError('');
    setBusy('apply');
    const candidate = { source: source.trim(), review_token: review.review_token };
    try {
      const result = await api.managePlugin(name ? { action: 'update', ...candidate } : { action: 'install', enabled, ...candidate });
      onSaved(result.name || review.name, result.changed !== false);
    } catch (err) {
      setError((err as Error).message);
      setReview(null);
      setBusy(null);
    }
  };

  return (
    <>
      <SectionTitle icon={Puzzle} title={name ? `更新 ${name}` : '安装插件'} action={<button type="button" className={button} disabled={!!busy} onClick={onCancel}><ArrowLeft size={14} aria-hidden="true" /> 返回</button>} />
      <form onSubmit={(event) => void validate(event)} className="space-y-3">
        <label className="block space-y-1.5 text-sm">
          <span className="font-medium">插件目录或 ZIP 路径</span>
          <input required autoComplete="off" disabled={!!busy} value={source} onChange={(event) => { setSource(event.target.value); setReview(null); setError(''); }} className={input} placeholder="plugins/example.zip" aria-describedby="plugin-source-hint" />
        </label>
        <p id="plugin-source-hint" className="text-xs text-muted-foreground">填写 AgentDock 所在设备的工作区路径。相对路径从工作区解析。</p>
        <button type="submit" className={review ? button : primary} disabled={!!busy || !source.trim()}>{busy === 'validate' ? '正在审核…' : '审核插件'}</button>
      </form>
      {error && <p role="alert" className="mt-3 break-words text-sm text-red-600 dark:text-red-400">{error}</p>}
      {review && (
        <section aria-label="插件审核报告" className="mt-4 space-y-3 rounded-xl border border-border/60 p-3 sm:p-4">
          <h3 className="text-sm font-semibold">{review.valid ? '审核报告' : '审核未通过'}</h3>
          <Manifest plugin={review} />
          {mismatch && <p role="alert" className="text-sm text-red-600 dark:text-red-400">候选插件 {review.name} 与待更新插件 {name} 不匹配。</p>}
          {review.valid && review.review_token && !mismatch && (
            <div className="flex flex-wrap items-center gap-3">
              {!name && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={enabled} disabled={!!busy} onChange={(event) => setEnabled(event.target.checked)} /> 安装后启用</label>}
              <button type="button" className={primary} disabled={!!busy} onClick={() => void apply()}>{busy === 'apply' ? '正在保存…' : name ? '确认更新' : '确认安装'}</button>
            </div>
          )}
        </section>
      )}
    </>
  );
}

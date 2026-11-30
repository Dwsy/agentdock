import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import {
  AlertTriangle,
  Ban,
  CheckCircle2,
  ClipboardPaste,
  Cpu,
  Download,
  Eraser,
  EyeOff,
  Fingerprint,
  KeyRound,
  Loader2,
  LockKeyhole,
  RefreshCw,
  Server,
  ShieldCheck,
  Trash2,
  Wand2,
  XCircle,
} from 'lucide-react';
import {
  api,
  type MCPServer,
  type PrivacyDownloadState,
  type PrivacyKind,
  type PrivacyMaskResult,
  type PrivacyModelStatus,
  type PrivacyRecord,
  type PrivacySettingsView,
  type PrivacyState,
  type PrivacyUnmaskResult,
  type PrivacyUpdatePayload,
} from '../api';
import { Badge, EmptyState, Panel, SectionTitle, relTime } from '../ui';
import Modal from '../components/Modal';
import { usePersistedState } from '../lib/usePersistedState';

/** 服务端阈值下限（guard.Floor），低于它的值会被设置校验拒绝。 */
const THRESHOLD_MIN = 0.5;
const THRESHOLD_FLOOR = 1;
const THRESHOLD_DEFAULT = 0.8;
const PREVIEW_TIMEOUT_MS = 90_000;

const moment = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
});

/** 服务端时间一律按本地时间显示；无法解析时明确显示「-」。 */
function when(iso?: string): string {
  if (!iso) return '-';
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '-' : moment.format(d);
}

function isTimeout(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError';
}

/** 遮罩预览的等待时间较长，给出可读的提示而不是裸露的 AbortError。 */
function errText(err: unknown): string {
  if (isTimeout(err)) return `本地模型推理超时（超过 ${PREVIEW_TIMEOUT_MS / 1000} 秒）。可以改用更短的文本再试。`;
  return err instanceof Error ? err.message : String(err);
}

export default function PrivacyPage() {
  const [state, setState] = useState<PrivacyState | null>(null);
  const [records, setRecords] = useState<PrivacyRecord[] | null>(null);
  const [servers, setServers] = useState<MCPServer[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const loadAll = useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    try {
      const next = await api.privacy();
      setState(next);
      // 隐私未配置时，记录与 MCP 列表都取不到，不必再打两枪。
      if (!next.available) {
        setRecords([]);
        setServers([]);
        return;
      }
      const [recs, mcps] = await Promise.allSettled([api.privacyRecords(), api.mcp()]);
      setRecords(recs.status === 'fulfilled' ? recs.value.records : []);
      setServers(mcps.status === 'fulfilled' ? mcps.value.servers : []);
    } catch (err) {
      setLoadError(errText(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  // 下载在 Core 里跑，页面只是看进度：每当总览说还在下载，就每秒再取一次，
  // 下载结束后把记录一起刷新一遍（新下载的模型马上可以用）。
  const downloading = Boolean(state?.download?.running);
  useEffect(() => {
    if (!downloading) return;
    const timer = setInterval(() => {
      void api
        .privacy()
        .then((next) => {
          setState(next);
          if (!next.download?.running) void loadAll();
        })
        .catch(() => {
          /* 轮询失败不打断页面，下一拍再试 */
        });
    }, 1000);
    return () => clearInterval(timer);
  }, [downloading, loadAll]);

  /** 所有写操作都走这里：统一的忙碌键、错误与成功提示。 */
  const run = useCallback(
    async (key: string, fn: () => Promise<void>, done?: string) => {
      setBusy(key);
      setActionError(null);
      setNotice(null);
      try {
        await fn();
        if (done) setNotice(done);
      } catch (err) {
        setActionError(errText(err));
      } finally {
        setBusy(null);
      }
    },
    [],
  );

  const update = useCallback(
    (payload: PrivacyUpdatePayload, done?: string) =>
      run(
        'update',
        async () => {
          const res = await api.privacyUpdate(payload);
          setState((cur) => (cur ? { ...cur, enabled: res.enabled, settings: res.settings, model: res.model } : cur));
        },
        done,
      ),
    [run],
  );

  const toggleEnabled = (enabled: boolean) =>
    update({ enabled }, enabled ? '脱敏已开启。' : '脱敏已关闭，请求内容不再脱敏，请确认这是你要的。');

  const toggleKind = (kind: PrivacyKind, enabled: boolean) => {
    if (!state?.settings) return;
    void update({ kinds: { [kind.name]: enabled } }, `${kind.label}已${enabled ? '开启' : '关闭'}脱敏。`);
  };

  const setServerOptOut = (server: string, optOut: boolean) => {
    if (!state?.settings) return;
    const next: Record<string, boolean> = {};
    for (const [name, off] of Object.entries(state.settings.server_opt_out ?? {})) {
      if (off && name !== server) next[name] = true;
    }
    if (optOut) next[server] = true;
    void update(
      { serverOptOut: next },
      optOut ? `${server} 已设为不脱敏。` : `${server} 恢复脱敏。`,
    );
  };

  const rotating = busy === 'rotate';
  const rotatingStatus = busy === 'rotate' && !state?.keyring;

  if (loading && !state) {
    return (
      <div className="flex items-center justify-center py-24 text-muted-foreground">
        <Loader2 size={18} className="mr-3 animate-spin" /> 正在读取隐私配置…
      </div>
    );
  }

  if (!state) {
    return (
      <Panel className="p-8 text-center">
        <AlertTriangle size={28} className="mx-auto text-red-500" />
        <div className="mt-3 text-sm">{loadError || '隐私配置不可用'}</div>
        <button onClick={() => void loadAll()} className="u-press glass-control mt-4 rounded-lg px-4 py-2 text-sm">
          重试
        </button>
      </Panel>
    );
  }

  if (!state.available) {
    return (
      <div className="space-y-4">
        <Banner tone="amber" icon={EyeOff} title="隐私脱敏当前不可用">
          脱敏依赖手动推理通道。请先在「配置」中启用手动推理桥接，再回到本页调整脱敏设置。
        </Banner>
        <Panel className="p-6">
          <EmptyState icon={LockKeyhole} title="手动推理通道未启用" hint="脱敏的本地模型与密钥都挂在该通道上。" />
        </Panel>
      </div>
    );
  }

  const settings = state.settings as PrivacySettingsView;
  const model = state.model as PrivacyModelStatus;
  const enabled = settings.enabled;
  const personal = settings.kinds.filter((k) => k.group !== 'secret');
  const secret = settings.kinds.filter((k) => k.group === 'secret');
  const modelReady = model.installed && !model.error;

  return (
    <div className="space-y-4">
      {actionError && (
        <Banner tone="red" icon={AlertTriangle} title="操作失败" onClose={() => setActionError(null)}>
          {actionError}
        </Banner>
      )}
      {notice && (
        <Banner tone="green" icon={CheckCircle2} title={notice} onClose={() => setNotice(null)} />
      )}

      {!modelReady && (
        <Banner tone="amber" icon={Cpu} title="本地模型未就位，脱敏暂时无法执行">
          开启脱敏后请求会<strong className="mx-1 font-semibold">失败关闭</strong>
          ，而不是把明文发出去。装好模型文件后即可恢复。可在下方「本地模型」一节查看缺失的文件。
        </Banner>
      )}

      <MasterSwitch enabled={enabled} modelReady={modelReady} busy={busy === 'update'} onToggle={toggleEnabled} />

      <KeyringSection
        state={state}
        rotating={rotating}
        rotatingStatus={rotatingStatus}
        onRotate={() => void rotateKey(run, setState)}
      />

      <div className="grid gap-4 xl:grid-cols-2">
        <Panel className="p-5">
          <SectionTitle
            icon={Fingerprint}
            title="检测种类"
            hint={`已开启 ${settings.kinds.filter((k) => k.enabled).length} / ${settings.kinds.length}`}
          />
          <p className="mb-3 text-xs text-muted-foreground">
            关闭某一种类后，模型即使识别到这类值也不会脱敏。名称与分组由服务端下发。
          </p>
          <div className="space-y-4">
            <KindGroup
              title="个人信息"
              hint="身份、联系方式与地址类"
              kinds={personal}
              disabled={busy === 'update'}
              onToggle={toggleKind}
            />
            <KindGroup
              title="密钥与凭据"
              hint="密码、Token 等敏感字符串"
              kinds={secret}
              disabled={busy === 'update'}
              onToggle={toggleKind}
            />
          </div>
        </Panel>

        <div className="space-y-4">
          <IgnoreTermsSection
            terms={settings.ignore_terms ?? []}
            busy={busy === 'update'}
            onSave={(terms) => update({ ignoreTerms: terms }, '从不脱敏列表已保存。')}
          />
          <ThresholdSection
            value={settings.threshold}
            busy={busy === 'update'}
            onSave={(threshold) => update({ threshold }, `阈值已保存为 ${threshold.toFixed(2)}。`)}
          />
        </div>
      </div>

      <ServerOptOutSection
        servers={servers}
        optOut={settings.server_opt_out ?? {}}
        busy={busy === 'update'}
        onToggle={setServerOptOut}
      />

      <ModelSection
        model={model}
        download={state.download}
        busy={busy === 'update' || busy === 'model' || busy === 'download'}
        onSave={(dir) => update({ modelDir: dir }, '模型目录已保存，状态已重新检测。')}
        onRefresh={() => run('model', async () => {
          const next = await api.privacy();
          setState(next);
        }, '模型状态已刷新。')}
        onDownload={() => run('download', async () => {
          await api.privacyDownload();
          const next = await api.privacy();
          setState(next);
        }, '下载已开始，进度会自动刷新。')}
        onCancelDownload={() => run('download', async () => {
          await api.privacyDownloadCancel();
          const next = await api.privacy();
          setState(next);
        }, '下载已停止，已下载的文件会保留。')}
      />

      <PreviewTool modelReady={modelReady} enabled={enabled} />

      <RecordsSection
        records={records}
        recordsCount={state.records ?? 0}
        clearing={busy === 'clear'}
        onClear={() =>
          void run(
            'clear',
            async () => {
              await api.privacyClearRecords();
              setRecords([]);
              setState((cur) => (cur ? { ...cur, records: 0 } : cur));
            },
            '脱敏记录已清空。会话映射不受影响，旧占位符仍可还原。',
          )
        }
      />
    </div>
  );
}

/** 轮换后重新拉一次总览，保证记录数与模型状态同步。 */
async function rotateKey(
  run: (key: string, fn: () => Promise<void>, done?: string) => Promise<void>,
  setState: (next: (cur: PrivacyState | null) => PrivacyState | null) => void,
) {
  await run(
    'rotate',
    async () => {
      const res = await api.privacyRotate();
      setState((cur) => (cur && res.keyring ? { ...cur, keyring: res.keyring, keyring_error: undefined } : cur));
    },
    '全局密钥已轮换。旧密钥仍在保留期内，旧占位符可继续还原。',
  );
}

/* ---------------- 横幅 ---------------- */

function Banner({
  tone,
  icon: Icon,
  title,
  children,
  onClose,
}: {
  tone: 'red' | 'amber' | 'green';
  icon: typeof AlertTriangle;
  title: string;
  children?: ReactNode;
  onClose?: () => void;
}) {
  const toneClass = {
    red: 'border-red-500/30 bg-red-500/10 text-red-500',
    amber: 'border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-500',
    green: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-500',
  }[tone];
  return (
    <Panel className={`border p-4 ${toneClass}`}>
      <div className="flex items-start gap-2.5">
        <Icon size={16} className="mt-0.5 shrink-0" />
        <div className="min-w-0 flex-1">
          <div className="text-sm font-semibold">{title}</div>
          {children && <p className="mt-1 text-xs leading-relaxed opacity-90">{children}</p>}
        </div>
        {onClose && (
          <button onClick={onClose} aria-label="关闭提示" className="u-press shrink-0 rounded p-1 opacity-70 hover:opacity-100">
            <XCircle size={14} />
          </button>
        )}
      </div>
    </Panel>
  );
}

/* ---------------- 开关 ---------------- */

function Toggle({
  checked,
  disabled,
  onChange,
  label,
}: {
  checked: boolean;
  disabled?: boolean;
  onChange: (next: boolean) => void;
  label: string;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative h-6 w-11 shrink-0 rounded-full transition-colors disabled:opacity-40 ${
        checked ? 'bg-emerald-500/80' : 'bg-muted'
      }`}
    >
      <span className={`absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-all ${checked ? 'left-[22px]' : 'left-0.5'}`} />
    </button>
  );
}

function MasterSwitch({
  enabled,
  modelReady,
  busy,
  onToggle,
}: {
  enabled: boolean;
  modelReady: boolean;
  busy: boolean;
  onToggle: (next: boolean) => void;
}) {
  return (
    <Panel className="p-5">
      <SectionTitle
        icon={ShieldCheck}
        title="隐私脱敏总开关"
        hint={busy ? '保存中…' : undefined}
        action={
          <div className="flex items-center gap-3">
            <Badge className={enabled ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-500' : 'bg-muted text-muted-foreground'}>
              {enabled ? '已开启' : '已关闭'}
            </Badge>
            <Toggle checked={enabled} disabled={busy} onChange={onToggle} label="隐私脱敏总开关" />
          </div>
        }
      />

      <div className="mt-3 grid gap-2 sm:grid-cols-2">
        <StatusLine
          ok={enabled}
          okText="新请求会先脱敏再出网"
          badText="请求以原文发出，不做任何脱敏"
          label="生效状态"
        />
        <StatusLine
          ok={modelReady}
          okText="本地模型已就位"
          badText="本地模型不可用，开启后请求会被拒绝"
          label="本地模型"
        />
      </div>

      <div className="mt-4 flex items-start gap-2 rounded-lg border border-border/50 bg-card/40 px-3 py-2.5 text-xs text-muted-foreground">
        <LockKeyhole size={13} className="mt-0.5 shrink-0 text-amber-500" />
        <span>
          <strong className="font-semibold text-foreground">失败即关闭。</strong>{' '}
          脱敏开启后，任何一步无法完成（模型缺失、密钥读不到、推理出错）都会让请求直接失败，而不是退回明文发送。
          原始值只存在于本机加密会话里，不会进入日志与脱敏记录。
        </span>
      </div>
    </Panel>
  );
}

function StatusLine({ ok, okText, badText, label }: { ok: boolean; okText: string; badText: string; label: string }) {
  return (
    <div className="flex items-center gap-2 rounded-lg border border-border/50 bg-card/40 px-3 py-2">
      {ok ? (
        <CheckCircle2 size={14} className="shrink-0 text-emerald-500" />
      ) : (
        <AlertTriangle size={14} className="shrink-0 text-amber-500" />
      )}
      <span className="shrink-0 text-xs text-muted-foreground">{label}</span>
      <span className="min-w-0 flex-1 truncate text-xs">{ok ? okText : badText}</span>
    </div>
  );
}

/* ---------------- 密钥 ---------------- */

function KeyringSection({
  state,
  rotating,
  rotatingStatus,
  onRotate,
}: {
  state: PrivacyState;
  rotating: boolean;
  rotatingStatus: boolean;
  onRotate: () => void;
}) {
  const [confirmOpen, setConfirmOpen] = useState(false);
  const ring = state.keyring;

  return (
    <Panel className="p-5">
      <SectionTitle
        icon={KeyRound}
        title="全局密钥"
        hint="占位符由它签发，旧密钥保留期内仍可还原"
        action={
          <button
            onClick={() => setConfirmOpen(true)}
            disabled={rotating || rotatingStatus || !ring}
            className="u-press glass-control flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium disabled:opacity-40"
            title={ring ? '立即轮换全局密钥' : '密钥不可用，无法轮换'}
          >
            {rotating || rotatingStatus ? <Loader2 size={13} className="animate-spin" /> : <RefreshCw size={13} />}
            {rotating || rotatingStatus ? '轮换中…' : '轮换密钥'}
          </button>
        }
      />

      {state.keyring_error ? (
        <div className="flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2.5 text-xs text-red-500">
          <AlertTriangle size={13} className="mt-0.5 shrink-0" />
          <span>密钥环读取失败：{state.keyring_error}。脱敏暂时无法工作，请检查本机密钥文件是否被删除或替换。</span>
        </div>
      ) : !ring ? (
        <div className="text-xs text-muted-foreground">尚无密钥信息。</div>
      ) : (
        <>
          <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
            <Meta label="创建时间" value={when(ring.created_at)} />
            <Meta label="到期时间" value={when(ring.expires_at)} />
            <Meta
              label="剩余天数"
              value={`${ring.days_left} 天`}
              tone={ring.days_left <= 7 ? 'amber' : undefined}
            />
            <Meta label="保留密钥" value={`${ring.retained} / ${ring.max_keys}`} />
          </div>

          <div className="mt-3 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <span>当前密钥</span>
            <code className="rounded bg-muted/40 px-1.5 py-0.5 font-mono text-[11px] text-foreground">{ring.current_id || '-'}</code>
            <span className="text-muted-foreground/60">·</span>
            <span>有效期 {ring.lifetime || '-'}</span>
            {ring.expired && (
              <Badge className="bg-red-500/15 text-red-500">已过期</Badge>
            )}
            {!ring.expired && ring.days_left <= 7 && (
              <Badge className="bg-amber-500/15 text-amber-500">即将到期</Badge>
            )}
          </div>

          {ring.keys && ring.keys.length > 0 && (
            <div className="mt-3">
              <div className="mb-1.5 text-[11px] font-medium text-muted-foreground">
                密钥环（{ring.keys.length} 个，含 {ring.retained} 个保留的旧密钥）
              </div>
              <div className="flex flex-wrap gap-1.5">
                {ring.keys.map((key) => (
                  <span
                    key={key.id}
                    className={`inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 font-mono text-[11px] ${
                      key.current ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-500' : 'bg-muted/50 text-muted-foreground'
                    }`}
                    title={key.current ? `当前密钥，创建于 ${when(key.created_at)}` : `旧密钥，退役于 ${when(key.retired_at)}`}
                  >
                    {key.current && <KeyRound size={10} />}
                    {key.id}
                    {key.retired_at && <span className="opacity-60">退役 {relTime(key.retired_at)}</span>}
                  </span>
                ))}
              </div>
            </div>
          )}

          <p className="mt-3 flex items-start gap-1.5 text-[11px] text-muted-foreground">
            <Ban size={12} className="mt-0.5 shrink-0" />
            轮换后旧密钥仍保留，历史占位符可以继续还原；超出 {ring.max_keys} 个后最早的密钥被丢弃，它签发的占位符将不再可还原。
            同一原文的占位符在不同密钥下不同，因此轮换后同一值会得到新占位符。
          </p>
        </>
      )}

      <Modal open={confirmOpen} onClose={() => setConfirmOpen(false)} title="轮换全局密钥">
        <div className="space-y-3 text-sm">
          <p className="text-xs leading-relaxed text-muted-foreground">
            轮换会立即签发一个新密钥，当前密钥转为保留。此后新的脱敏使用新密钥，旧占位符仍能还原。
            已保存的会话映射不需要任何迁移。
          </p>
          {ring && (
            <div className="rounded-lg border border-border/50 bg-card/40 px-3 py-2 text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">当前密钥</span>
                <code className="font-mono">{ring.current_id || '-'}</code>
              </div>
              <div className="mt-1 flex justify-between gap-2">
                <span className="text-muted-foreground">保留密钥</span>
                <span className="tabular">{ring.retained} / {ring.max_keys}</span>
              </div>
            </div>
          )}
          <div className="flex justify-end gap-2 pt-1">
            <button onClick={() => setConfirmOpen(false)} className="u-press glass-control rounded-lg px-3 py-2 text-xs">
              取消
            </button>
            <button
              onClick={() => {
                setConfirmOpen(false);
                onRotate();
              }}
              disabled={rotating}
              className="u-press glass-primary flex items-center gap-1.5 rounded-lg px-3 py-2 text-xs font-medium text-primary-foreground disabled:opacity-40"
            >
              <RefreshCw size={13} /> 确认轮换
            </button>
          </div>
        </div>
      </Modal>
    </Panel>
  );
}

function Meta({ label, value, tone }: { label: string; value: string; tone?: 'amber' }) {
  return (
    <div className="rounded-lg border border-border/50 bg-card/40 px-3 py-2">
      <div className="text-[11px] text-muted-foreground">{label}</div>
      <div className={`mt-0.5 text-xs font-medium ${tone === 'amber' ? 'text-amber-500' : ''}`}>{value}</div>
    </div>
  );
}

/* ---------------- 种类 ---------------- */

function KindGroup({
  title,
  hint,
  kinds,
  disabled,
  onToggle,
}: {
  title: string;
  hint: string;
  kinds: PrivacyKind[];
  disabled: boolean;
  onToggle: (kind: PrivacyKind, enabled: boolean) => void;
}) {
  if (kinds.length === 0) return null;
  return (
    <div>
      <div className="mb-1.5 flex flex-wrap items-baseline gap-2">
        <span className="text-xs font-medium">{title}</span>
        <span className="text-[11px] text-muted-foreground">{hint}</span>
      </div>
      <div className="space-y-1">
        {kinds.map((kind) => (
          <div
            key={kind.name}
            className="flex items-center gap-3 rounded-lg border border-border/50 bg-card/40 px-3 py-2"
          >
            <div className="min-w-0 flex-1">
              <div className="text-xs font-medium">{kind.label}</div>
              <div className="mt-0.5 font-mono text-[10px] text-muted-foreground/60">{kind.name}</div>
            </div>
            <Toggle
              checked={kind.enabled}
              disabled={disabled}
              onChange={(next) => onToggle(kind, next)}
              label={`${kind.label}脱敏`}
            />
          </div>
        ))}
      </div>
    </div>
  );
}

/* ---------------- 从不脱敏 ---------------- */

function IgnoreTermsSection({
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
    // 一行一个，也接受逗号分隔；去首尾空白并按不区分大小写去重，和落盘规则一致。
    const found = draft.split(/[\n,，]/).map((t) => t.trim()).filter(Boolean);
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
    <Panel className="p-5">
      <SectionTitle icon={Ban} title="从不脱敏" hint={`${terms.length} 个词条`} />
      <p className="mb-3 text-xs text-muted-foreground">
        与命中范围<strong className="mx-0.5 font-semibold">完全一致</strong>的值不脱敏，适合放公司名、内部域名这类误报。
      </p>

      {terms.length > 0 ? (
        <div className="mb-3 flex flex-wrap gap-1.5">
          {terms.map((term) => (
            <span
              key={term}
              className="inline-flex items-center gap-1 rounded-md bg-muted/50 px-2 py-0.5 text-[11px]"
            >
              {term}
              <button
                onClick={() => onSave(terms.filter((t) => t !== term))}
                disabled={busy}
                aria-label={`移除 ${term}`}
                title="移除"
                className="u-press rounded p-0.5 text-muted-foreground hover:text-red-500 disabled:opacity-40"
              >
                <XCircle size={11} />
              </button>
            </span>
          ))}
        </div>
      ) : (
        <div className="mb-3 rounded-lg border border-dashed border-border/60 px-3 py-3 text-center text-[11px] text-muted-foreground">
          还没有词条，所有识别到的值都会脱敏。
        </div>
      )}

      <div className="flex flex-wrap items-start gap-2">
        <textarea
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              add();
            }
          }}
          rows={2}
          placeholder="一行一个，回车或逗号添加"
          className="glass-control min-w-0 flex-1 resize-y rounded-md px-2.5 py-1.5 text-xs outline-none"
        />
        <button
          onClick={add}
          disabled={busy || !draft.trim()}
          className="u-press glass-control rounded-lg px-3 py-2 text-xs font-medium disabled:opacity-40"
        >
          添加
        </button>
      </div>
    </Panel>
  );
}

/* ---------------- 阈值 ---------------- */

function ThresholdSection({ value, busy, onSave }: { value: number; busy: boolean; onSave: (threshold: number) => void }) {
  const initial = Number.isFinite(value) ? value : THRESHOLD_DEFAULT;
  const [draft, setDraft] = useState(initial);

  // 服务端值变化（例如换了一台设备或被其它页面改过）时同步滑块。
  useEffect(() => {
    setDraft(Number.isFinite(value) ? value : THRESHOLD_DEFAULT);
  }, [value]);

  const changed = Math.abs(draft - initial) > 0.0001;
  const label = draft <= THRESHOLD_MIN + 0.0001 ? '最宽松' : draft >= 0.95 - 0.0001 ? '最严格' : '';

  return (
    <Panel className="p-5">
      <SectionTitle
        icon={Cpu}
        title="置信度阈值"
        hint={`当前 ${(Number.isFinite(value) ? value : THRESHOLD_DEFAULT).toFixed(2)}`}
      />
      <p className="mb-3 text-xs text-muted-foreground">
        只有模型置信度达到阈值的命中才会脱敏。阈值越高越保守，漏脱敏风险也越高。
      </p>

      <div className="flex items-center gap-3">
        <input
          type="range"
          min={THRESHOLD_MIN}
          max={THRESHOLD_FLOOR}
          step={0.01}
          value={draft}
          onChange={(e) => setDraft(Number(e.target.value))}
          aria-label="置信度阈值"
          className="h-1.5 min-w-0 flex-1 cursor-pointer appearance-none rounded-full bg-muted accent-emerald-500"
        />
        <span className="tabular w-12 shrink-0 text-right text-sm font-semibold">{draft.toFixed(2)}</span>
      </div>
      <div className="mt-1 flex justify-between text-[10px] text-muted-foreground/70">
        <span>{THRESHOLD_MIN.toFixed(2)} 最宽松</span>
        <span>默认 {THRESHOLD_DEFAULT.toFixed(2)}</span>
        <span>{THRESHOLD_FLOOR.toFixed(2)} 最严格</span>
      </div>

      <div className="mt-3 flex flex-wrap items-center gap-2">
        {label && <Badge className="bg-sky-500/15 text-sky-500">{label}</Badge>}
        {changed && (
          <>
            <Badge className="bg-amber-500/15 text-amber-500">未保存</Badge>
            <button
              onClick={() => setDraft(initial)}
              className="u-press glass-control rounded-lg px-2.5 py-1.5 text-xs"
            >
              撤销
            </button>
            <button
              onClick={() => onSave(Number(draft.toFixed(2)))}
              disabled={busy}
              className="u-press glass-primary rounded-lg px-3 py-1.5 text-xs font-medium text-primary-foreground disabled:opacity-40"
            >
              {busy ? '保存中…' : '保存阈值'}
            </button>
          </>
        )}
      </div>
    </Panel>
  );
}

/* ---------------- MCP 服务器 ---------------- */

function ServerOptOutSection({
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
  const optedOut = Object.entries(optOut).filter(([, off]) => off).map(([name]) => name);
  // 设置里可能留着已经删除的服务器名，单独列出以便清理。
  const known = new Set((servers ?? []).map((s) => s.name));
  const orphans = optedOut.filter((name) => !known.has(name));

  return (
    <Panel className="p-5">
      <SectionTitle
        icon={Server}
        title="按 MCP 服务器跳过脱敏"
        hint={`已跳过 ${optedOut.length} 个`}
      />
      <p className="mb-3 text-xs text-muted-foreground">
        勾选「不脱敏」后，发往该服务器的工具参数保持原文。只对确实需要看到真实值的服务器打开，其余保持脱敏。
      </p>

      {servers === null ? (
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          <Loader2 size={13} className="animate-spin" /> 正在读取 MCP 服务器…
        </div>
      ) : servers.length === 0 && orphans.length === 0 ? (
        <EmptyState icon={Server} title="没有可配置的 MCP 服务器" hint="添加 MCP 服务器后即可在这里单独跳过脱敏。" />
      ) : (
        <div className="max-h-72 space-y-1 overflow-y-auto scrollbar-thin pr-1">
          {servers.map((server) => {
            const off = optOut[server.name] === true;
            return (
              <label
                key={server.name}
                className="flex cursor-pointer items-center gap-3 rounded-lg border border-border/50 bg-card/40 px-3 py-2 hover:bg-card/70"
              >
                <input
                  type="checkbox"
                  checked={off}
                  disabled={busy}
                  onChange={(e) => onToggle(server.name, e.target.checked)}
                  className="h-4 w-4 shrink-0 accent-amber-500 disabled:opacity-40"
                />
                <div className="min-w-0 flex-1">
                  <div className="truncate font-mono text-xs">{server.name}</div>
                  {typeof server.description === 'string' && server.description && (
                    <div className="truncate text-[11px] text-muted-foreground">{server.description}</div>
                  )}
                </div>
                <Badge className={off ? 'bg-amber-500/15 text-amber-500' : 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-500'}>
                  {off ? '不脱敏' : '脱敏'}
                </Badge>
              </label>
            );
          })}
          {orphans.map((name) => (
            <div key={name} className="flex items-center gap-3 rounded-lg border border-dashed border-border/60 px-3 py-2">
              <div className="min-w-0 flex-1">
                <div className="truncate font-mono text-xs text-muted-foreground">{name}</div>
                <div className="text-[11px] text-muted-foreground/70">不在当前 MCP 列表中，仍被标记为不脱敏</div>
              </div>
              <button
                onClick={() => onToggle(name, false)}
                disabled={busy}
                className="u-press glass-control shrink-0 rounded-lg px-2.5 py-1 text-xs disabled:opacity-40"
              >
                移除
              </button>
            </div>
          ))}
        </div>
      )}
    </Panel>
  );
}

/* ---------------- 模型目录 ---------------- */

const PINNED_FILES = ['model_int8.onnx', 'model_int8.onnx_data', 'tokenizer.json'];

function ModelSection({
  model,
  download,
  busy,
  onSave,
  onRefresh,
  onDownload,
  onCancelDownload,
}: {
  model: PrivacyModelStatus;
  download?: PrivacyDownloadState;
  busy: boolean;
  onSave: (dir: string) => void;
  onRefresh: () => void;
  onDownload: () => void;
  onCancelDownload: () => void;
}) {
  const downloading = Boolean(download?.running);
  const pct = download && download.total > 0 ? Math.min(100, (download.done / download.total) * 100) : 0;
  const mb = (n: number) => (n / 1024 / 1024).toFixed(1);
  const [dir, setDir] = useState(model.dir);
  useEffect(() => setDir(model.dir), [model.dir]);
  const changed = dir.trim() !== (model.dir ?? '');

  return (
    <Panel className="p-5">
      <SectionTitle
        icon={Cpu}
        title="本地模型"
        hint={model.installed ? '已就位' : '缺失'}
        action={
          <div className="flex items-center gap-2">
            {downloading ? (
              <button
                onClick={onCancelDownload}
                className="u-press glass-control flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs"
              >
                <XCircle size={13} /> 取消下载
              </button>
            ) : (
              <button
                onClick={onDownload}
                disabled={busy || model.installed}
                title={model.installed ? '模型已就位，无需下载' : undefined}
                className="u-press glass-control flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs disabled:opacity-40"
              >
                <Download size={13} /> {model.installed ? '已下载' : '下载模型'}
              </button>
            )}
            <button
              onClick={onRefresh}
              disabled={busy}
              className="u-press glass-control flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs disabled:opacity-40"
            >
              <RefreshCw size={13} /> 重新检测
            </button>
            <button
              onClick={() => onSave(dir.trim())}
              disabled={busy || !changed}
              className="u-press glass-primary flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium text-primary-foreground disabled:opacity-40"
            >
              {busy ? '保存中…' : '保存目录'}
            </button>
          </div>
        }
      />

      <div className="mb-3 flex flex-wrap items-center gap-2">
        {model.installed ? (
          <Badge className="inline-flex items-center gap-1 bg-emerald-500/15 text-emerald-600 dark:text-emerald-500">
            <CheckCircle2 size={11} /> 模型文件齐全
          </Badge>
        ) : (
          <Badge className="inline-flex items-center gap-1 bg-red-500/15 text-red-500">
            <AlertTriangle size={11} /> 缺少文件
          </Badge>
        )}
        <span className="text-[11px] text-muted-foreground">
          阈值 {model.threshold.toFixed(2)} · 版本{' '}
          <code className="font-mono">{model.revision ? model.revision.slice(0, 12) : '-'}</code>
        </span>
      </div>

      {downloading && (
        <div className="mb-3 rounded-lg border border-border/50 bg-card/40 px-3 py-2">
          <div className="mb-1.5 flex items-center justify-between text-[11px] text-muted-foreground">
            <span>正在下载 AstrLink Guard</span>
            <span className="font-mono">
              {mb(download?.done ?? 0)} / {mb(download?.total ?? 0)} MB
            </span>
          </div>
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
            <div className="h-full rounded-full bg-primary transition-all" style={{ width: `${pct}%` }} />
          </div>
        </div>
      )}
      {!downloading && download?.error && (
        <div className="mb-3 flex items-start gap-2 rounded-lg bg-amber-500/10 px-3 py-2 text-[11px] text-amber-600 dark:text-amber-500">
          <AlertTriangle size={12} className="mt-0.5 shrink-0" />
          <span>上次下载没完成：{download.error}</span>
        </div>
      )}

      <label className="mb-1 block text-[11px] font-medium text-muted-foreground">模型目录</label>
      <div className="flex flex-wrap items-start gap-2">
        <input
          value={dir}
          onChange={(e) => setDir(e.target.value)}
          placeholder="/Users/you/.cache/magpie/astrlink-guard/7216b6a3b897"
          spellCheck={false}
          className="glass-control min-w-0 flex-1 rounded-md px-2.5 py-1.5 font-mono text-xs outline-none"
        />
        {dir && (
          <button
            onClick={() => setDir('')}
            className="u-press glass-control rounded-lg px-2.5 py-1.5 text-xs"
            title="清空后使用默认目录"
          >
            用默认
          </button>
        )}
      </div>
      <p className="mt-1 text-[11px] text-muted-foreground">
        留空时先找 Magpie 已下载的那一份（`~/.cache/magpie/astrlink-guard/`），在 Magpie 里下载过就直接复用；没有才下载到 AgentDock 自己的缓存。填写的必须是绝对路径，保存后立即生效。控制台只做文件大小核对，不会把模型加载进内存。
      </p>

      {model.error && (
        <div className="mt-3 flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-xs text-red-500">
          <AlertTriangle size={13} className="mt-0.5 shrink-0" />
          <span>{model.error}</span>
        </div>
      )}

      <div className="mt-3">
        <div className="mb-1.5 text-[11px] font-medium text-muted-foreground">校验清单</div>
        <div className="space-y-1">
          {PINNED_FILES.map((name) => {
            const missing = (model.missing ?? []).includes(name);
            return (
              <div key={name} className="flex items-center gap-2 rounded-lg border border-border/50 bg-card/40 px-3 py-1.5">
                {missing ? (
                  <XCircle size={13} className="shrink-0 text-red-500" />
                ) : (
                  <CheckCircle2 size={13} className="shrink-0 text-emerald-500" />
                )}
                <code className="min-w-0 flex-1 truncate font-mono text-[11px]">{name}</code>
                <span className={`shrink-0 text-[11px] ${missing ? 'text-red-500' : 'text-muted-foreground'}`}>
                  {missing ? '缺失或大小不符' : '已就位'}
                </span>
              </div>
            );
          })}
        </div>
      </div>
    </Panel>
  );
}

/* ---------------- 手动脱敏 ---------------- */

type PreviewState = {
  masked: PrivacyMaskResult | null;
  unmasked: PrivacyUnmaskResult | null;
};

function PreviewTool({ modelReady, enabled }: { modelReady: boolean; enabled: boolean }) {
  const [tab, setTab] = usePersistedState<'mask' | 'unmask'>('privacy-preview-tab', 'mask');
  const [input, setInput] = useState('');
  const [out, setOut] = useState<PreviewState>({ masked: null, unmasked: null });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // 手动加密：遮罩时把映射写进本机加密存储，之后（含重启、换标签页）还能还原。
  const [persist, setPersist] = useState(true);
  const abortRef = useRef<AbortController | null>(null);

  useEffect(() => () => abortRef.current?.abort(), []);

  const runPreview = async (action: 'mask' | 'unmask') => {
    if (!input.trim()) return;
    // 遮罩依赖本地模型；还原只读本机映射，不受模型是否就位影响。
    if (action === 'mask' && !modelReady) return;
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;
    setBusy(true);
    setError(null);
    setOut({ masked: null, unmasked: null });
    // 再挂一个外部 signal，让「取消」能真正中止这次推理请求。
    try {
      const res = await api.privacyPreview(action, input, ctrl.signal, action === 'mask' && persist);
      if (ctrl.signal.aborted) return;
      if (res.action === 'mask') setOut({ masked: res, unmasked: null });
      else setOut({ masked: null, unmasked: res });
    } catch (err) {
      if (!ctrl.signal.aborted) setError(errText(err));
    } finally {
      if (abortRef.current === ctrl) setBusy(false);
    }
  };

  const cancel = () => {
    abortRef.current?.abort();
    setBusy(false);
    setError('已取消本次推理。');
  };

  const result = tab === 'mask' ? out.masked : out.unmasked;
  const blockedReason = tab === 'mask' && !modelReady
    ? '本地模型未就位，无法执行脱敏预览。请先修复上方的模型文件。'
    : null;

  return (
    <Panel className="p-5">
      <SectionTitle
        icon={Wand2}
        title="手动脱敏"
        hint={tab === 'mask' && persist ? '手动加密：映射保存在本机，可还原' : '只做预览：不写映射、不落记录'}
        action={
          <div className="flex items-center gap-1 rounded-lg bg-muted/40 p-0.5">
            {(['mask', 'unmask'] as const).map((item) => (
              <button
                key={item}
                onClick={() => {
                  setTab(item);
                  setOut({ masked: null, unmasked: null });
                  setError(null);
                }}
                aria-pressed={tab === item}
                className={`u-press rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                  tab === item ? 'glass-chosen text-foreground' : 'text-muted-foreground hover:text-foreground'
                }`}
              >
                {item === 'mask' ? '脱敏' : '还原'}
              </button>
            ))}
          </div>
        }
      />

      <div className="grid gap-4 lg:grid-cols-2">
        <div>
          <label className="mb-1 block text-[11px] font-medium text-muted-foreground">
            {tab === 'mask' ? '粘贴要脱敏的原文' : '粘贴含占位符的文本'}
          </label>
          <textarea
            value={input}
            onChange={(e) => setInput(e.target.value)}
            rows={9}
            spellCheck={false}
            placeholder={
              tab === 'mask'
                ? '例如：我的手机号是 13800000000，邮箱 me@example.com。'
                : '例如：请联系 ⟨AD_PRIVATE_…⟩。'
            }
            className="glass-control w-full resize-y rounded-lg px-3 py-2 font-mono text-xs leading-relaxed outline-none"
          />
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <button
              onClick={() => void runPreview(tab)}
              disabled={busy || !input.trim() || Boolean(blockedReason)}
              className="u-press glass-primary flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium text-primary-foreground disabled:opacity-40"
            >
              {busy ? <Loader2 size={13} className="animate-spin" /> : <Wand2 size={13} />}
              {busy ? '推理中…' : tab === 'mask' ? '开始脱敏' : '开始还原'}
            </button>
            {busy && (
              <button onClick={cancel} className="u-press glass-control rounded-lg px-3 py-1.5 text-xs">
                取消
              </button>
            )}
            <button
              onClick={() => {
                setInput('');
                setOut({ masked: null, unmasked: null });
                setError(null);
              }}
              disabled={!input && !result}
              className="u-press glass-control flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs disabled:opacity-40"
            >
              <Eraser size={13} /> 清空
            </button>
            {tab === 'unmask' && (
              <span className="text-[11px] text-muted-foreground">还原基于本机已保存的会话映射。</span>
            )}
            {tab === 'mask' && (
              <label className="flex cursor-pointer items-center gap-1.5 text-[11px] text-muted-foreground">
                <input
                  type="checkbox"
                  checked={persist}
                  onChange={(e) => setPersist(e.target.checked)}
                  className="size-3.5 accent-current"
                />
                保存映射（手动加密，可还原）
              </label>
            )}
          </div>
          {blockedReason && (
            <div className="mt-2 flex items-start gap-2 rounded-lg bg-amber-500/10 px-3 py-2 text-[11px] text-amber-600 dark:text-amber-500">
              <AlertTriangle size={12} className="mt-0.5 shrink-0" /> {blockedReason}
            </div>
          )}
          {tab === 'mask' && modelReady && !enabled && (
            <div className="mt-2 flex items-start gap-2 rounded-lg bg-muted/40 px-3 py-2 text-[11px] text-muted-foreground">
              <EyeOff size={12} className="mt-0.5 shrink-0" />
              总开关当前关闭。这里的手动预览仍然可用，用于确认配置是否符合预期，但不会影响真实请求。
            </div>
          )}
          {error && (
            <div className="mt-2 flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-[11px] text-red-500">
              <AlertTriangle size={12} className="mt-0.5 shrink-0" /> {error}
            </div>
          )}
        </div>

        <div>
          <label className="mb-1 block text-[11px] font-medium text-muted-foreground">
            {tab === 'mask' ? '脱敏结果' : '还原结果'}
          </label>
          {!result ? (
            <div className="flex h-[204px] items-center justify-center rounded-lg border border-dashed border-border/60 text-[11px] text-muted-foreground">
              {busy ? '正在运行本地模型…' : '结果会显示在这里'}
            </div>
          ) : (
            <pre className="h-[204px] overflow-auto whitespace-pre-wrap break-all rounded-lg border border-border/50 bg-card/60 px-3 py-2 font-mono text-xs leading-relaxed scrollbar-thin">
              {result.text || '（空）'}
            </pre>
          )}

          {tab === 'mask' && out.masked && (
            <div className="mt-3">
              <div className="mb-1.5 flex items-center justify-between">
                <span className="text-[11px] font-medium text-muted-foreground">
                  占位符（{out.masked.spans?.length ?? 0} 处）
                </span>
                {out.masked.spans && out.masked.spans.length > 0 && (
                  <CopyButton text={out.masked.text} />
                )}
              </div>
              {!out.masked.spans || out.masked.spans.length === 0 ? (
                <div className="rounded-lg border border-dashed border-border/60 px-3 py-2 text-[11px] text-muted-foreground">
                  没有命中任何可脱敏的值。
                </div>
              ) : (
                <div className="max-h-40 overflow-auto rounded-lg border border-border/50 scrollbar-thin">
                  <table className="w-full border-collapse text-left text-[11px]">
                    <thead className="sticky top-0 bg-card/90 text-muted-foreground">
                      <tr>
                        <th className="px-2 py-1.5 font-medium">种类</th>
                        <th className="px-2 py-1.5 font-medium">占位符</th>
                        <th className="px-2 py-1.5 font-medium">位置</th>
                      </tr>
                    </thead>
                    <tbody>
                      {out.masked.spans.map((span, i) => (
                        <tr key={`${span.placeholder}-${i}`} className="border-t border-border/40">
                          <td className="px-2 py-1.5">{kindLabel(span.kind)}</td>
                          <td className="px-2 py-1.5 font-mono text-[10px] break-all">{span.placeholder}</td>
                          <td className="tabular px-2 py-1.5 text-muted-foreground">{span.start}–{span.end}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}

          {tab === 'unmask' && out.unmasked && (
            <div className="mt-2 flex items-center gap-1.5 text-[11px] text-muted-foreground">
              {out.unmasked.restored > 0 ? (
                <>
                  <CheckCircle2 size={12} className="text-emerald-500" />
                  已还原 {out.unmasked.restored} 处占位符。
                </>
              ) : (
                <>
                  <AlertTriangle size={12} className="text-amber-500" />
                  没有找到可还原的占位符：它可能来自已被丢弃的旧密钥，或不是本机签发的。
                </>
              )}
            </div>
          )}
        </div>
      </div>
    </Panel>
  );
}

function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
          setCopied(true);
          setTimeout(() => setCopied(false), 1600);
        } catch {
          setCopied(false);
        }
      }}
      className="u-press glass-control flex items-center gap-1 rounded-md px-2 py-1 text-[11px]"
    >
      <ClipboardPaste size={11} /> {copied ? '已复制' : '复制结果'}
    </button>
  );
}

/* ---------------- 记录 ---------------- */

function RecordsSection({
  records,
  recordsCount,
  clearing,
  onClear,
}: {
  records: PrivacyRecord[] | null;
  recordsCount: number;
  clearing: boolean;
  onClear: () => void;
}) {
  const [confirmOpen, setConfirmOpen] = useState(false);

  return (
    <Panel className="p-5">
      <SectionTitle
        icon={ShieldCheck}
        title="最近脱敏记录"
        hint={records ? `显示 ${records.length} 条 · 台账共 ${recordsCount} 条` : `台账共 ${recordsCount} 条`}
        action={
          <button
            onClick={() => setConfirmOpen(true)}
            disabled={clearing || recordsCount === 0}
            className="u-press glass-control flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs text-amber-500 disabled:opacity-40"
            title={recordsCount === 0 ? '台账已经是空的' : '清空脱敏记录'}
          >
            <Trash2 size={13} /> {clearing ? '清空中…' : '清空记录'}
          </button>
        }
      />

      <div className="mb-3 flex items-start gap-2 rounded-lg border border-border/50 bg-card/40 px-3 py-2 text-[11px] text-muted-foreground">
        <LockKeyhole size={12} className="mt-0.5 shrink-0 text-emerald-500" />
        <span>
          <strong className="font-semibold text-foreground">记录里永远没有原文。</strong>{' '}
          每条只有时间、范围、命中种类的条数与占位符前缀（{'>'}8 位十六进制截断），无法从中反推出被脱敏的值。
          台账保留 30 天或 2 万条，超出后自动淘汰最早的记录。
        </span>
      </div>

      {!records || records.length === 0 ? (
        <EmptyState
          icon={ShieldCheck}
          title={recordsCount > 0 ? '记录已读取但为空' : '还没有脱敏记录'}
          hint="发生过真实脱敏后，这里会显示每次命中的种类与占位符前缀。"
        />
      ) : (
        <div className="overflow-x-auto scrollbar-thin">
          <table className="w-full border-collapse text-left text-xs">
            <thead className="text-[11px] text-muted-foreground">
              <tr className="border-b border-border/60">
                <th className="whitespace-nowrap px-2 py-2 font-medium">时间</th>
                <th className="px-2 py-2 font-medium">范围</th>
                <th className="px-2 py-2 font-medium">服务器 / 工具</th>
                <th className="whitespace-nowrap px-2 py-2 font-medium">会话</th>
                <th className="whitespace-nowrap px-2 py-2 font-medium">命中</th>
                <th className="px-2 py-2 font-medium">占位符前缀</th>
              </tr>
            </thead>
            <tbody>
              {records.map((record, i) => (
                <tr key={`${record.at}-${i}`} className="border-b border-border/30 align-top hover:bg-card/40">
                  <td className="whitespace-nowrap px-2 py-2 tabular text-muted-foreground" title={record.at}>
                    {when(record.at)}
                  </td>
                  <td className="px-2 py-2">
                    <Badge className="bg-muted/50 text-muted-foreground">{scopeLabel(record.agent)}</Badge>
                  </td>
                  <td className="px-2 py-2">
                    <div className="space-y-0.5">
                      {record.server && <div className="font-mono text-[11px] break-all">{record.server}</div>}
                      {record.tool && <div className="text-[11px] text-muted-foreground">{record.tool}</div>}
                      {!record.server && !record.tool && <span className="text-muted-foreground">-</span>}
                    </div>
                  </td>
                  <td className="px-2 py-2 font-mono text-[10px] break-all text-muted-foreground">
                    {record.session || '-'}
                  </td>
                  <td className="px-2 py-2">
                    <div className="flex flex-wrap items-center gap-1">
                      {Object.entries(record.kinds ?? {}).map(([kind, count]) => (
                        <span
                          key={kind}
                          className="inline-flex items-center gap-1 rounded bg-muted/50 px-1.5 py-0.5 text-[10px]"
                          title={`${kindLabel(kind)} · ${count} 个不同值`}
                        >
                          {kindLabel(kind)}
                          <span className="tabular font-semibold">{count}</span>
                        </span>
                      ))}
                      <span className="tabular text-[10px] text-muted-foreground">共 {record.total}</span>
                    </div>
                  </td>
                  <td className="px-2 py-2">
                    {record.placeholders && record.placeholders.length > 0 ? (
                      <div className="flex flex-wrap gap-1">
                        {record.placeholders.map((head, j) => (
                          <code key={`${head}-${j}`} className="rounded bg-muted/40 px-1 py-0.5 font-mono text-[10px]">
                            {head}
                          </code>
                        ))}
                      </div>
                    ) : (
                      <span className="text-muted-foreground">-</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <Modal open={confirmOpen} onClose={() => setConfirmOpen(false)} title="清空脱敏记录">
        <div className="space-y-3 text-sm">
          <p className="text-xs leading-relaxed text-muted-foreground">
            这会删除整份脱敏记录台账（共 {recordsCount} 条）。会话映射、密钥与设置都不受影响，
            已发出的占位符仍然可以还原。此操作不可撤销。
          </p>
          <div className="flex justify-end gap-2 pt-1">
            <button onClick={() => setConfirmOpen(false)} className="u-press glass-control rounded-lg px-3 py-2 text-xs">
              取消
            </button>
            <button
              onClick={() => {
                setConfirmOpen(false);
                onClear();
              }}
              disabled={clearing}
              className="u-press flex items-center gap-1.5 rounded-lg bg-red-500/90 px-3 py-2 text-xs font-medium text-white disabled:opacity-40"
            >
              <Trash2 size={13} /> 确认清空
            </button>
          </div>
        </div>
      </Modal>
    </Panel>
  );
}

/** 记录里的 agent 是内部标识，用中文解释它的来源。 */
function scopeLabel(agent?: string): string {
  switch ((agent ?? '').toLowerCase()) {
    case 'manual':
    case 'manual-llm':
      return '手动推理';
    case 'mcpgw':
    case 'mcp':
    case 'mcp-gateway':
      return 'MCP 调用';
    case '':
      return '未知';
    default:
      return agent as string;
  }
}

/** 种类名称来自服务端清单；未知值时退回原名，不吞掉信息。 */
const KIND_LABELS: Record<string, string> = {
  EMAIL: '邮箱',
  PHONE: '手机号',
  ACCOUNT: '证件与账号编号',
  PAYMENT_CARD: '银行卡号',
  PERSON: '姓名',
  ADDRESS: '住址',
  IP_ADDRESS: 'IP 地址',
  URL: '网址',
  DATE: '日期',
  SECRET: '密钥与密码',
};

function kindLabel(kind?: string): string {
  if (!kind) return '未标注';
  return KIND_LABELS[kind] ?? kind;
}

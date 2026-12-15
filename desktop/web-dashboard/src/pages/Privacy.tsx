import { useCallback, useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  KeyRound,
  Loader2,
  LockKeyhole,
  ShieldCheck,
} from 'lucide-react';
import {
  api,
  type MCPServer,
  type PrivacyKind,
  type PrivacyModelStatus,
  type PrivacyRecord,
  type PrivacySettingsView,
  type PrivacyState,
  type PrivacyUpdatePayload,
} from '../api';
import InfraTab from '../components/privacy/InfraTab';
import PolicyTab from '../components/privacy/PolicyTab';
import RecordsTab from '../components/privacy/RecordsTab';
import { Banner, Toggle } from '../components/privacy/shared';
import WorkbenchTab from '../components/privacy/WorkbenchTab';
import { formatPrivacyError } from '../lib/privacyUtils';
import { Badge, EmptyState, Panel } from '../ui';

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
      if (!next.available) {
        setRecords([]);
        setServers([]);
        return;
      }
      const [recs, mcps] = await Promise.allSettled([api.privacyRecords(), api.mcp()]);
      setRecords(recs.status === 'fulfilled' ? recs.value.records : []);
      setServers(mcps.status === 'fulfilled' ? mcps.value.servers : []);
    } catch (err) {
      setLoadError(formatPrivacyError(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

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

  const run = useCallback(
    async (key: string, fn: () => Promise<void>, done?: string) => {
      setBusy(key);
      setActionError(null);
      setNotice(null);
      try {
        await fn();
        if (done) setNotice(done);
      } catch (err) {
        setActionError(formatPrivacyError(err));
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
          setState((cur) =>
            cur ? { ...cur, enabled: res.enabled, settings: res.settings, model: res.model } : cur,
          );
        },
        done,
      ),
    [run],
  );

  const toggleEnabled = (enabled: boolean) =>
    update({ enabled }, enabled ? '脱敏已开启。' : '脱敏已关闭，请求内容不再脱敏。');

  const addIgnoreTerm = (term: string) => {
    if (!state?.settings || !term) return;
    const terms = state.settings.ignore_terms ?? [];
    if (terms.some((t) => t.toLowerCase() === term.toLowerCase())) {
      setNotice('这个原文已经在白名单里了。');
      return;
    }
    if (terms.length >= 200) {
      setActionError('白名单已满（200 条），请先移除部分词条。');
      return;
    }
    void update({ ignoreTerms: [...terms, term] }, `已将「${term}」加入白名单。`);
  };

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
      optOut ? `${server} 已设为跳过脱敏。` : `${server} 已恢复脱敏。`,
    );
  };

  const rotateKey = () =>
    void run(
      'rotate',
      async () => {
        const res = await api.privacyRotate();
        setState((cur) =>
          cur && res.keyring ? { ...cur, keyring: res.keyring, keyring_error: undefined } : cur,
        );
      },
      '全局密钥已轮换，旧占位符在保留期内仍可还原。',
    );

  const refreshRecords = () =>
    void run('records', async () => {
      const [next, recs] = await Promise.all([api.privacy(), api.privacyRecords()]);
      setState(next);
      setRecords(recs.records);
    });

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
        <button
          type="button"
          onClick={() => void loadAll()}
          className="u-press glass-control mt-4 rounded-lg px-4 py-2 text-sm"
        >
          重试
        </button>
      </Panel>
    );
  }

  if (!state.available) {
    return (
      <Panel className="p-8">
        <EmptyState
          icon={LockKeyhole}
          title="手动推理桥接未启用，隐私脱敏暂不可用"
          hint="脱敏依赖手动推理通道。启用桥接后即可在本页配置脱敏策略。"
        />
        <div className="mt-2 flex justify-center">
          <button
            type="button"
            onClick={() => {
              window.location.hash = 'manual_llm';
            }}
            className="u-press glass-primary rounded-lg px-4 py-2 text-xs font-medium text-primary-foreground"
          >
            前往手动推理
          </button>
        </div>
      </Panel>
    );
  }

  const settings = state.settings as PrivacySettingsView;
  const model = state.model as PrivacyModelStatus;
  const enabled = settings.enabled;
  const modelReady = model.installed && !model.error;
  const ring = state.keyring;
  const recordsCount = state.records ?? 0;

  return (
    <div className="space-y-3">
      {/* 顶部单条总控栏：总开关 + 关键实时状态 */}
      <Panel className="px-4 py-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-0 flex-wrap items-center gap-2.5">
            <ShieldCheck size={17} className={enabled ? 'text-emerald-500' : 'text-muted-foreground'} />
            <h2 className="text-sm font-semibold">隐私脱敏</h2>
            <Badge
              className={
                enabled
                  ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-500'
                  : 'bg-muted text-muted-foreground'
              }
            >
              {enabled ? '已开启' : '已关闭'}
            </Badge>
            <span className="text-xs text-muted-foreground">异常时失败关闭（不发明文）</span>
          </div>

          <div className="flex flex-wrap items-center gap-2.5 text-xs">
            <span
              className={`inline-flex items-center gap-1 rounded-md px-2 py-0.5 ${
                modelReady
                  ? 'bg-card/50 text-muted-foreground'
                  : 'bg-amber-500/15 text-amber-600 dark:text-amber-500'
              }`}
            >
              {modelReady ? (
                <CheckCircle2 size={12} className="text-emerald-500" />
              ) : (
                <AlertTriangle size={12} />
              )}
              {modelReady ? '模型就位' : '模型未就位'}
            </span>

            <span
              className={`inline-flex items-center gap-1 rounded-md px-2 py-0.5 ${
                state.keyring_error || ring?.expired
                  ? 'bg-red-500/15 text-red-500'
                  : ring && ring.days_left <= 7
                    ? 'bg-amber-500/15 text-amber-600 dark:text-amber-500'
                    : 'bg-card/50 text-muted-foreground'
              }`}
            >
              <KeyRound size={12} />
              {state.keyring_error
                ? '密钥异常'
                : ring
                  ? `${ring.current_id} · 剩 ${ring.days_left} 天`
                  : '无密钥'}
            </span>

            {busy === 'update' && <span className="text-muted-foreground">保存中…</span>}

            <div className="flex items-center gap-2 pl-1">
              <span className="text-muted-foreground">总开关</span>
              <Toggle
                checked={enabled}
                disabled={busy === 'update'}
                onChange={toggleEnabled}
                label="隐私脱敏总开关"
              />
            </div>
          </div>
        </div>
      </Panel>

      <Banner tone="amber" icon={AlertTriangle} title="这个开关不保护 ChatGPT 聊天正文">
        仅保护经过 AgentDock 的受支持内容，如手动推理请求和 MCP 工具返回。直接在 ChatGPT 输入框粘贴文字或上传截图，
        不会经过 AgentDock 脱敏。发送前请先在本机移除密钥；已经发送过的真实密钥请撤销并换新。
      </Banner>

      {actionError && (
        <Banner tone="red" icon={AlertTriangle} title="操作失败" onClose={() => setActionError(null)}>
          {actionError}
        </Banner>
      )}
      {notice && (
        <Banner tone="green" icon={CheckCircle2} title={notice} onClose={() => setNotice(null)} />
      )}

      {/* 策略与例外：检测种类 + 阈值 + 白名单 + MCP 例外 */}
      <PolicyTab
        settings={settings}
        servers={servers}
        busy={busy === 'update'}
        onToggleKind={toggleKind}
        onSaveIgnoreTerms={(terms) => update({ ignoreTerms: terms }, '白名单已保存。')}
        onSaveThreshold={(threshold) => update({ threshold }, `阈值已保存为 ${threshold.toFixed(2)}。`)}
        onToggleServerOptOut={setServerOptOut}
      />

      {/* 运行环境：本地模型 + 全局密钥环并排 */}
      <InfraTab
        state={state}
        model={model}
        download={state.download}
        modelBusy={busy === 'update' || busy === 'model' || busy === 'download'}
        rotating={busy === 'rotate'}
        rotatingStatus={busy === 'rotate' && !state.keyring}
        onSaveModelDir={(dir) => update({ modelDir: dir }, '模型目录已保存，状态已重新检测。')}
        onRefreshModel={() =>
          void run(
            'model',
            async () => {
              const next = await api.privacy();
              setState(next);
            },
            '模型状态已刷新。',
          )
        }
        onDownloadModel={() =>
          void run(
            'download',
            async () => {
              await api.privacyDownload();
              const next = await api.privacy();
              setState(next);
            },
            '下载已开始，进度会自动刷新。',
          )
        }
        onCancelDownload={() =>
          void run(
            'download',
            async () => {
              await api.privacyDownloadCancel();
              const next = await api.privacy();
              setState(next);
            },
            '下载已停止，已下载的文件会保留。',
          )
        }
        onRotateKey={rotateKey}
      />

      {/* 手动测试 */}
      <WorkbenchTab modelReady={modelReady} onAddIgnoreTerm={addIgnoreTerm} />

      {/* 脱敏记录台账 */}
      <RecordsTab
        records={records}
        recordsCount={recordsCount}
        clearing={busy === 'clear'}
        refreshing={busy === 'records'}
        onRefresh={refreshRecords}
        onAddIgnoreTerm={addIgnoreTerm}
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

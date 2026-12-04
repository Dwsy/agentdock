import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Cpu,
  Download,
  KeyRound,
  Loader2,
  RefreshCw,
  XCircle,
} from 'lucide-react';
import type { PrivacyDownloadState, PrivacyModelStatus, PrivacyState } from '../../api';
import { formatLifetime, formatPrivacyTime, PINNED_MODEL_FILES } from '../../lib/privacyUtils';
import { Badge, Panel, relTime } from '../../ui';
import Modal from '../Modal';

export default function InfraTab({
  state,
  model,
  download,
  modelBusy,
  rotating,
  rotatingStatus,
  onSaveModelDir,
  onRefreshModel,
  onDownloadModel,
  onCancelDownload,
  onRotateKey,
}: {
  state: PrivacyState;
  model: PrivacyModelStatus;
  download?: PrivacyDownloadState;
  modelBusy: boolean;
  rotating: boolean;
  rotatingStatus: boolean;
  onSaveModelDir: (dir: string) => void;
  onRefreshModel: () => void;
  onDownloadModel: () => void;
  onCancelDownload: () => void;
  onRotateKey: () => void;
}) {
  return (
    <div id="privacy-infra" className="grid gap-3 lg:grid-cols-12">
      <div className="lg:col-span-7">
        <ModelPanel
          model={model}
          download={download}
          busy={modelBusy}
          onSave={onSaveModelDir}
          onRefresh={onRefreshModel}
          onDownload={onDownloadModel}
          onCancelDownload={onCancelDownload}
        />
      </div>
      <div className="lg:col-span-5">
        <KeyringPanel
          state={state}
          rotating={rotating}
          rotatingStatus={rotatingStatus}
          onRotate={onRotateKey}
        />
      </div>
    </div>
  );
}

function ModelPanel({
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
    <Panel className="flex h-full flex-col justify-between gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Cpu size={15} className="shrink-0 text-muted-foreground" />
          <h3 className="text-sm font-semibold">本地模型</h3>
          {model.installed ? (
            <Badge className="inline-flex items-center gap-1 bg-emerald-500/15 text-emerald-600 dark:text-emerald-500">
              <CheckCircle2 size={11} /> 已就位
            </Badge>
          ) : (
            <Badge className="inline-flex items-center gap-1 bg-red-500/15 text-red-500">
              <AlertTriangle size={11} /> 缺少文件
            </Badge>
          )}
          {model.revision && (
            <span className="font-mono text-[11px] text-muted-foreground">{model.revision.slice(0, 12)}</span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {downloading ? (
            <button
              type="button"
              onClick={onCancelDownload}
              className="u-press glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs"
            >
              <XCircle size={12} /> 取消下载
            </button>
          ) : (
            <button
              type="button"
              onClick={onDownload}
              disabled={busy || model.installed}
              className="u-press glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs disabled:opacity-40"
            >
              <Download size={12} /> {model.installed ? '已下载' : '下载'}
            </button>
          )}
          <button
            type="button"
            onClick={onRefresh}
            disabled={busy}
            className="u-press glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs disabled:opacity-40"
          >
            <RefreshCw size={12} /> 重检
          </button>
        </div>
      </div>

      {downloading && (
        <div className="rounded-lg border border-border/50 bg-card/40 px-2.5 py-2">
          <div className="mb-1 flex items-center justify-between text-[11px] text-muted-foreground">
            <span>正在下载 AstrLink Guard</span>
            <span className="tabular font-mono">
              {mb(download?.done ?? 0)} / {mb(download?.total ?? 0)} MB
            </span>
          </div>
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
            <div className="h-full rounded-full bg-primary transition-all" style={{ width: `${pct}%` }} />
          </div>
        </div>
      )}

      {!downloading && download?.error && (
        <div className="flex items-start gap-1.5 rounded-lg bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-600 dark:text-amber-500">
          <AlertTriangle size={12} className="mt-0.5 shrink-0" />
          <span>上次下载未完成：{download.error}</span>
        </div>
      )}

      <div className="space-y-1.5">
        <div className="flex flex-wrap items-center gap-1.5">
          <label htmlFor="privacy-model-dir" className="sr-only">
            模型目录
          </label>
          <input
            id="privacy-model-dir"
            value={dir}
            onChange={(e) => setDir(e.target.value)}
            placeholder="留空默认复用 ~/.cache/magpie/astrlink-guard/"
            spellCheck={false}
            className="glass-control min-w-[200px] flex-1 rounded-md px-2.5 py-1 font-mono text-xs outline-none"
          />
          {dir && (
            <button
              type="button"
              onClick={() => setDir('')}
              className="u-press glass-control rounded-md px-2 py-1 text-xs"
            >
              默认
            </button>
          )}
          <button
            type="button"
            onClick={() => onSave(dir.trim())}
            disabled={busy || !changed}
            className="u-press glass-primary rounded-md px-2.5 py-1 text-xs font-medium text-primary-foreground disabled:opacity-40"
          >
            {busy ? '保存中…' : '保存'}
          </button>
        </div>
        {model.error && (
          <div className="flex items-start gap-1.5 rounded-lg bg-red-500/10 px-2.5 py-1.5 text-[11px] text-red-500">
            <AlertTriangle size={12} className="mt-0.5 shrink-0" />
            <span>{model.error}</span>
          </div>
        )}
      </div>

      <div className="grid gap-1.5 sm:grid-cols-3">
        {PINNED_MODEL_FILES.map((name) => {
          const missing = (model.missing ?? []).includes(name);
          return (
            <div
              key={name}
              title={missing ? `${name}：缺失或大小不符` : `${name}：已就位`}
              className="flex items-center gap-1.5 rounded-lg border border-border/50 bg-card/30 px-2.5 py-1.5"
            >
              {missing ? (
                <XCircle size={13} className="shrink-0 text-red-500" />
              ) : (
                <CheckCircle2 size={13} className="shrink-0 text-emerald-500" />
              )}
              <span className={`min-w-0 truncate font-mono text-[11px] ${missing ? 'text-red-500' : ''}`}>
                {name}
              </span>
            </div>
          );
        })}
      </div>
    </Panel>
  );
}

function KeyringPanel({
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
    <Panel className="flex h-full flex-col justify-between gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <KeyRound size={15} className="shrink-0 text-muted-foreground" />
          <h3 className="text-sm font-semibold">全局密钥环</h3>
          {ring && (
            <span className="text-xs text-muted-foreground">有效期 {formatLifetime(ring.lifetime)}</span>
          )}
          {ring?.expired && <Badge className="bg-red-500/15 text-red-500">已过期</Badge>}
          {ring && !ring.expired && ring.days_left <= 7 && (
            <Badge className="bg-amber-500/15 text-amber-500">即将到期</Badge>
          )}
        </div>

        <button
          type="button"
          onClick={() => setConfirmOpen(true)}
          disabled={rotating || rotatingStatus || !ring}
          className="u-press glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium disabled:opacity-40"
        >
          {rotating || rotatingStatus ? <Loader2 size={12} className="animate-spin" /> : <RefreshCw size={12} />}
          {rotating || rotatingStatus ? '轮换中…' : '轮换密钥'}
        </button>
      </div>

      {state.keyring_error ? (
        <div className="flex items-start gap-1.5 rounded-lg bg-red-500/10 px-2.5 py-2 text-xs text-red-500">
          <AlertTriangle size={13} className="mt-0.5 shrink-0" />
          <span>密钥环异常：{state.keyring_error}</span>
        </div>
      ) : !ring ? (
        <div className="text-xs text-muted-foreground">尚无密钥信息。</div>
      ) : (
        <>
          <div className="grid grid-cols-3 gap-1.5">
            <div className="rounded-lg border border-border/50 bg-card/30 px-2.5 py-1.5">
              <div className="text-[11px] text-muted-foreground">当前密钥</div>
              <div className="truncate font-mono text-xs font-medium">{ring.current_id || '-'}</div>
            </div>
            <div className="rounded-lg border border-border/50 bg-card/30 px-2.5 py-1.5">
              <div className="text-[11px] text-muted-foreground">剩余有效</div>
              <div
                title={`到期时间 ${formatPrivacyTime(ring.expires_at)}`}
                className={`tabular text-xs font-medium ${
                  ring.expired ? 'text-red-500' : ring.days_left <= 7 ? 'text-amber-500' : ''
                }`}
              >
                {ring.days_left} 天
              </div>
            </div>
            <div className="rounded-lg border border-border/50 bg-card/30 px-2.5 py-1.5">
              <div className="text-[11px] text-muted-foreground">保留槽位</div>
              <div className="tabular text-xs font-medium">
                {ring.retained} / {ring.max_keys}
              </div>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            {(ring.keys ?? []).map((key) => (
              <span
                key={key.id}
                title={key.current ? `创建于 ${formatPrivacyTime(key.created_at)}` : `退役于 ${formatPrivacyTime(key.retired_at)}`}
                className={`inline-flex items-center gap-1 rounded-md px-2 py-0.5 font-mono text-[11px] ${
                  key.current
                    ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-500'
                    : 'bg-muted/50 text-muted-foreground'
                }`}
              >
                {key.id}
                <span className="font-sans opacity-75">
                  {key.current ? '当前' : key.retired_at ? `退役 ${relTime(key.retired_at)}` : '保留'}
                </span>
              </span>
            ))}
          </div>
        </>
      )}

      <Modal open={confirmOpen} onClose={() => setConfirmOpen(false)} title="轮换全局密钥">
        <div className="space-y-3 text-sm">
          <p className="text-xs leading-relaxed text-muted-foreground">
            轮换会立即签发新密钥并将当前密钥转为保留，历史占位符仍可继续还原，无需迁移会话。
          </p>
          {ring && (
            <div className="rounded-lg border border-border/50 bg-card/40 px-3 py-2 text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">当前密钥</span>
                <code className="font-mono">{ring.current_id || '-'}</code>
              </div>
              <div className="mt-1 flex justify-between gap-2">
                <span className="text-muted-foreground">保留槽位</span>
                <span className="tabular">{ring.retained} / {ring.max_keys}</span>
              </div>
            </div>
          )}
          <div className="flex justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={() => setConfirmOpen(false)}
              className="u-press glass-control rounded-lg px-3 py-2 text-xs"
            >
              取消
            </button>
            <button
              type="button"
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

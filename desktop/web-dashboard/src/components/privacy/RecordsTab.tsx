import { useMemo, useState } from 'react';
import { RefreshCw, ScrollText, Search, Trash2 } from 'lucide-react';
import type { PrivacyRecord } from '../../api';
import {
  filterPrivacyRecords,
  formatPrivacyTime,
  kindLabel,
  scopeLabel,
} from '../../lib/privacyUtils';
import { Badge, Panel } from '../../ui';
import Modal from '../Modal';

export default function RecordsTab({
  records,
  recordsCount,
  clearing,
  refreshing,
  onRefresh,
  onClear,
  onAddIgnoreTerm,
}: {
  records: PrivacyRecord[] | null;
  recordsCount: number;
  clearing: boolean;
  refreshing: boolean;
  onRefresh: () => void;
  onClear: () => void;
  onAddIgnoreTerm: (term: string) => void;
}) {
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [query, setQuery] = useState('');

  const filtered = useMemo(
    () => (records ? filterPrivacyRecords(records, query) : []),
    [records, query],
  );

  return (
    <Panel className="p-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <ScrollText size={15} className="shrink-0 text-muted-foreground" />
          <h3 className="text-sm font-semibold">最近脱敏记录</h3>
          <span className="text-xs text-muted-foreground">
            {records
              ? query.trim()
                ? `匹配 ${filtered.length} / ${records.length} 条`
                : `共 ${recordsCount} 条（保留 30 天 / 2 万条）`
              : `共 ${recordsCount} 条`}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {records && records.length > 0 && (
            <div className="glass-control flex items-center gap-1.5 rounded-md px-2 py-1">
              <Search size={12} className="text-muted-foreground" />
              <input
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                aria-label="搜索脱敏记录"
                placeholder="筛选工具、原文或占位符…"
                className="w-40 bg-transparent text-xs outline-none placeholder:text-muted-foreground"
              />
            </div>
          )}
          <button
            type="button"
            onClick={onRefresh}
            disabled={refreshing}
            className="u-press glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs disabled:opacity-40"
          >
            <RefreshCw size={12} className={refreshing ? 'animate-spin' : ''} /> 刷新
          </button>
          <button
            type="button"
            onClick={() => setConfirmOpen(true)}
            disabled={clearing || recordsCount === 0}
            className="u-press glass-control flex items-center gap-1 rounded-md px-2.5 py-1 text-xs text-amber-500 disabled:opacity-40"
          >
            <Trash2 size={12} /> {clearing ? '清空中…' : '清空'}
          </button>
        </div>
      </div>

      {!records || records.length === 0 ? (
        <div className="rounded-lg border border-dashed border-border/50 px-3 py-4 text-center text-xs text-muted-foreground">
          {recordsCount > 0 ? '记录已读取但为空' : '暂无脱敏记录'}
        </div>
      ) : filtered.length === 0 ? (
        <div className="rounded-lg border border-dashed border-border/50 px-3 py-4 text-center text-xs text-muted-foreground">
          没有匹配的脱敏记录
        </div>
      ) : (
        <div className="overflow-x-auto scrollbar-thin">
          <table className="w-full border-collapse text-left text-xs">
            <thead className="text-[11px] text-muted-foreground">
              <tr className="border-b border-border/60">
                <th className="whitespace-nowrap px-2 py-1.5 font-medium">时间</th>
                <th className="px-2 py-1.5 font-medium">来源与调用</th>
                <th className="whitespace-nowrap px-2 py-1.5 font-medium">命中种类</th>
                <th className="px-2 py-1.5 font-medium">占位符与原文</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((record, i) => (
                <tr key={`${record.at}-${i}`} className="border-b border-border/30 align-top hover:bg-card/40">
                  <td className="tabular whitespace-nowrap px-2 py-2 text-muted-foreground" title={record.at}>
                    {formatPrivacyTime(record.at)}
                  </td>
                  <td className="px-2 py-2">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge className="bg-muted/50 text-muted-foreground">{scopeLabel(record.agent)}</Badge>
                      {record.server && <span className="font-mono text-xs">{record.server}</span>}
                      {record.tool && <span className="text-[11px] text-muted-foreground">{record.tool}</span>}
                    </div>
                  </td>
                  <td className="px-2 py-2">
                    <div className="flex flex-wrap items-center gap-1">
                      {Object.entries(record.kinds ?? {}).map(([kind, count]) => (
                        <span
                          key={kind}
                          className="inline-flex items-center gap-1 rounded bg-muted/50 px-1.5 py-0.5 text-[11px]"
                        >
                          {kindLabel(kind)}
                          {typeof count === 'number' && (
                            <span className="tabular font-semibold">{count}</span>
                          )}
                        </span>
                      ))}
                      <span className="tabular text-[11px] text-muted-foreground">共 {record.total}</span>
                    </div>
                  </td>
                  <td className="px-2 py-2">
                    {record.placeholders && record.placeholders.length > 0 ? (
                      <div className="space-y-1">
                        {record.placeholders.map((head, j) => {
                          const original = record.originals?.[head];
                          return (
                            <div key={`${head}-${j}`} className="flex flex-wrap items-center gap-1.5">
                              <code className="rounded bg-muted/40 px-1.5 py-0.5 font-mono text-[11px]">
                                {head}
                              </code>
                              <span className="text-muted-foreground">→</span>
                              <span className="font-mono text-[11px] break-all">{original || '—'}</span>
                              {original && (
                                <button
                                  type="button"
                                  onClick={() => onAddIgnoreTerm(original)}
                                  title={`将「${original}」加入白名单`}
                                  className="u-press glass-control ml-auto shrink-0 rounded-md px-2 py-0.5 text-[11px] text-muted-foreground hover:text-foreground"
                                >
                                  + 白名单
                                </button>
                              )}
                            </div>
                          );
                        })}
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
            这会删除整份脱敏记录台账（共 {recordsCount} 条）。会话映射、密钥与设置不受影响，已发出的占位符仍可还原。此操作不可撤销。
          </p>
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

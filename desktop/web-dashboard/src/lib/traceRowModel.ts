import type { FileChange, TraceRecord } from '../api';
import { traceDisplayOutcome } from './traceOutcome';
import { traceFileChangeCounts } from './traceDetail';

/**
 * 调用追踪列表行的数据模型：把 TraceRow 组件里散落的展示决策收成一个纯函数，
 * 让行高、主信息行、状态角标与主次信息分层都可单测，且不依赖渲染层。
 *
 * 设计取舍（对照真实数据形态）：
 * - 任务列里绝大多数行都有 task_id（当前批次里的 tsk_1 占了绝大多数），
 *   把它放在身份行里只会挤占空间；改为只在「该行已有选中」或「项目视图里项目名同名」时才提，
 *   而且按「本批次里同一 task 出现次数」决定是否值得显示：
 *   批次里只有它一个人背着 task 时，任务标题才有区分价值。
 * - 文件路径不再逐条平铺成 chip（长路径 + 多文件时直接撑高行），
 *   改成「主路径（最后一个）+ 其余计数」一行截断；完整路径在 tooltip 与详情里。
 * - 退出码只在非 0 时以角标形式出现（成功路径里 exit code 本来就该是 0，不需要重复表达）。
 * - 时长只在 ≥1s 时显示：毫秒级调用（1-2ms）时长没有区分价值，显示出来只增噪音。
 */

/** 文件级操作 → 中文标签（与列表摘要口径一致）。 */
export const FILE_ACTION_LABELS: Record<string, string> = {
  add: '新增',
  create: '新增',
  edit: '修改',
  update: '修改',
  replace: '替换',
  delete: '删除',
  move: '移动',
  rename: '重命名',
};

/** 一次调用可能动多个文件、动作还不一样，压成一个短标签。 */
export function fileActionLabel(changes: FileChange[]): string | undefined {
  const labels = [...new Set(changes.map((change) => FILE_ACTION_LABELS[change.action] ?? change.action).filter(Boolean))];
  if (labels.length === 0) return undefined;
  if (labels.length === 1) return labels[0];
  if (labels.length === 2) return `${labels[0]}、${labels[1]}`;
  return `${labels[0]}等 ${labels.length} 种`;
}

export type TraceRowBadge =
  | { kind: 'error'; label: string }
  | { kind: 'warning'; label: string }
  | { kind: 'running'; label: string }
  | { kind: 'exit'; code: number; label: string };

export type TraceRowModel = {
  /** 主标题：intent > command.summary > args_summary > 主路径 > 工具名（语义优先）。 */
  title: string;
  /** 主路径是否来自文件变更（决定「其余文件」行要不要单独成行）。 */
  titleIsPath: boolean;
  /** 主路径（最后一个变更文件）；null 表示本条不涉及文件变更展示。 */
  primaryPath: string | null;
  /** 除主路径外的其余变更文件（去重后），按原顺序。 */
  extraPaths: string[];
  /** 文件动作角标（如「修改」），无文件变更时 undefined。 */
  actionLabel: string | undefined;
  /** diff 行数统计（+N / −N），无则 undefined。 */
  diffCounts: { insertions: number; deletions: number } | undefined;
  /** 工具名（行内次级 mono 展示）；标题已经是工具名时为 undefined，避免重复。 */
  toolLabel: string | undefined;
  /** 状态/退出码角标：失败、运行中、非 0 退出码。成功且退出码 0 时为空。 */
  badges: TraceRowBadge[];
  /** 始终展示的次级信息：时长（≥1s 才给）、相对时间。 */
  meta: string[];
  /** 当前批次里同任务的行数；>1 时任务标题才值得占一行。 */
  taskCountInBatch: number;
};

const SECOND_MS = 1000;

export type TraceRowInput = {
  record: TraceRecord;
  /** 本批次（当前页筛选结果）里各 task_id 的出现次数；未提供时按 1 处理（行内不显示任务）。 */
  taskCountById?: ReadonlyMap<string, number>;
  /** 格式化相对时间（注入便于单测；默认与页面 relTime 一致）。 */
  relTime?: (iso: string) => string;
};

/** 文件变更列表里排最后的那个当主路径：同一调用里最后动的文件通常最能代表意图（edit 是末尾）。 */
export function primaryPathOf(changes: FileChange[]): string | null {
  const paths = changes.map((c) => c.path).filter(Boolean);
  if (paths.length === 0) return null;
  return paths[paths.length - 1];
}

export function buildTraceRowModel({ record, taskCountById, relTime }: TraceRowInput): TraceRowModel {
  const changes = record.file_changes ?? [];
  const outcome = traceDisplayOutcome(record);
  const edits = traceFileChangeCounts(changes);
  const actionLabel = fileActionLabel(changes);
  const primaryPath = primaryPathOf(changes);

  const intentText = record.intent?.trim();
  const commandText = record.command?.summary?.trim();
  const argsSummaryText = record.args_summary?.trim();

  const titleIsPath = !intentText && !commandText && !argsSummaryText && primaryPath !== null;
  const distinctPaths = [...new Set(changes.map((c) => c.path).filter(Boolean))];
  const title =
    intentText ||
    commandText ||
    argsSummaryText ||
    primaryPath ||
    record.tool;

  // 其余文件 = 去重后去掉主路径，保留原顺序（主路径在置顶位置以外的不重复展示）。
  const extraPaths = titleIsPath
    ? distinctPaths.slice(0, -1)
    : distinctPaths;

  const badges: TraceRowBadge[] = [];
  if (outcome === 'error') badges.push({ kind: 'error', label: '失败' });
  else if (outcome === 'warning') badges.push({ kind: 'warning', label: '警告' });
  else if (outcome === 'running') badges.push({ kind: 'running', label: '运行中' });

  const exitCode = record.command?.exit_code;
  if (exitCode !== undefined && exitCode !== 0) {
    // 已是失败角标时不再重复表达退出码（失败角标已足够）；
    // 但命令非 0 退出而外层 success=true 时（如 bash 退出码 1），需要单独标出。
    if (!badges.some((b) => b.kind === 'error')) {
      badges.push({ kind: 'exit', code: exitCode, label: `退出 ${exitCode}` });
    }
  }

  const meta: string[] = [];
  if (record.duration_ms >= SECOND_MS) {
    meta.push(`${(record.duration_ms / 1000).toFixed(record.duration_ms >= 10000 ? 1 : 2)} s`);
  }
  if (relTime) meta.push(relTime(record.started_at));

  const taskCountInBatch = record.task_id ? (taskCountById?.get(record.task_id) ?? 0) : 0;

  return {
    title,
    titleIsPath,
    primaryPath,
    extraPaths,
    actionLabel,
    diffCounts: edits,
    toolLabel: title === record.tool ? undefined : record.tool,
    badges,
    meta,
    taskCountInBatch,
  };
}

/** 任务副信息是否值得在行内占一行：批次里同任务行多时（>1）才显示，区分度才有意义。 */
export function shouldShowTaskRow(model: TraceRowModel): boolean {
  return model.taskCountInBatch > 1;
}

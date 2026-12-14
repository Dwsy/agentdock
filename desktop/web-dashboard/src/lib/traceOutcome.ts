import type { TraceRecord } from '../api';

export type TraceOutcome = 'success' | 'error' | 'running';

export function traceOutcome({ success, command }: Pick<TraceRecord, 'success' | 'command'>): TraceOutcome {
  if (!success || command?.timed_out || command?.status === 'timeout' || command?.status === 'killed') return 'error';
  // An async snapshot can still say running after a terminal result is available.
  if (command?.command_ok != null) return command.command_ok ? 'success' : 'error';
  if (command?.exit_code != null) return command.exit_code === 0 ? 'success' : 'error';
  return command?.status === 'running' ? 'running' : 'success';
}


// A warning describes the UI state only: output exists but the command still
// failed. Keep traceOutcome unchanged for filters, counts and historical data.
export function traceDisplayOutcome(record: Pick<TraceRecord, 'success' | 'command'>): TraceOutcome | 'warning' {
  const outcome = traceOutcome(record);
  const c = record.command;
  if (outcome === 'error' && c &&
      (c.command_ok === false || (c.exit_code != null && c.exit_code !== 0)) &&
      !c.timed_out && c.status !== 'timeout' && c.status !== 'killed' &&
      ((c.stdout_bytes ?? 0) > 0 || Boolean(c.stdout?.trim()))) return 'warning';
  return outcome;
}

export const traceDisplayLabels = { success: '成功', running: '运行中', error: '失败', warning: '警告' } as const;

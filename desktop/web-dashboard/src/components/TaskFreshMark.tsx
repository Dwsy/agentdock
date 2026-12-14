import type { Mark } from '../lib/taskDetailUpdates';

export default function FreshMark({ mark }: { mark?: Mark }) {
  if (!mark) return null;
  const label = mark === 'new' ? '新' : '更新';
  return <span data-task-change={mark} className="inline-flex w-fit shrink-0 rounded-full bg-sky-500/15 px-1.5 py-0.5 text-[10px] font-semibold leading-none text-sky-700 dark:text-sky-300">{label}</span>;
}

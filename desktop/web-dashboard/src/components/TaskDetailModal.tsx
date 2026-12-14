import type { Task } from '../api';
import Modal from './Modal';
import { lazy, Suspense } from 'react';

const TaskDetailPage = lazy(() => import('./TaskDetailPage'));

export default function TaskDetailModal({
  taskId,
  fallback,
  tasks,
  onOpenTask,
  onClose,
  onOpenTraces,
}: {
  taskId?: string;
  fallback?: Task;
  tasks?: Task[];
  onOpenTask: (id: string) => void;
  onClose: () => void;
  onOpenTraces?: (taskId: string, traceId?: number) => void;
}) {
  return (
    <Modal open={!!taskId} onClose={onClose} title="任务详情" size="workspace">
      <Suspense fallback={<div className="pr-12" role="status"><h2 className="break-words text-lg font-semibold">{fallback?.title ?? "任务详情"}</h2><p className="mt-3 text-sm text-muted-foreground">正在加载…</p></div>}>
      {taskId && (
        <TaskDetailPage
          key={taskId}
          id={taskId}
          fallback={fallback}
          tasks={tasks}
          onOpenTask={onOpenTask}
          onClose={onClose}
          onOpenTraces={onOpenTraces}
        />
      )}
      </Suspense>
    </Modal>
  );
}

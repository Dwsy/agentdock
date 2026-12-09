import { useEffect, useState } from 'react';
import { api, type Task } from '../api';
import Modal from './Modal';
import TaskDetailPage from './TaskDetailPage';

/**
 * 任务详情弹窗：调用追踪 / 文件变更等页面就地打开，不必跳去任务页。
 * 详情内容用宽屏双栏，标题、目标、步骤等长文本不再挤在窄条里。
 */
export default function TaskDetailModal({
  taskId,
  fallback,
  onClose,
  onOpenTraces,
}: {
  taskId?: string;
  fallback?: Task;
  onClose: () => void;
  onOpenTraces?: (taskId: string, traceId?: number) => void;
}) {
  const [title, setTitle] = useState('');

  // 标题用列表项给的，没有再按 id 拉一次，省掉一次请求。
  useEffect(() => {
    if (!taskId) { setTitle(''); return; }
    if (fallback?.title) { setTitle(fallback.title); return; }
    let alive = true;
    api.taskDetail(taskId)
      .then((d) => { if (alive) setTitle(d.task?.title ?? ''); })
      .catch(() => { if (alive) setTitle(''); });
    return () => { alive = false; };
  }, [taskId, fallback?.title]);

  return (
    <Modal
      open={!!taskId}
      onClose={onClose}
      title={title ? `任务详情 · ${title}` : '任务详情'}
      size="xl"
    >
      {taskId && (
        <TaskDetailPage
          id={taskId}
          fallback={fallback}
          onClose={onClose}
          onOpenTraces={onOpenTraces}
        />
      )}
    </Modal>
  );
}

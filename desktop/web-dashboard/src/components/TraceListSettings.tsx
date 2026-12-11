import { CircleCheck, List } from 'lucide-react';
import { Panel } from '../ui';
import { useStatusIconPreference } from '../lib/statusIconPreference';

/** 调用追踪列表的纯前端展示偏好：行首状态图标。 */
export default function TraceListSettings() {
  const [showStatusIcon, setShowStatusIcon] = useStatusIconPreference();

  return (
    <Panel className="p-4 sm:p-5">
      <section aria-labelledby="trace-list-title">
        <div className="mb-3 flex items-center gap-2">
          <List size={16} className="shrink-0 text-muted-foreground" aria-hidden="true" />
          <h2 id="trace-list-title" className="text-base font-semibold">调用列表</h2>
        </div>

        <label className="flex min-h-11 cursor-pointer items-center justify-between gap-3 rounded-lg border border-border/60 px-3 text-sm font-medium">
          <span className="flex items-center gap-2">
            <CircleCheck size={14} className="shrink-0 text-muted-foreground" aria-hidden="true" />
            显示行首状态图标
            <span className="font-normal text-muted-foreground">（默认关闭，状态已由文字颜色表达）</span>
          </span>
          <input
            type="checkbox"
            role="switch"
            checked={showStatusIcon}
            onChange={(event) => setShowStatusIcon(event.currentTarget.checked)}
            className="peer sr-only"
          />
          <span aria-hidden="true" className="flex h-6 w-11 shrink-0 items-center rounded-full border border-input bg-muted p-0.5 peer-checked:border-primary peer-checked:bg-primary peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-ring">
            <span className={`size-[18px] rounded-full ${showStatusIcon ? 'translate-x-5 bg-primary-foreground' : 'bg-muted-foreground'}`} />
          </span>
        </label>
        <p className="mt-2 text-xs text-muted-foreground">自动保存到当前浏览器。开启后每条调用前会显示成功/失败/运行中图标，关闭则只保留文字颜色，列表更紧凑。</p>
      </section>
    </Panel>
  );
}

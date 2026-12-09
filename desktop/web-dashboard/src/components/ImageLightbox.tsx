import { useState, type ReactNode } from 'react';
import Modal from './Modal';

/**
 * 图片灯箱：复用通用弹窗的遮罩 / Esc / 滚动锁定行为与标题栏样式，
 * 触发器按需提供图片地址，关闭后释放引用。
 */
export default function ImageLightbox({
  title,
  renderTrigger,
}: {
  title: string;
  renderTrigger: (open: (src: string) => void) => ReactNode;
}) {
  const [src, setSrc] = useState<string | null>(null);

  return (
    <>
      {renderTrigger(setSrc)}
      <Modal
        open={src !== null}
        onClose={() => setSrc(null)}
        title={title}
        size="lg"
      >
        <div className="flex items-center justify-center">
          {src && <img src={src} alt={title} className="max-h-[75dvh] max-w-full rounded-lg object-contain" />}
        </div>
      </Modal>
    </>
  );
}

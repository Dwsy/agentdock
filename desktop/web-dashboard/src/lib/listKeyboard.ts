import type { KeyboardEvent } from 'react';

export function moveListSelection(event: KeyboardEvent<HTMLDivElement>): string | undefined {
  const { key, target, currentTarget } = event;
  if (event.defaultPrevented || (key !== 'ArrowUp' && key !== 'ArrowDown')) return;
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  if (!(target instanceof HTMLButtonElement) || target !== target.ownerDocument.activeElement) return;
  if (!currentTarget.contains(target) || !target.matches('[data-selection-key], [aria-expanded]')) return;

  event.preventDefault();
  const buttons = Array.from(currentTarget.querySelectorAll<HTMLButtonElement>('button[data-selection-key]'));
  const direction = key === 'ArrowDown' ? Node.DOCUMENT_POSITION_FOLLOWING : Node.DOCUMENT_POSITION_PRECEDING;
  if (key === 'ArrowUp') buttons.reverse();

  // 折叠按钮也能作为起点，候选行按当前 DOM 顺序查找。
  const next = buttons.find((button) =>
    (target.compareDocumentPosition(button) & direction) !== 0 &&
    !button.matches(':disabled') && button.getClientRects().length > 0 &&
    getComputedStyle(button).visibility === 'visible',
  );
  if (!next) return;

  next.focus({ preventScroll: true });
  next.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  return next.dataset.selectionKey;
}

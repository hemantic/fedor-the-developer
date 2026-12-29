import type { VNode } from './node.ts';

const FOCUS = 'data-key';

function create(node: VNode | string): Node {
  if (typeof node === 'string') return document.createTextNode(node);
  const element = document.createElement(node.tag);
  for (const [name, value] of Object.entries(node.props)) {
    element.setAttribute(name, value);
  }
  element.append(...node.children.map(create));
  return element;
}

/**
 * Make the children of `parent` match `next`, block by block. A block that did
 * not change keeps its element, and with it the selection, the scroll position,
 * and what a person typed. Each block needs an `id`.
 */
export function sync(parent: HTMLElement, next: VNode[]): void {
  const focused = document.activeElement?.getAttribute(FOCUS);
  const old = new Map([...parent.children].map((child) => [child.id, child]));
  next.forEach((node, index) => {
    const wanted = create(node) as HTMLElement;
    const existing = old.get(wanted.id);
    old.delete(wanted.id);
    const keep = existing?.isEqualNode(wanted) ? existing : wanted;
    if (existing && keep !== existing) existing.replaceWith(keep);
    if (parent.children[index] !== keep) {
      parent.insertBefore(keep, parent.children[index] ?? null);
    }
  });
  for (const rest of old.values()) rest.remove();
  if (focused && document.activeElement === document.body) {
    parent.querySelector<HTMLElement>(`[${FOCUS}="${CSS.escape(focused)}"]`)?.focus();
  }
}

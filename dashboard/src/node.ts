/**
 * A description of one element. Views return these and touch no document, so
 * they can be tested without a browser. Text stays text: there is no way to
 * pass markup.
 */
export interface VNode {
  tag: string;
  props: Record<string, string>;
  children: (VNode | string)[];
}

/** `false`, `null`, and `undefined` leave a property or a child out. */
type Skip = false | null | undefined;
export type Child = VNode | string | number | Skip;

export function h(
  tag: string,
  props: Record<string, string | number | true | Skip> = {},
  ...children: (Child | Child[])[]
): VNode {
  const kept: Record<string, string> = {};
  for (const [name, value] of Object.entries(props)) {
    if (value === true) kept[name] = '';
    else if (value !== false && value != null) kept[name] = String(value);
  }
  return { tag, props: kept, children: children.flat().filter(present).map(text) };
}

function present(child: Child): child is VNode | string | number {
  return child !== false && child != null && child !== '';
}

function text(child: VNode | string | number): VNode | string {
  return typeof child === 'number' ? String(child) : child;
}

/** The text that a reader sees, for tests. */
export function textOf(node: VNode | string): string {
  return typeof node === 'string' ? node : node.children.map(textOf).join(' ');
}

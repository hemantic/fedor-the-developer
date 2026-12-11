import { enqueueLand } from './land.js';

/**
 * Compatibility wrapper: direct merges are gone. Enqueue on the merge queue.
 *
 * @param {{ root: string, issue: number }} opts
 */
export async function mergeSlot(opts) {
  return enqueueLand({ root: opts.root, issue: opts.issue });
}

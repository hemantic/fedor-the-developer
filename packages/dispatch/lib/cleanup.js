import fs from 'node:fs';
import { setIssueLabels } from './gh.js';
import { LABEL_READY, labelsToRemoveForPhase } from './labels.js';
import { removeSlot, upsertSlot } from './registry.js';
import { removeWorktreeAndBranch } from './worktree.js';

/**
 * @param {unknown} prs
 * @returns {'merged' | 'none' | 'unknown'}
 */
export function pullRequestMergeState(prs) {
  if (!Array.isArray(prs)) {
    return 'unknown';
  }
  const merged = prs.some((pr) => pr && (pr.state === 'MERGED' || pr.mergedAt));
  return merged ? 'merged' : 'none';
}

/**
 * Merged pull requests are marked `4. ready` before the slot is dropped.
 * A closed issue with no merged pull request is dropped without that label.
 * An unknown pull-request query keeps the slot so the next tick can retry.
 *
 * @param {{ issueClosed: boolean, pullRequest: 'merged' | 'none' | 'unknown' }} input
 * @returns {'mark-ready' | 'drop' | 'keep'}
 */
/**
 * Mark the issue ready when asked, remove the worktree and branch, and drop
 * the slot. If removal fails the slot stays in `cleanup` for the next tick.
 * Callers must already hold the dispatch lock.
 *
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {import('./registry.js').Slot} slot
 * @param {{ markReady: boolean }} opts
 * @returns {boolean} true when the slot was dropped
 */
export function finishSlot(root, registry, slot, { markReady }) {
  if (markReady) {
    setIssueLabels(slot.issue, [LABEL_READY], labelsToRemoveForPhase('cleanup'), root);
  }
  if (slot.worktree && fs.existsSync(slot.worktree)) {
    removeWorktreeAndBranch(root, slot.worktree, slot.branch);
  }
  if (slot.worktree && fs.existsSync(slot.worktree)) {
    slot.phase = 'cleanup';
    upsertSlot(registry, slot);
    return false;
  }
  removeSlot(registry, slot.issue);
  return true;
}

export function slotCleanupAction({ issueClosed, pullRequest }) {
  if (pullRequest === 'merged') {
    return 'mark-ready';
  }
  if (issueClosed && pullRequest === 'none') {
    return 'drop';
  }
  return 'keep';
}

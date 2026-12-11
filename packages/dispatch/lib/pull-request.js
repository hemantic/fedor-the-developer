import { pullRequestMergeState } from './cleanup.js';

/**
 * One pull request as `graphql.normalizePullRequest` returns it.
 *
 * @typedef {object} PullRequestView
 * @property {number} number
 * @property {string} [state]
 * @property {string|null} [mergedAt]
 * @property {string} [mergeable]
 * @property {string} [headRefName]
 * @property {Array<Record<string, any>>} [statusCheckRollup]
 * @property {{ id?: string|number, status?: string|null, conclusion?: string|null }} [qualityRun]
 * @property {Array<{ id: number, body: string, user: { login?: string } }>} [comments]
 * @property {Array<{ id: number, body: string, user: { login?: string } }>} [reviewComments]
 * @property {Array<{ id: number, body: string, user: { login?: string } }>} [reviews]
 */

/**
 * Merge branch-scoped and issue-linked pull requests into one view.
 *
 * @param {Array<PullRequestView | null | undefined>} branchPrs
 * @param {Array<PullRequestView | null | undefined>} linkedPrs
 * @returns {{ state: 'merged'|'none'|'unknown', open: PullRequestView|null, all: PullRequestView[], prClosedWithoutMerge: boolean }}
 */
export function resolvePullRequestState(branchPrs, linkedPrs) {
  /** @type {Map<number, PullRequestView>} */
  const byNumber = new Map();
  for (const pr of [...(branchPrs || []), ...(linkedPrs || [])]) {
    if (pr && typeof pr.number === 'number') {
      byNumber.set(pr.number, pr);
    }
  }
  const all = [...byNumber.values()];
  const state = pullRequestMergeState(all);
  const openOnBranch = (branchPrs || []).find((pr) => pr?.state === 'OPEN') ?? null;
  const openLinked = (linkedPrs || []).find((pr) => pr?.state === 'OPEN') ?? null;
  const open = openOnBranch ?? openLinked ?? null;
  const hasClosedUnmerged = all.some((pr) => pr?.state === 'CLOSED' && !pr.mergedAt);
  const prClosedWithoutMerge = hasClosedUnmerged && !open && state !== 'merged';
  return { state, open, all, prClosedWithoutMerge };
}

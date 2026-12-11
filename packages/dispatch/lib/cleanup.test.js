import assert from 'node:assert/strict';
import test from 'node:test';
import { pullRequestMergeState, slotCleanupAction } from './cleanup.js';

test('a merged pull request is marked ready', () => {
  assert.equal(
    pullRequestMergeState([{ state: 'MERGED', mergedAt: '2026-10-15T00:00:00Z' }]),
    'merged',
  );
  assert.equal(slotCleanupAction({ issueClosed: true, pullRequest: 'merged' }), 'mark-ready');
  assert.equal(slotCleanupAction({ issueClosed: false, pullRequest: 'merged' }), 'mark-ready');
});

test('a closed issue with no merged pull request is dropped', () => {
  assert.equal(pullRequestMergeState([{ state: 'OPEN', mergedAt: null }]), 'none');
  assert.equal(pullRequestMergeState([]), 'none');
  assert.equal(slotCleanupAction({ issueClosed: true, pullRequest: 'none' }), 'drop');
});

test('an open issue with no merged pull request stays', () => {
  assert.equal(slotCleanupAction({ issueClosed: false, pullRequest: 'none' }), 'keep');
});

test('a failed pull request query keeps a closed issue', () => {
  assert.equal(pullRequestMergeState(null), 'unknown');
  assert.equal(slotCleanupAction({ issueClosed: true, pullRequest: 'unknown' }), 'keep');
});

test('a merged pull request linked only by issue reference is merged', () => {
  const linked = [{ number: 269, state: 'MERGED', mergedAt: '2026-10-15T00:00:00Z' }];
  assert.equal(pullRequestMergeState(linked), 'merged');
});

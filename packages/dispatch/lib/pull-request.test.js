import assert from 'node:assert/strict';
import test from 'node:test';
import { resolvePullRequestState } from './pull-request.js';

function pr(overrides) {
  return {
    number: 1,
    state: 'OPEN',
    mergedAt: null,
    mergeable: 'MERGEABLE',
    statusCheckRollup: [],
    ...overrides,
  };
}

test('prefers an open pull request on the slot branch over a linked one', () => {
  const branch = [pr({ number: 10, state: 'OPEN' })];
  const linked = [pr({ number: 20, state: 'OPEN' })];
  const view = resolvePullRequestState(branch, linked);
  assert.equal(view.open?.number, 10);
});

test('uses a linked open pull request when the branch has none', () => {
  const linked = [pr({ number: 269, state: 'OPEN' })];
  const view = resolvePullRequestState([], linked);
  assert.equal(view.open?.number, 269);
});

test('a merged linked pull request on another branch counts as merged', () => {
  const linked = [pr({ number: 269, state: 'MERGED', mergedAt: '2026-10-01T00:00:00Z' })];
  const view = resolvePullRequestState([], linked);
  assert.equal(view.state, 'merged');
  assert.equal(view.open, null);
});

test('a closed unmerged pull request without an open one waits for operator input', () => {
  const branch = [pr({ number: 5, state: 'CLOSED', mergedAt: null })];
  const view = resolvePullRequestState(branch, []);
  assert.equal(view.prClosedWithoutMerge, true);
  assert.equal(view.open, null);
});

test('no pull requests is neither merged nor closed-without-merge', () => {
  const view = resolvePullRequestState([], []);
  assert.equal(view.state, 'none');
  assert.equal(view.prClosedWithoutMerge, false);
});

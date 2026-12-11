import assert from 'node:assert/strict';
import test from 'node:test';
import {
  formatMergeQueueStatusLines,
  issueMergeQueueView,
  mergeQueueStatusFingerprint,
} from './merge-queue-status.js';
import { emptyQueue } from './land.js';
import { slotWaiting } from './status.js';

test('issueMergeQueueView shows off-train green waiting for land', () => {
  const view = issueMergeQueueView({
    issue: 1,
    slot: { phase: 'review', issue: 1, branch: '1-a', worktree: '/tmp', owner: 'sdk' },
    queue: emptyQueue(),
    landRequested: false,
  });
  assert.equal(view.state, 'off_train');
});

test('issueMergeQueueView shows queue position', () => {
  const view = issueMergeQueueView({
    issue: 11,
    slot: { phase: 'landing', issue: 11, branch: '11-b', worktree: '/tmp', owner: 'sdk' },
    queue: {
      ...emptyQueue(),
      items: [
        { issue: 10, branch: '10-a', enqueuedAt: 't1', status: 'queued' },
        { issue: 11, branch: '11-b', enqueuedAt: 't2', status: 'queued' },
      ],
    },
  });
  assert.equal(view.state, 'queued');
  assert.equal(view.position, 2);
  assert.equal(view.queueDepth, 2);
});

test('drop state stays visible in review after land was removed', () => {
  const drop = {
    kind: /** @type {'conflict'} */ ('conflict'),
    detail: 'content conflict in app/Foo.php',
    at: '2026-12-10T00:00:00.000Z',
  };
  const view = issueMergeQueueView({
    issue: 12,
    slot: {
      phase: 'review',
      issue: 12,
      branch: '12-c',
      worktree: '/tmp',
      owner: 'sdk',
      mergeQueueDrop: drop,
    },
    queue: emptyQueue(),
    landRequested: false,
  });
  assert.equal(view.state, 'dropped');
  const lines = formatMergeQueueStatusLines(view);
  assert.match(lines.join('\n'), /Dropped/);
  assert.match(lines.join('\n'), /land` label was removed/);
  assert.equal(
    slotWaiting(
      {
        phase: 'review',
        issue: 12,
        branch: '12-c',
        worktree: '/tmp',
        owner: 'sdk',
        mergeQueueDrop: drop,
      },
      null,
      view,
    ),
    'you, to fix the merge-queue drop and re-land',
  );
});

test('mergeQueueStatusFingerprint changes when queue position moves', () => {
  const base = issueMergeQueueView({
    issue: 1,
    slot: { phase: 'landing', issue: 1, branch: '1-a', worktree: '/tmp', owner: 'sdk' },
    queue: {
      ...emptyQueue(),
      items: [{ issue: 1, branch: '1-a', enqueuedAt: 't', status: 'queued' }],
    },
  });
  const moved = issueMergeQueueView({
    issue: 1,
    slot: { phase: 'landing', issue: 1, branch: '1-a', worktree: '/tmp', owner: 'sdk' },
    queue: {
      ...emptyQueue(),
      items: [
        { issue: 2, branch: '2-b', enqueuedAt: 't2', status: 'queued' },
        { issue: 1, branch: '1-a', enqueuedAt: 't', status: 'queued' },
      ],
    },
  });
  assert.notEqual(mergeQueueStatusFingerprint(base), mergeQueueStatusFingerprint(moved));
});

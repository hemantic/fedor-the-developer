import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { emptyRegistry } from './registry.js';
import {
  clearStaleActiveBatch,
  decideMainGuard,
  emptyQueue,
  isInfraStartupFailure,
  issueFromBranch,
  loadQueue,
  parseQueue,
  pickQualityWorkflowRun,
  queuedItems,
  refreshMainGuard,
  selectBatch,
  refreshQueueNonEmptySince,
  shouldRequestRelease,
  shouldStartBatch,
  splitBatch,
} from './land.js';

async function withFakeHome(fn) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-land-'));
  const prev = process.env.HOME;
  process.env.HOME = home;
  const root = path.join(home, 'repo');
  fs.mkdirSync(root, { recursive: true });
  execFileSync('git', ['init'], { cwd: root, stdio: 'ignore' });
  try {
    return await fn(root);
  } finally {
    if (prev === undefined) {
      delete process.env.HOME;
    } else {
      process.env.HOME = prev;
    }
    fs.rmSync(home, { recursive: true, force: true });
  }
}

test('parseQueue fills defaults and keeps enqueue order', () => {
  const queue = parseQueue({
    items: [
      { issue: 2, branch: '2-b', enqueuedAt: '2026-01-02T00:00:00Z', status: 'queued' },
      { issue: 1, branch: '1-a', enqueuedAt: '2026-01-01T00:00:00Z', status: 'failed' },
      { issue: 'bad', branch: 'x' },
    ],
    active: null,
  });
  assert.equal(queue.items.length, 2);
  assert.equal(queue.items[0].issue, 2);
  assert.equal(queue.items[1].status, 'failed');
  assert.equal(queue.mainGuard.pausedClaiming, false);
  assert.equal(queue.lastEnqueueAt, null);
  assert.equal(queue.provenSha, null);
  assert.equal(queue.release?.requestedSha, null);
  assert.equal(queue.queueNonEmptySince, null);
});

test('empty and malformed queues normalize', () => {
  assert.deepEqual(parseQueue(null).items, []);
  assert.deepEqual(parseQueue({ items: 'nope' }).items, []);
  assert.equal(emptyQueue().active, null);
  assert.equal(emptyQueue().provenSha, null);
});

test('parseQueue keeps train and release fields', () => {
  const queue = parseQueue({
    items: [],
    lastEnqueueAt: '2026-01-01T00:00:00Z',
    provenSha: 'abc123',
    release: { requestedSha: 'abc123', requestedAt: '2026-01-01T01:00:00Z' },
    nextBatchSize: 2,
  });
  assert.equal(queue.lastEnqueueAt, '2026-01-01T00:00:00Z');
  assert.equal(queue.provenSha, 'abc123');
  assert.equal(queue.release.requestedSha, 'abc123');
  assert.equal(queue.release.requestedAt, '2026-01-01T01:00:00Z');
  assert.equal(queue.nextBatchSize, 2);
  assert.equal(parseQueue({ nextBatchSize: 0 }).nextBatchSize, null);
  assert.equal(
    parseQueue({ queueNonEmptySince: '2026-01-01T00:00:00Z' }).queueNonEmptySince,
    '2026-01-01T00:00:00Z',
  );
});

/** @returns {import('./land.js').QueueItem[]} */
function items(...rows) {
  return rows.map((row) => ({
    issue: row.issue,
    branch: row.branch,
    enqueuedAt: row.enqueuedAt || '',
    status: /** @type {import('./land.js').QueueItemStatus} */ (row.status),
  }));
}

test('queuedItems skips terminal statuses', () => {
  const list = items(
    { issue: 1, branch: '1-a', status: 'queued' },
    { issue: 2, branch: '2-b', status: 'testing' },
    { issue: 3, branch: '3-c', status: 'conflict' },
    { issue: 4, branch: '4-d', status: 'done' },
    { issue: 5, branch: '5-e', status: 'failed' },
  );
  assert.deepEqual(
    queuedItems(list).map((item) => item.issue),
    [1],
  );
});

test('selectBatch preserves order and honors maxSize', () => {
  const list = items(
    { issue: 10, branch: '10-a', enqueuedAt: 't1', status: 'queued' },
    { issue: 11, branch: '11-b', enqueuedAt: 't2', status: 'queued' },
    { issue: 12, branch: '12-c', enqueuedAt: 't3', status: 'conflict' },
    { issue: 13, branch: '13-d', enqueuedAt: 't4', status: 'queued' },
  );
  assert.deepEqual(
    selectBatch(list).map((item) => item.issue),
    [10, 11, 13],
  );
  assert.deepEqual(
    selectBatch(list, { maxSize: 1 }).map((item) => item.issue),
    [10],
  );
  assert.deepEqual(
    selectBatch(list, { maxSize: 2 }).map((item) => item.issue),
    [10, 11],
  );
});

test('splitBatch halves a failing multi-item batch', () => {
  const list = items(
    { issue: 1, branch: '1-a', status: 'testing' },
    { issue: 2, branch: '2-b', status: 'testing' },
    { issue: 3, branch: '3-c', status: 'testing' },
    { issue: 4, branch: '4-d', status: 'testing' },
  );
  const { left, right } = splitBatch(list);
  assert.deepEqual(
    left.map((item) => item.issue),
    [1, 2],
  );
  assert.deepEqual(
    right.map((item) => item.issue),
    [3, 4],
  );

  const odd = splitBatch(list.slice(0, 3));
  assert.deepEqual(
    odd.left.map((item) => item.issue),
    [1, 2],
  );
  assert.deepEqual(
    odd.right.map((item) => item.issue),
    [3],
  );

  assert.deepEqual(splitBatch(list.slice(0, 1)).right, []);
  assert.deepEqual(splitBatch([]).left, []);
});

test('conflict skip leaves remaining queued items selectable', () => {
  const list = items(
    { issue: 1, branch: '1-a', status: 'conflict' },
    { issue: 2, branch: '2-b', status: 'queued' },
    { issue: 3, branch: '3-c', status: 'queued' },
  );
  // After a conflict abort, the rest of the original batch that did not start
  // stays queued; selectBatch continues with survivors.
  assert.deepEqual(
    selectBatch(list).map((item) => item.issue),
    [2, 3],
  );
});

test('issueFromBranch reads the leading issue number', () => {
  assert.equal(issueFromBranch('123-slug'), 123);
  assert.equal(issueFromBranch('main'), null);
  assert.equal(issueFromBranch(''), null);
});

test('decideMainGuard dispatches at most once and adopts only a green run', () => {
  const expected = 'a'.repeat(40);
  const remote = 'b'.repeat(40);
  const first = decideMainGuard({ expectedSha: expected, remoteSha: remote, gate: 'absent' });
  assert.equal(first.dispatch, true);
  assert.equal(first.pausedClaiming, true);
  assert.equal(first.workflowDispatchedSha, remote);

  const second = decideMainGuard({
    expectedSha: expected,
    remoteSha: remote,
    pausedClaiming: true,
    workflowDispatchedSha: first.workflowDispatchedSha,
    gate: 'absent',
  });
  assert.equal(second.dispatch, false);

  const pending = decideMainGuard({ expectedSha: expected, remoteSha: remote, gate: 'pending' });
  assert.equal(pending.dispatch, false);
  assert.equal(pending.pending, true);
  assert.equal(pending.workflowDispatchedSha, null);

  const green = decideMainGuard({ expectedSha: expected, remoteSha: remote, gate: 'green' });
  assert.equal(green.adopted, true);
  assert.equal(green.dispatch, false);
  assert.equal(green.expectedSha, remote);
  assert.equal(green.pausedClaiming, false);

  const failed = decideMainGuard({ expectedSha: expected, remoteSha: remote, gate: 'failed' });
  assert.equal(failed.adopted, false);
  assert.equal(failed.dispatch, false);
  assert.equal(failed.expectedSha, expected);
  assert.match(failed.reason, /needs_input/);
});

test('pickQualityWorkflowRun keeps a completed success ahead of newer dispatches', () => {
  const picked = pickQualityWorkflowRun([
    { databaseId: 1, status: 'completed', conclusion: 'success' },
    { databaseId: 9, status: 'in_progress', conclusion: null },
    { databaseId: 8, status: 'completed', conclusion: 'cancelled' },
  ]);
  assert.equal(picked.databaseId, 1);
});

test('refreshMainGuard dispatches Quality once per unexpected SHA and adopts green', async () => {
  await withFakeHome(async (root) => {
    const queue = emptyQueue();
    queue.mainGuard.expectedSha = 'a'.repeat(40);
    let dispatches = 0;
    const absent = {
      remoteMainSha: () => 'b'.repeat(40),
      fetchQualityRun: () => null,
      dispatchWorkflow: () => {
        dispatches += 1;
      },
    };
    const first = await refreshMainGuard(root, queue, absent);
    assert.equal(first.dispatch, true);
    assert.equal(dispatches, 1);
    assert.equal(queue.mainGuard.pausedClaiming, true);
    assert.equal(loadQueue(root).mainGuard.workflowDispatchedSha, 'b'.repeat(40));
    const second = await refreshMainGuard(root, queue, absent);
    assert.equal(second.dispatch, false);
    assert.equal(dispatches, 1);

    const pendingQueue = emptyQueue();
    pendingQueue.mainGuard.expectedSha = 'a'.repeat(40);
    const pending = await refreshMainGuard(root, pendingQueue, {
      remoteMainSha: () => 'b'.repeat(40),
      fetchQualityRun: () => ({ status: 'in_progress', conclusion: null }),
      dispatchWorkflow: () => {
        dispatches += 1;
      },
    });
    assert.equal(pending.dispatch, false);
    assert.equal(pending.pending, true);
    assert.equal(dispatches, 1);
    assert.equal(pendingQueue.mainGuard.workflowDispatchedSha, null);

    const greenQueue = emptyQueue();
    greenQueue.mainGuard.expectedSha = 'a'.repeat(40);
    const green = await refreshMainGuard(root, greenQueue, {
      remoteMainSha: () => 'c'.repeat(40),
      fetchQualityRun: () => ({ status: 'completed', conclusion: 'success' }),
      dispatchWorkflow: () => {
        dispatches += 1;
      },
    });
    assert.equal(green.adopted, true);
    assert.equal(green.dispatch, false);
    assert.equal(dispatches, 1);
    assert.equal(greenQueue.mainGuard.expectedSha, 'c'.repeat(40));
    assert.equal(greenQueue.mainGuard.pausedClaiming, false);

    const failedQueue = emptyQueue();
    failedQueue.mainGuard.expectedSha = 'a'.repeat(40);
    const failed = await refreshMainGuard(root, failedQueue, {
      remoteMainSha: () => 'd'.repeat(40),
      fetchQualityRun: () => ({ status: 'completed', conclusion: 'failure' }),
      dispatchWorkflow: () => {
        dispatches += 1;
      },
    });
    assert.equal(failed.adopted, false);
    assert.equal(failed.dispatch, false);
    assert.equal(failedQueue.mainGuard.expectedSha, 'a'.repeat(40));
    assert.match(failedQueue.mainGuard.reason || '', /needs_input/);

    const throwing = emptyQueue();
    throwing.mainGuard.expectedSha = 'a'.repeat(40);
    let throws = 0;
    await refreshMainGuard(root, throwing, {
      remoteMainSha: () => 'e'.repeat(40),
      fetchQualityRun: () => null,
      dispatchWorkflow: () => {
        throws += 1;
        throw new Error('workflow_dispatch missing');
      },
    });
    const afterThrow = loadQueue(root);
    assert.equal(afterThrow.mainGuard.workflowDispatchedSha, 'e'.repeat(40));
    await refreshMainGuard(root, afterThrow, {
      remoteMainSha: () => 'e'.repeat(40),
      fetchQualityRun: () => null,
      dispatchWorkflow: () => {
        throws += 1;
      },
    });
    assert.equal(throws, 1);

    const cancelled = emptyQueue();
    cancelled.mainGuard.expectedSha = 'a'.repeat(40);
    /** @type {Array<{ status: string, conclusion: string|null }|null>} */
    const runs = [
      { status: 'in_progress', conclusion: null },
      { status: 'completed', conclusion: 'cancelled' },
      { status: 'completed', conclusion: 'cancelled' },
    ];
    let cancelledDispatches = 0;
    const cancelledDeps = {
      remoteMainSha: () => 'f'.repeat(40),
      fetchQualityRun: () => runs.shift() || null,
      dispatchWorkflow: () => {
        cancelledDispatches += 1;
      },
    };
    const seenPending = await refreshMainGuard(root, cancelled, cancelledDeps);
    assert.equal(seenPending.dispatch, false);
    assert.equal(cancelledDispatches, 0);
    const seenCancelled = await refreshMainGuard(root, cancelled, cancelledDeps);
    assert.equal(seenCancelled.dispatch, true);
    assert.equal(cancelledDispatches, 1);
    const seenAgain = await refreshMainGuard(root, cancelled, cancelledDeps);
    assert.equal(seenAgain.dispatch, false);
    assert.equal(cancelledDispatches, 1);
  });
});

test('clearStaleActiveBatch keeps a batch when one pull request is still open', async () => {
  await withFakeHome(async (root) => {
    const queue = emptyQueue();
    queue.active = {
      candidateSha: 'abc1234567890',
      branches: ['12-slug', '13-slug'],
      issues: [12, 13],
      startedAt: '2026-11-28T00:00:00.000Z',
      attempt: 1,
      mode: 'batch',
    };
    queue.items = [
      {
        issue: 12,
        branch: '12-slug',
        pr: 99,
        enqueuedAt: '2026-11-28T00:00:00.000Z',
        status: 'testing',
      },
      {
        issue: 14,
        branch: '14-slug',
        pr: null,
        enqueuedAt: '2026-11-28T00:00:00.000Z',
        status: 'queued',
      },
    ];
    let resets = 0;
    const result = await clearStaleActiveBatch(root, emptyRegistry(), queue, {
      isPrMerged: async (_root, item) => item.issue === 12,
      resetWorktree: () => {
        resets += 1;
      },
    });
    assert.equal(result.cleared, false);
    assert.equal(resets, 0);
    assert.equal(queue.active?.issues.length, 2);
    assert.equal(
      queue.items.some((item) => item.issue === 14 && item.status === 'queued'),
      true,
    );
  });
});

test('clearStaleActiveBatch drops active when every queued PR is merged', async () => {
  await withFakeHome(async (root) => {
    const queue = emptyQueue();
    queue.active = {
      candidateSha: 'abc1234567890',
      branches: ['12-slug'],
      issues: [12],
      startedAt: '2026-11-28T00:00:00.000Z',
      attempt: 1,
      mode: 'serial',
    };
    queue.items = [
      {
        issue: 12,
        branch: '12-slug',
        pr: 99,
        enqueuedAt: '2026-11-28T00:00:00.000Z',
        status: 'testing',
      },
    ];
    queue.mainGuard.expectedSha = 'oldsha';
    queue.mainGuard.pausedClaiming = true;
    /** @type {number[]} */
    const finalized = [];
    const result = await clearStaleActiveBatch(root, emptyRegistry(), queue, {
      isPrMerged: async () => true,
      resetWorktree: () => {},
      remoteMainSha: () => 'deadbeefdeadbeef',
      finalizeItem: async (_root, _registry, item) => {
        finalized.push(item.issue);
      },
    });
    assert.equal(result.cleared, true);
    assert.equal(queue.active, null);
    assert.equal(queue.mainGuard.expectedSha, 'deadbeefdeadbeef');
    assert.equal(queue.mainGuard.pausedClaiming, false);
    assert.deepEqual(finalized, [12]);
    const saved = loadQueue(root);
    assert.equal(saved.active, null);
    assert.equal(saved.mainGuard.expectedSha, 'deadbeefdeadbeef');
  });
});

test('clearStaleActiveBatch keeps active when a pull request is still open', async () => {
  await withFakeHome(async (root) => {
    const queue = emptyQueue();
    queue.active = {
      candidateSha: 'abc1234567890',
      branches: ['12-slug'],
      issues: [12],
      startedAt: '2026-11-28T00:00:00.000Z',
      attempt: 1,
      mode: 'serial',
    };
    queue.items = [
      {
        issue: 12,
        branch: '12-slug',
        pr: 99,
        enqueuedAt: '2026-11-28T00:00:00.000Z',
        status: 'testing',
      },
    ];
    let resets = 0;
    const result = await clearStaleActiveBatch(root, emptyRegistry(), queue, {
      isPrMerged: async () => false,
      resetWorktree: () => {
        resets += 1;
      },
    });
    assert.equal(result.cleared, false);
    assert.equal(resets, 0);
    assert.equal(queue.active?.candidateSha, 'abc1234567890');
  });
});

test('isInfraStartupFailure detects empty completed runs', () => {
  assert.equal(isInfraStartupFailure(null), true);
  assert.equal(isInfraStartupFailure({ status: 'completed', jobs: 0 }), true);
  assert.equal(isInfraStartupFailure({ status: 'in_progress', jobs: null }), false);
  assert.equal(
    isInfraStartupFailure({ status: 'completed', conclusion: 'failure', jobs: 3 }),
    false,
  );
});

/**
 * @param {Omit<Partial<import('./land.js').MergeQueue>, 'mainGuard' | 'release'> & {
 *   mainGuard?: Partial<import('./land.js').MergeQueue['mainGuard']>,
 *   release?: Partial<NonNullable<import('./land.js').MergeQueue['release']>>,
 * }} [overrides]
 * @returns {import('./land.js').MergeQueue}
 */
function queue(overrides = {}) {
  const base = emptyQueue();
  return {
    ...base,
    ...overrides,
    mainGuard: {
      ...base.mainGuard,
      ...(overrides.mainGuard || {}),
    },
    release: {
      ...base.release,
      ...(overrides.release || {}),
    },
  };
}

test('refreshQueueNonEmptySince tracks busy stretch and clears when idle', () => {
  const busy = queue({
    items: items({
      issue: 1,
      branch: '1-a',
      enqueuedAt: '2026-01-01T00:00:00Z',
      status: 'queued',
    }),
  });
  refreshQueueNonEmptySince(busy, { now: Date.parse('2026-01-01T03:00:00Z') });
  assert.equal(Date.parse(busy.queueNonEmptySince), Date.parse('2026-01-01T00:00:00Z'));
  refreshQueueNonEmptySince(busy, { now: Date.parse('2026-01-01T04:00:00Z') });
  assert.equal(Date.parse(busy.queueNonEmptySince), Date.parse('2026-01-01T00:00:00Z'));
  const idle = queue({ provenSha: 'abc' });
  refreshQueueNonEmptySince(idle);
  assert.equal(idle.queueNonEmptySince, null);
});

test('shouldRequestRelease cuts intermediate release after busy hold', () => {
  const threeHours = 10_800_000;
  const base = {
    provenSha: 'abc',
    mainGuard: { expectedSha: 'abc', pausedClaiming: false, reason: null },
    queueNonEmptySince: '2026-01-01T00:00:00Z',
    items: items({
      issue: 1,
      branch: '1-a',
      enqueuedAt: '2026-01-01T02:00:00Z',
      status: 'queued',
    }),
  };
  assert.equal(
    shouldRequestRelease(queue(base), {
      now: Date.parse('2026-01-01T02:59:59Z'),
      releaseHoldMs: threeHours,
    }),
    false,
  );
  assert.equal(
    shouldRequestRelease(queue(base), {
      now: Date.parse('2026-01-01T03:00:01Z'),
      releaseHoldMs: threeHours,
    }),
    true,
  );
  assert.equal(
    shouldRequestRelease(
      queue({
        ...base,
        active: {
          candidateSha: 'def',
          branches: ['2-b'],
          issues: [2],
          startedAt: '2026-01-01T01:00:00Z',
          attempt: 1,
        },
      }),
      { now: Date.parse('2026-01-01T04:00:00Z'), releaseHoldMs: threeHours },
    ),
    false,
  );
  assert.equal(
    shouldRequestRelease(
      queue({
        ...base,
        release: { requestedSha: 'abc', requestedAt: '2026-01-01T01:00:00Z' },
      }),
      { now: Date.parse('2026-01-01T04:00:00Z'), releaseHoldMs: 0 },
    ),
    false,
  );
});

test('shouldStartBatch waits for quiet unless max hold elapsed', () => {
  const now = Date.parse('2026-01-01T00:10:00Z');
  const held = queue({
    lastEnqueueAt: '2026-01-01T00:09:00Z',
    items: items({
      issue: 1,
      branch: '1-a',
      enqueuedAt: '2026-01-01T00:09:00Z',
      status: 'queued',
    }),
  });
  assert.equal(shouldStartBatch(held, { now, quietMs: 180_000, maxHoldMs: 1_200_000 }), false);

  const quiet = queue({
    lastEnqueueAt: '2026-01-01T00:06:00Z',
    items: items({
      issue: 1,
      branch: '1-a',
      enqueuedAt: '2026-01-01T00:06:00Z',
      status: 'queued',
    }),
  });
  assert.equal(shouldStartBatch(quiet, { now, quietMs: 180_000, maxHoldMs: 1_200_000 }), true);

  const maxHold = queue({
    lastEnqueueAt: '2026-01-01T00:09:30Z',
    items: items({
      issue: 1,
      branch: '1-a',
      enqueuedAt: '2026-01-01T00:00:00Z',
      status: 'queued',
    }),
  });
  assert.equal(shouldStartBatch(maxHold, { now, quietMs: 180_000, maxHoldMs: 600_000 }), true);
});

test('shouldStartBatch refuses paused guard, active train, or empty queue', () => {
  const now = Date.parse('2026-01-01T00:10:00Z');
  assert.equal(
    shouldStartBatch(
      queue({
        mainGuard: { expectedSha: 'a', pausedClaiming: true, reason: 'paused' },
        lastEnqueueAt: '2026-01-01T00:00:00Z',
        items: items({
          issue: 1,
          branch: '1-a',
          enqueuedAt: '2026-01-01T00:00:00Z',
          status: 'queued',
        }),
      }),
      { now, quietMs: 0, maxHoldMs: 0 },
    ),
    false,
  );
  assert.equal(
    shouldStartBatch(
      queue({
        active: {
          candidateSha: 'abc',
          branches: ['1-a'],
          issues: [1],
          startedAt: '2026-01-01T00:00:00Z',
          attempt: 1,
        },
        lastEnqueueAt: '2026-01-01T00:00:00Z',
        items: items({
          issue: 2,
          branch: '2-b',
          enqueuedAt: '2026-01-01T00:00:00Z',
          status: 'queued',
        }),
      }),
      { now, quietMs: 0, maxHoldMs: 0 },
    ),
    false,
  );
  assert.equal(shouldStartBatch(queue(), { now, quietMs: 0, maxHoldMs: 0 }), false);
});

test('shouldRequestRelease waits for quiet empty proven tip', () => {
  const now = Date.parse('2026-01-01T00:10:00Z');
  assert.equal(
    shouldRequestRelease(
      queue({
        provenSha: 'abc',
        mainGuard: { expectedSha: 'abc', pausedClaiming: false, reason: null },
        lastEnqueueAt: '2026-01-01T00:06:00Z',
      }),
      { now, quietMs: 180_000 },
    ),
    true,
  );
  assert.equal(
    shouldRequestRelease(
      queue({
        provenSha: 'abc',
        mainGuard: { expectedSha: 'abc', pausedClaiming: false, reason: null },
        lastEnqueueAt: '2026-01-01T00:09:00Z',
      }),
      { now, quietMs: 180_000 },
    ),
    false,
  );
  assert.equal(
    shouldRequestRelease(
      queue({
        provenSha: 'abc',
        mainGuard: { expectedSha: 'abc', pausedClaiming: false, reason: null },
        lastEnqueueAt: '2026-01-01T00:00:00Z',
        release: { requestedSha: 'abc' },
      }),
      { now, quietMs: 0 },
    ),
    false,
  );
  assert.equal(
    shouldRequestRelease(
      queue({
        provenSha: 'abc',
        mainGuard: { expectedSha: 'abc', pausedClaiming: false, reason: null },
        lastEnqueueAt: '2026-01-01T00:00:00Z',
        items: items({
          issue: 1,
          branch: '1-a',
          enqueuedAt: '2026-01-01T00:00:00Z',
          status: 'queued',
        }),
      }),
      { now, quietMs: 0 },
    ),
    false,
  );
  assert.equal(
    shouldRequestRelease(
      queue({
        provenSha: 'abc',
        mainGuard: { expectedSha: 'abc', pausedClaiming: true, reason: 'paused' },
        lastEnqueueAt: '2026-01-01T00:00:00Z',
      }),
      { now, quietMs: 0 },
    ),
    false,
  );
  assert.equal(
    shouldRequestRelease(
      queue({
        provenSha: 'abc',
        mainGuard: { expectedSha: 'def', pausedClaiming: false, reason: null },
        lastEnqueueAt: '2026-01-01T00:00:00Z',
      }),
      { now, quietMs: 0 },
    ),
    false,
  );
});

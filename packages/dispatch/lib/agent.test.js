import assert from 'node:assert/strict';
import test from 'node:test';
import {
  buildFixCiPrompt,
  clearDeadLaunchPid,
  freshChatIssueBody,
  isInfraRunError,
  normalizeRunStatus,
} from './agent.js';

test('freshChatIssueBody keeps short bodies and truncates long carry-heavy issues', () => {
  const prev = process.env.DISPATCH_FRESH_CHAT_BODY_MAX;
  process.env.DISPATCH_FRESH_CHAT_BODY_MAX = '32';
  try {
    assert.equal(freshChatIssueBody(42, 'short'), 'short');
    const long = 'x'.repeat(40);
    const trimmed = freshChatIssueBody(42, long);
    assert.ok(trimmed.startsWith('x'.repeat(32)));
    assert.match(trimmed, /gh issue view 42/);
    assert.doesNotMatch(
      buildFixCiPrompt({
        issue: 42,
        title: 'T',
        body: long,
        failedChecks: ['Lint'],
      }),
      /x{40}/,
    );
  } finally {
    if (prev === undefined) {
      delete process.env.DISPATCH_FRESH_CHAT_BODY_MAX;
    } else {
      process.env.DISPATCH_FRESH_CHAT_BODY_MAX = prev;
    }
  }
});

test('clearDeadLaunchPid drops a dead spawn pid without run-meta', () => {
  const slot = { launch: { pid: 4242, startedAt: '2026-01-01T00:00:00.000Z' } };
  assert.equal(
    clearDeadLaunchPid(slot, null, () => false),
    true,
  );
  assert.equal(slot.launch, undefined);
  assert.equal(
    clearDeadLaunchPid({ launch: { pid: 1 } }, { runId: 'run-1' }, () => false),
    false,
  );
});

test('a known run status passes through', () => {
  for (const status of ['running', 'finished', 'error', 'cancelled', 'unknown']) {
    assert.equal(normalizeRunStatus(status), status);
  }
});

test('anything else becomes unknown, so decide can match exhaustively', () => {
  // 'queued' and the American spelling are both plausible from the SDK; both
  // used to flow into `decide` verbatim and match no branch.
  assert.equal(normalizeRunStatus('queued'), 'unknown');
  assert.equal(normalizeRunStatus('canceled'), 'unknown');
  assert.equal(normalizeRunStatus(''), 'unknown');
  assert.equal(normalizeRunStatus(undefined), 'unknown');
  assert.equal(normalizeRunStatus(null), 'unknown');
  assert.equal(normalizeRunStatus(7), 'unknown');
});

test('isInfraRunError recognizes bb server and provider gaps', () => {
  assert.equal(isInfraRunError('bb server unreachable: server_unreachable'), true);
  assert.equal(isInfraRunError('adapters.agent.bb.provider is required when kind is bb'), true);
  assert.equal(isInfraRunError('bb binary not found (/missing/bb)'), true);
  assert.equal(isInfraRunError('CLI agent binary not found (agent, cursor-agent, cursor)'), true);
  assert.equal(isInfraRunError('Timed out waiting for agent run to start (run-meta.json)'), true);
  assert.equal(isInfraRunError('the agent wrote a bad plan'), false);
});

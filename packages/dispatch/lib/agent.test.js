import assert from 'node:assert/strict';
import test from 'node:test';
import {
  clearDeadLaunchPid,
  isDispatchAgentCommand,
  isInfraRunError,
  normalizeRunStatus,
} from './agent.js';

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
  assert.equal(isInfraRunError('claude binary not found (claude)'), true);
  assert.equal(isInfraRunError('Not logged in · Please run /login'), true);
  assert.equal(isInfraRunError('Timed out waiting for agent run to start (run-meta.json)'), true);
  assert.equal(isInfraRunError('the agent wrote a bad plan'), false);
});

test('dispatch agent commands include the claude watcher', () => {
  assert.equal(isDispatchAgentCommand('node /pkg/run-agent.js --worktree /tmp'), true);
  assert.equal(isDispatchAgentCommand('node /pkg/run-agent-bb.js --root /tmp'), true);
  assert.equal(isDispatchAgentCommand('node /pkg/run-agent-claude.js --root /tmp'), true);
  assert.equal(isDispatchAgentCommand('claude'), false);
});

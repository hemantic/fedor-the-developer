import assert from 'node:assert/strict';
import test from 'node:test';
import {
  INFRA_FAILURES_BEFORE_PAUSE,
  infraPaused,
  noteInfraFailure,
  provisionFailureOutcome,
} from './backoff.js';

test('provision failures wait 2, 10, then 30 minutes and then block', () => {
  assert.deepEqual(provisionFailureOutcome(0), {
    failures: 1,
    blocked: false,
    delayMs: 2 * 60 * 1000,
  });
  assert.deepEqual(provisionFailureOutcome(1), {
    failures: 2,
    blocked: false,
    delayMs: 10 * 60 * 1000,
  });
  assert.deepEqual(provisionFailureOutcome(2), {
    failures: 3,
    blocked: false,
    delayMs: 30 * 60 * 1000,
  });
  assert.equal(provisionFailureOutcome(3).blocked, true);
  assert.equal(provisionFailureOutcome(3).delayMs, null);
});

test('repeated SDK start failures pause the dispatcher', () => {
  let infra = { consecutiveStartFailures: 0, pausedUntil: null };
  for (let i = 0; i < INFRA_FAILURES_BEFORE_PAUSE - 1; i++) {
    infra = noteInfraFailure(infra, 0);
    assert.equal(infraPaused(infra, 0), false);
  }
  infra = noteInfraFailure(infra, 0);
  assert.equal(infraPaused(infra, 0), true);
  assert.equal(infraPaused(infra, Date.parse(infra.pausedUntil) + 1), false);
});

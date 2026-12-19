import assert from 'node:assert/strict';
import test from 'node:test';
import { collectSoftHints, shouldSpawnHealJudge } from './heal-digest.js';

function baseSnap(overrides = {}) {
  return {
    now: Date.now(),
    daemonAlive: true,
    tickAgeSeconds: 10,
    claimable: 0,
    inFlight: 0,
    inFlightMax: 5,
    registry: { slots: [], infra: {} },
    mergeQueue: { items: [], active: null },
    ...overrides,
  };
}

test('collectSoftHints flags blocked slots and young absent CI gates', () => {
  const snap = baseSnap({
    registry: {
      slots: [
        {
          issue: 100,
          phase: 'blocked',
          parkClass: 'resume_budget_exhausted',
        },
        {
          issue: 101,
          phase: 'awaiting_ci',
          lastGate: 'absent',
          awaitingCiSince: new Date(Date.now() - 60_000).toISOString(),
        },
      ],
      infra: {},
    },
  });
  const hints = collectSoftHints(snap, { now: Date.now() });
  assert.ok(hints.some((h) => h.code === 'blocked_operator_wait' && h.issue === 100));
  assert.ok(hints.some((h) => h.code === 'ci_gate_absent' && h.issue === 101));
});

test('shouldSpawnHealJudge spawns on soft hints while heuristics are idle_done', () => {
  const snap = baseSnap({
    claimable: 0,
    inFlight: 1,
    registry: { slots: [{ issue: 50, phase: 'implement', owner: 'sdk' }], infra: {} },
  });
  /** @type {import('./health.js').HealthResult} */
  const health = {
    verdict: 'idle_done',
    reasons: [],
    checkedAt: new Date().toISOString(),
    progressing: false,
  };
  const softHints = [{ code: 'blocked_slot', message: '#50 blocked' }];
  assert.equal(shouldSpawnHealJudge({ health, snap, softHints, playbookRemaining: [] }), true);
});

test('shouldSpawnHealJudge defers CI stall under main guard until two strikes', () => {
  const snap = baseSnap({
    mainGuard: 1,
    mergeQueue: { mainGuard: { pausedClaiming: true }, items: [], active: null },
  });
  /** @type {import('./health.js').HealthResult} */
  const health = {
    verdict: 'degraded',
    reasons: [
      { code: 'awaiting_ci_stall', message: '#42 stuck', issue: 42 },
      { code: 'claim_stall', message: 'claimable' },
    ],
    checkedAt: new Date().toISOString(),
    progressing: false,
  };
  assert.equal(
    shouldSpawnHealJudge({ health, snap, softHints: [], playbookRemaining: [], strikes: 1 }),
    false,
  );
  assert.equal(
    shouldSpawnHealJudge({ health, snap, softHints: [], playbookRemaining: [], strikes: 2 }),
    true,
  );
});

test('shouldSpawnHealJudge stays quiet during main-guard pause', () => {
  const snap = baseSnap({ claimable: 0, inFlight: 0 });
  /** @type {import('./health.js').HealthResult} */
  const health = {
    verdict: 'paused',
    reasons: [{ code: 'main_guard', message: 'paused' }],
    checkedAt: new Date().toISOString(),
    progressing: false,
  };
  assert.equal(shouldSpawnHealJudge({ health, snap, softHints: [], playbookRemaining: [] }), false);
});

test('shouldSpawnHealJudge defers merge_queue_stall until DISPATCH_HEAL_STRIKES', () => {
  const prev = process.env.DISPATCH_HEAL_STRIKES;
  process.env.DISPATCH_HEAL_STRIKES = '2';
  try {
    const snap = baseSnap();
    /** @type {import('./health.js').HealthReason} */
    const mqStall = { code: 'merge_queue_stall', message: 'merge queue unfinished' };
    /** @type {import('./health.js').HealthResult} */
    const health = {
      verdict: 'degraded',
      reasons: [mqStall],
      checkedAt: new Date().toISOString(),
      progressing: false,
    };
    const base = { health, snap, softHints: [], playbookRemaining: [mqStall] };
    assert.equal(shouldSpawnHealJudge({ ...base, strikes: 1 }), false);
    assert.equal(shouldSpawnHealJudge({ ...base, strikes: 2 }), true);
  } finally {
    if (prev === undefined) {
      delete process.env.DISPATCH_HEAL_STRIKES;
    } else {
      process.env.DISPATCH_HEAL_STRIKES = prev;
    }
  }
});

test('shouldSpawnHealJudge stays quiet during healthy dispatch load', () => {
  const snap = baseSnap({
    claimable: 3,
    inFlight: 5,
    registry: {
      slots: [{ issue: 50, phase: 'implement', owner: 'sdk' }],
      infra: {},
    },
  });
  /** @type {import('./health.js').HealthResult} */
  const health = {
    verdict: 'progressing',
    reasons: [],
    checkedAt: new Date().toISOString(),
    progressing: true,
  };
  assert.equal(
    shouldSpawnHealJudge({ health, snap, softHints: [], playbookRemaining: [] }),
    false,
  );
});

test('shouldSpawnHealJudge ignores resume-budget blocked slots', () => {
  const snap = baseSnap({ claimable: 0, inFlight: 0 });
  /** @type {import('./health.js').HealthResult} */
  const health = {
    verdict: 'idle_done',
    reasons: [],
    checkedAt: new Date().toISOString(),
    progressing: false,
  };
  const softHints = [
    {
      code: 'blocked_operator_wait',
      issue: 100,
      message: '#100 blocked (resume_budget_exhausted)',
    },
  ];
  assert.equal(shouldSpawnHealJudge({ health, snap, softHints, playbookRemaining: [] }), false);
});

test('shouldSpawnHealJudge spawns immediately on false_needs_input', () => {
  const snap = baseSnap();
  /** @type {import('./health.js').HealthReason} */
  const reason = { code: 'false_needs_input', message: '1 slot with green Quality' };
  /** @type {import('./health.js').HealthResult} */
  const health = {
    verdict: 'degraded',
    reasons: [reason],
    checkedAt: new Date().toISOString(),
    progressing: false,
  };
  assert.equal(
    shouldSpawnHealJudge({
      health,
      snap,
      softHints: [],
      playbookRemaining: [reason],
      strikes: 1,
    }),
    true,
  );
});

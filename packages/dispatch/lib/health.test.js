import assert from 'node:assert/strict';
import test from 'node:test';
import { evaluateHealth } from './health.js';

function baseSnap(overrides = {}) {
  return {
    now: Date.parse('2026-11-13T12:00:00.000Z'),
    daemonAlive: true,
    tickAgeSeconds: 10,
    claimable: 0,
    inFlight: 0,
    inFlightMax: 5,
    awaitingCi: 0,
    landing: 0,
    mqDepth: 0,
    mqOldestAge: 0,
    mergeQueue: { items: [], active: null, mainGuard: { pausedClaiming: false } },
    falseNeedsInput: 0,
    gitBare: 0,
    runStale: 0,
    outcomeInvalid: 0,
    rateLimited: 0,
    sdkPaused: 0,
    mainGuard: 0,
    registry: { slots: [], infra: {} },
    summary: {},
    ...overrides,
  };
}

test('evaluateHealth: idle_done when nothing to do', () => {
  const result = evaluateHealth(baseSnap(), { tickInterval: 60_000, stallMs: 30 * 60_000 });
  assert.equal(result.verdict, 'idle_done');
  assert.equal(result.reasons.length, 0);
});

test('evaluateHealth: progressing when an SDK run is active', () => {
  const result = evaluateHealth(
    baseSnap({
      inFlight: 1,
      registry: {
        slots: [
          {
            issue: 1,
            phase: 'implement',
            owner: 'sdk',
            // Recent claim so the slot is not also an idle stall.
            claimedAt: '2026-11-13T11:50:00.000Z',
            worktree: null,
          },
        ],
        infra: {},
      },
      summary: { updated: [1] },
    }),
    { now: Date.parse('2026-11-13T12:00:00.000Z'), tickInterval: 60_000, stallMs: 30 * 60_000 },
  );
  assert.equal(result.verdict, 'progressing');
});

test('evaluateHealth: paused on rate limit', () => {
  const result = evaluateHealth(baseSnap({ rateLimited: 1, claimable: 2 }), {
    tickInterval: 60_000,
    stallMs: 30 * 60_000,
  });
  assert.equal(result.verdict, 'paused');
  assert.equal(result.reasons[0].code, 'rate_limited');
});

test('evaluateHealth: degraded on git bare', () => {
  const result = evaluateHealth(baseSnap({ gitBare: 1, claimable: 1, inFlight: 1 }), {
    tickInterval: 60_000,
    stallMs: 30 * 60_000,
  });
  assert.equal(result.verdict, 'degraded');
  assert.ok(result.reasons.some((r) => r.code === 'git_bare'));
});

test('evaluateHealth: hard git_bare beats rate_limited pause', () => {
  const result = evaluateHealth(baseSnap({ gitBare: 1, rateLimited: 1, claimable: 2 }), {
    tickInterval: 60_000,
    stallMs: 30 * 60_000,
  });
  assert.equal(result.verdict, 'degraded');
  assert.ok(result.reasons.some((r) => r.code === 'git_bare'));
  assert.equal(
    result.reasons.some((r) => r.code === 'rate_limited'),
    false,
  );
});

test('evaluateHealth: keeps awaiting_ci stall while another slot progresses', () => {
  const now = Date.parse('2026-11-13T12:00:00.000Z');
  const result = evaluateHealth(
    baseSnap({
      inFlight: 2,
      awaitingCi: 1,
      summary: { updated: [99] },
      registry: {
        slots: [
          {
            issue: 42,
            phase: 'awaiting_ci',
            owner: 'sdk',
            lastGate: 'pending',
            awaitingCiSince: '2026-11-13T10:00:00.000Z',
            claimedAt: '2026-11-13T09:00:00.000Z',
          },
          {
            issue: 99,
            phase: 'implement',
            owner: 'sdk',
            claimedAt: '2026-11-13T11:50:00.000Z',
          },
        ],
        infra: {},
      },
    }),
    { now, tickInterval: 60_000, stallMs: 30 * 60_000 },
  );
  assert.equal(result.verdict, 'degraded');
  assert.equal(result.progressing, true);
  assert.ok(result.reasons.some((r) => r.code === 'awaiting_ci_stall' && r.issue === 42));
});

test('evaluateHealth: degraded on false needs_input with green gate', () => {
  const result = evaluateHealth(
    baseSnap({
      falseNeedsInput: 1,
      registry: {
        slots: [
          {
            issue: 278,
            phase: 'needs_input',
            owner: 'sdk',
            lastGate: 'green',
            claimedAt: '2026-11-13T10:00:00.000Z',
          },
        ],
        infra: {},
      },
    }),
    { tickInterval: 60_000, stallMs: 30 * 60_000 },
  );
  assert.equal(result.verdict, 'degraded');
  assert.ok(result.reasons.some((r) => r.code === 'false_needs_input'));
});

test('evaluateHealth: degraded when claimable work sits with free capacity', () => {
  const result = evaluateHealth(
    baseSnap({
      claimable: 3,
      inFlight: 0,
      summary: { claimed: [] },
    }),
    { tickInterval: 60_000, stallMs: 30 * 60_000 },
  );
  assert.equal(result.verdict, 'degraded');
  assert.ok(result.reasons.some((r) => r.code === 'claim_stall'));
});

test('evaluateHealth: progressing when merge queue batch is young despite old enqueue', () => {
  const now = Date.parse('2026-11-13T12:00:00.000Z');
  const result = evaluateHealth(
    baseSnap({
      mqDepth: 1,
      mqOldestAge: 45 * 60,
      mergeQueue: {
        items: [{ issue: 716, status: 'testing' }],
        active: { startedAt: '2026-11-13T11:40:00.000Z', candidateSha: 'abc' },
        mainGuard: { pausedClaiming: false },
      },
    }),
    { now, tickInterval: 60_000, stallMs: 30 * 60_000 },
  );
  assert.equal(result.verdict, 'progressing');
  assert.equal(result.reasons.length, 0);
});

test('evaluateHealth: transient GitHub fetch errors with review slots stay idle', () => {
  const slots = Array.from({ length: 7 }, (_, index) => ({
    issue: 880 + index,
    phase: 'review',
    owner: 'sdk',
    lastGate: 'green',
    claimedAt: '2026-11-28T10:00:00.000Z',
  }));
  const result = evaluateHealth(
    baseSnap({
      claimable: 0,
      registry: { slots, infra: {} },
      mergeQueue: { items: [], active: null, mainGuard: { pausedClaiming: false } },
      summary: {
        errors: [{ step: 'fetch', error: 'error connecting to api.github.com' }],
      },
    }),
    { tickInterval: 60_000, stallMs: 30 * 60_000, infraTransientStreak: 7 },
  );
  assert.equal(result.verdict, 'idle_done');
  assert.equal(
    result.reasons.some((reason) => reason.code === 'tick_errors'),
    false,
  );
});

test('evaluateHealth: transient fetch degrades only after three ticks with work in flight', () => {
  const now = Date.parse('2026-11-13T12:00:00.000Z');
  const snap = baseSnap({
    now,
    inFlight: 1,
    claimable: 0,
    registry: {
      slots: [
        {
          issue: 1,
          phase: 'implement',
          owner: 'sdk',
          claimedAt: '2026-11-13T11:50:00.000Z',
        },
      ],
      infra: {},
    },
    summary: {
      errors: [{ step: 'fetch', error: 'error connecting to api.github.com' }],
    },
  });
  const early = evaluateHealth(snap, {
    now,
    tickInterval: 60_000,
    stallMs: 30 * 60_000,
    infraTransientStreak: 1,
  });
  assert.equal(
    early.reasons.some((reason) => reason.code === 'tick_errors'),
    false,
  );

  const later = evaluateHealth(snap, {
    now,
    tickInterval: 60_000,
    stallMs: 30 * 60_000,
    infraTransientStreak: 3,
  });
  assert.equal(later.verdict, 'degraded');
  assert.ok(later.reasons.some((reason) => reason.code === 'tick_errors'));
});

test('evaluateHealth: main-guard stays paused when nothing is claimable', () => {
  const result = evaluateHealth(
    baseSnap({
      claimable: 0,
      mainGuard: 1,
      mergeQueue: {
        items: [],
        active: null,
        mainGuard: {
          pausedClaiming: true,
          reason: 'main at abc1234 failed Quality; claiming paused until needs_input',
        },
      },
    }),
    { tickInterval: 60_000, stallMs: 30 * 60_000 },
  );
  assert.equal(result.verdict, 'paused');
  assert.equal(result.reasons[0].code, 'main_guard');
  assert.match(result.reasons[0].message, /failed Quality/);
});

test('evaluateHealth: a main-guard claim pause is paused, not tick_errors', () => {
  const result = evaluateHealth(
    baseSnap({
      claimable: 2,
      mainGuard: 1,
      mergeQueue: {
        items: [],
        active: null,
        mainGuard: { pausedClaiming: true, reason: 'main moved to abc1234 without merge queue' },
      },
      summary: {
        errors: [{ step: 'claim', error: 'main guard paused claiming' }],
      },
    }),
    { tickInterval: 60_000, stallMs: 30 * 60_000 },
  );
  assert.equal(result.verdict, 'paused');
  assert.equal(result.reasons[0].code, 'main_guard');
  assert.equal(
    result.reasons.some((reason) => reason.code === 'tick_errors'),
    false,
  );
});

test('evaluateHealth: pending CI with in-flight qualityRunStatus is not a stall', () => {
  const now = Date.parse('2026-11-13T12:00:00.000Z');
  const result = evaluateHealth(
    baseSnap({
      inFlight: 1,
      awaitingCi: 1,
      registry: {
        slots: [
          {
            issue: 42,
            phase: 'awaiting_ci',
            owner: 'sdk',
            lastGate: 'pending',
            qualityRunStatus: 'queued',
            qualityRunId: 123,
            awaitingCiSince: '2026-11-13T10:00:00.000Z',
            claimedAt: '2026-11-13T09:00:00.000Z',
          },
        ],
        infra: {},
      },
    }),
    { now, tickInterval: 60_000, stallMs: 30 * 60_000 },
  );
  assert.equal(result.verdict, 'progressing');
  assert.equal(
    result.reasons.some((r) => r.code === 'awaiting_ci_stall'),
    false,
  );
});

test('evaluateHealth: degraded on awaiting_ci stall', () => {
  const now = Date.parse('2026-11-13T12:00:00.000Z');
  const result = evaluateHealth(
    baseSnap({
      inFlight: 1,
      awaitingCi: 1,
      registry: {
        slots: [
          {
            issue: 42,
            phase: 'awaiting_ci',
            owner: 'sdk',
            lastGate: 'pending',
            awaitingCiSince: '2026-11-13T10:00:00.000Z',
            claimedAt: '2026-11-13T09:00:00.000Z',
          },
        ],
        infra: {},
      },
    }),
    { now, tickInterval: 60_000, stallMs: 30 * 60_000 },
  );
  assert.equal(result.verdict, 'degraded');
  assert.ok(result.reasons.some((r) => r.code === 'awaiting_ci_stall' && r.issue === 42));
});

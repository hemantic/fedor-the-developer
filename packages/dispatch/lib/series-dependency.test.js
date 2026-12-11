import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { decide } from './decide.js';
import { dispatchHome } from './paths.js';
import {
  backfillParkClassInEvents,
  classifyNeedsInputEventRow,
  followUpNudgeGuardActive,
  maybeBackfillParkClass,
} from './series-dependency.js';
import { backfillParkClassLogPath, backfillParkClassStatePath, registryPath } from './paths.js';

/**
 * @param {Partial<import('./decide.js').Observations>} [overrides]
 * @returns {import('./decide.js').Observations}
 */
function obs(overrides = {}) {
  return {
    runStatus: 'finished',
    runTimedOut: false,
    launchInFlight: false,
    atCapacity: false,
    operatorComments: [],
    approved: false,
    retryRequested: false,
    landRequested: false,
    pullRequest: 'none',
    issueClosed: false,
    hasPr: true,
    gate: 'pending',
    conflicting: false,
    worktreeExists: true,
    provisionStatus: 'idle',
    provisionAlive: false,
    provisionAttempts: 0,
    provisionBlocked: false,
    provisionInfra: false,
    provisionError: '',
    provisionReady: true,
    agentNeedsInput: false,
    resumesUsed: 0,
    prepushResumesUsed: 0,
    conflictResumesUsed: 0,
    maxResumes: 4,
    ciLastChanceUsed: false,
    infraRunError: false,
    infraPaused: false,
    prClosedWithoutMerge: false,
    worktreeDirty: false,
    ciHoldExpired: false,
    outcome: null,
    failureClass: null,
    failedChecks: [],
    sameFailureSignature: false,
    ciWatchdogExpired: false,
    hasCommitsToPublish: false,
    infraRerunUsed: false,
    inheritedNotified: false,
    seriesDependencyResolved: false,
    followUpCount: 0,
    ...overrides,
  };
}

/**
 * @param {Partial<import('./registry.js').Slot>} [overrides]
 * @returns {import('./registry.js').Slot}
 */
function slot(overrides = {}) {
  return {
    issue: 1,
    branch: '1-task',
    worktree: '/tmp/1-task',
    phase: 'implement',
    owner: 'sdk',
    fast: true,
    ...overrides,
  };
}

/**
 * @param {(root: string) => void} fn
 */
function withFakeHome(fn) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-park-'));
  const prev = process.env.HOME;
  process.env.HOME = home;
  const root = path.join(home, 'repo');
  fs.mkdirSync(root, { recursive: true });
  try {
    fn(root);
  } finally {
    process.env.HOME = prev;
    fs.rmSync(home, { recursive: true, force: true });
  }
}

test('backfillParkClassInEvents adds park_class from reason text', () => {
  withFakeHome((root) => {
    const eventsDir = path.join(dispatchHome(root), 'events');
    fs.mkdirSync(eventsDir, { recursive: true });
    const at = new Date().toISOString();
    fs.writeFileSync(
      path.join(eventsDir, '99.jsonl'),
      `${JSON.stringify({ type: 'needs_input', at, reason: 'Quality failed: PHP tests.' })}\n`,
    );
    const result = backfillParkClassInEvents(root, { dryRun: false });
    assert.equal(result.updatedRows, 1);
    const rows = fs
      .readFileSync(path.join(eventsDir, '99.jsonl'), 'utf8')
      .trim()
      .split('\n')
      .map((line) => JSON.parse(line));
    assert.equal(rows[0].park_class, 'quality_exhausted');
  });
});

test('backfillParkClassInEvents dry-run reports rows and does not write', () => {
  withFakeHome((root) => {
    const eventsDir = path.join(dispatchHome(root), 'events');
    fs.mkdirSync(eventsDir, { recursive: true });
    const at = new Date().toISOString();
    const file = path.join(eventsDir, '100.jsonl');
    const original =
      [
        JSON.stringify({
          type: 'needs_input',
          at,
          reason: 'The agent asked a question. Quality failed?',
        }),
        JSON.stringify({ type: 'needs_input', at, reason: null }),
        JSON.stringify({ type: 'needs_input', at, reason: 'Please check the year-end date.' }),
        JSON.stringify({ type: 'phase', at, from: 'implement', to: 'needs_input' }),
      ].join('\n') + '\n';
    fs.writeFileSync(file, original);
    const result = backfillParkClassInEvents(root, { dryRun: true });
    assert.equal(result.updatedRows, 2);
    assert.equal(result.skippedReasonless, 2);
    assert.equal(result.lowConfidence, 1);
    assert.equal(fs.readFileSync(file, 'utf8'), original);

    const written = backfillParkClassInEvents(root, { dryRun: false });
    assert.equal(written.updatedRows, 2);
    const rows = fs
      .readFileSync(file, 'utf8')
      .trim()
      .split('\n')
      .map((line) => JSON.parse(line));
    assert.equal(rows[0].park_class, 'agent_question');
    assert.equal(rows[1].park_class, undefined);
    assert.equal(rows[2].park_class, 'agent_question');
    assert.equal(rows[3].park_class, undefined);
  });
});

test('maybeBackfillParkClass logs a run and skips until the interval elapses', () => {
  withFakeHome((root) => {
    const eventsDir = path.join(dispatchHome(root), 'events');
    fs.mkdirSync(eventsDir, { recursive: true });
    const at = new Date().toISOString();
    fs.writeFileSync(
      path.join(eventsDir, '101.jsonl'),
      `${JSON.stringify({ type: 'needs_input', at, reason: 'Quality failed: lint.' })}\n`,
    );
    const now = new Date('2026-11-27T08:00:00.000Z');
    const first = maybeBackfillParkClass(root, { now, log: false, force: true });
    assert.equal(first.updatedRows, 1);
    assert.ok(fs.existsSync(backfillParkClassLogPath(root)));
    const log = fs.readFileSync(backfillParkClassLogPath(root), 'utf8');
    assert.match(log, /"updatedRows":1/);
    const second = maybeBackfillParkClass(root, {
      now: new Date(now.getTime() + 60_000),
      log: false,
      intervalMs: 7 * 24 * 60 * 60 * 1000,
    });
    assert.equal(second.skipped, 'interval');
    const later = maybeBackfillParkClass(root, {
      now: new Date(now.getTime() + 8 * 24 * 60 * 60 * 1000),
      log: false,
      intervalMs: 7 * 24 * 60 * 60 * 1000,
    });
    assert.equal(later.updatedRows, 0);
    assert.equal(later.skipped, null);
    assert.ok(fs.existsSync(backfillParkClassStatePath(root)));
  });
});

test('maybeBackfillParkClass dry-run does not stamp or log', () => {
  withFakeHome((root) => {
    const eventsDir = path.join(dispatchHome(root), 'events');
    fs.mkdirSync(eventsDir, { recursive: true });
    const at = new Date().toISOString();
    const file = path.join(eventsDir, '102.jsonl');
    const original = `${JSON.stringify({ type: 'needs_input', at, reason: 'Quality failed: lint.' })}\n`;
    fs.writeFileSync(file, original);
    const result = maybeBackfillParkClass(root, {
      now: new Date('2026-11-27T08:00:00.000Z'),
      log: false,
      force: true,
      dryRun: true,
    });
    assert.equal(result.updatedRows, 1);
    assert.equal(result.dryRun, true);
    assert.equal(fs.existsSync(backfillParkClassStatePath(root)), false);
    assert.equal(fs.existsSync(backfillParkClassLogPath(root)), false);
    assert.equal(fs.readFileSync(file, 'utf8'), original);
  });
});

test('backfill classifies from the row reason, not the live slot park class', () => {
  withFakeHome((root) => {
    const home = dispatchHome(root);
    fs.mkdirSync(path.join(home, 'events'), { recursive: true });
    fs.writeFileSync(
      registryPath(root),
      JSON.stringify({
        slots: [
          {
            issue: 102,
            branch: '102-task',
            worktree: '/tmp/102',
            owner: 'sdk',
            phase: 'needs_input',
            parkClass: 'quality_exhausted',
          },
        ],
        claims: {},
        infra: { consecutiveStartFailures: 0, pausedUntil: null },
      }),
    );
    const file = path.join(home, 'events', '102.jsonl');
    fs.writeFileSync(
      file,
      `${JSON.stringify({
        type: 'needs_input',
        at: new Date().toISOString(),
        reason: 'The agent asked a question.',
      })}\n`,
    );
    const result = backfillParkClassInEvents(root, { dryRun: false });
    assert.equal(result.updatedRows, 1);
    const row = JSON.parse(fs.readFileSync(file, 'utf8').trim());
    assert.equal(row.park_class, 'agent_question');
  });
});

test('classifyNeedsInputEventRow skips reasonless rows as low confidence', () => {
  const out = classifyNeedsInputEventRow(null, {});
  assert.equal(out.confidence, 'low');
});

test('series outcome parks in awaiting_series without follow-up on idle', () => {
  const decision = decide(
    slot(),
    obs({
      outcome: {
        status: 'blocked',
        summary: 'Blocked on #784 landing first.',
      },
    }),
  );
  assert.equal(decision.phase, 'awaiting_series');
  assert.equal(decision.actions[0].parkClass, 'series_dependency');
});

test('follow-up guard holds after three launches at same park class', () => {
  const active = followUpNudgeGuardActive(
    slot({ parkClass: 'quality_exhausted', parkClassAtPark: 'quality_exhausted' }),
    obs({ followUpCount: 3 }),
  );
  assert.equal(active, true);
  const decision = decide(
    slot({
      phase: 'needs_input',
      parkClass: 'quality_exhausted',
      parkClassAtPark: 'quality_exhausted',
    }),
    obs({
      followUpCount: 4,
      operatorComments: [{ id: 1, body: 'please tweak' }],
    }),
  );
  assert.equal(decision.phase, 'needs_input');
  assert.deepEqual(
    decision.actions.map((a) => a.type),
    ['hold-comments'],
  );
});

test('awaiting_series resumes when dependency resolves', () => {
  const decision = decide(
    slot({ phase: 'awaiting_series', seriesDependsOn: 784 }),
    obs({ seriesDependencyResolved: true }),
  );
  assert.equal(decision.phase, 'implement');
  assert.ok(decision.actions.some((a) => a.type === 'launch' && a.prompt === 'resume'));
});

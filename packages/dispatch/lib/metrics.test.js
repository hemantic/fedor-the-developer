import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  bumpMap,
  emptyCounters,
  loadCounters,
  promLine,
  recordFinishedRun,
  recordStageComplete,
  renderPrometheus,
  saveCounters,
  writePrometheusFile,
} from './metrics.js';
import { isFalseNeedsInput } from './metrics-snapshot.js';
import { dispatchHome } from './paths.js';

function withFakeHome(fn) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-metrics-'));
  const prev = process.env.HOME;
  process.env.HOME = home;
  const root = path.join(home, 'repo');
  fs.mkdirSync(root, { recursive: true });
  try {
    return fn(root, home);
  } finally {
    process.env.HOME = prev;
    fs.rmSync(home, { recursive: true, force: true });
  }
}

test('a green conflict wait is not a false needs_input', () => {
  assert.equal(
    isFalseNeedsInput({
      phase: 'needs_input',
      lastGate: 'green',
      needsInputReason: 'The pull request conflicts with the base branch.',
    }),
    false,
  );
  assert.equal(
    isFalseNeedsInput(
      { issue: 1124, phase: 'needs_input', lastGate: 'green', parkClass: 'infra' },
      new Map([[1124, { status: 'conflict' }]]),
    ),
    false,
  );
  assert.equal(
    isFalseNeedsInput({
      phase: 'needs_input',
      lastGate: 'green',
      needsInputReason: 'Quality failed.',
    }),
    true,
  );
  assert.equal(
    isFalseNeedsInput({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'agent_question',
      needsInputReason: 'The agent asked a question.',
    }),
    false,
  );
  assert.equal(
    isFalseNeedsInput({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'operator',
      parkDetail: 'push-failed',
    }),
    true,
  );
});

test('promLine escapes labels', () => {
  assert.equal(
    promLine('dispatch_up', { reason: 'a"b\\c' }, 1),
    'dispatch_up{reason="a\\"b\\\\c"} 1',
  );
});

test('counters persist and render in current.prom', () => {
  withFakeHome((root) => {
    // Force app name via a fake git checkout basename: dispatchHome uses appName(root).
    // appName falls back to basename(root) when git fails — "repo".
    const counters = emptyCounters();
    bumpMap(counters.ticks, 'ok');
    bumpMap(counters.ticks, 'ok');
    bumpMap(counters.heal_launches, 'playbook:ok');
    saveCounters(root, counters);
    assert.equal(loadCounters(root).ticks.ok, 2);

    const text = renderPrometheus({
      daemonAlive: true,
      tickAgeSeconds: 5,
      tickDurationSeconds: 1.2,
      counters: loadCounters(root),
      rateLimited: 0,
      sdkPaused: 0,
      mainGuard: 0,
      phaseCounts: { 'implement|sdk': 1 },
      claimable: 2,
      inFlight: 1,
      inFlightMax: 5,
      awaitingCi: 0,
      needsOperator: 0,
      landing: 0,
      stallSlots: 0,
      gateCounts: { absent: 0, pending: 1, failed: 0, green: 0, unknown: 0 },
      awaitingAges: [],
      mqStatus: { queued: 1 },
      mqOldestAge: 12,
      mqDepth: 1,
      falseNeedsInput: 0,
      gitBare: 0,
      runStale: 0,
      outcomeInvalid: 0,
      tokensAvailable: 0,
      graphqlNodes: null,
      healthy: 1,
    });
    assert.match(text, /dispatch_ticks_total\{result="ok"\} 2/);
    assert.match(text, /dispatch_slots\{phase="implement",owner="sdk"\} 1/);
    assert.match(text, /dispatch_healthy 1/);
    assert.match(text, /dispatch_metrics_generated_unixtime \d+/);
    assert.match(text, /dispatch_last_tick_unixtime \d+/);

    writePrometheusFile(root, text);
    const file = path.join(dispatchHome(root), 'metrics', 'current.prom');
    assert.equal(fs.existsSync(file), true);
    assert.match(fs.readFileSync(file, 'utf8'), /dispatch_up 1/);
  });
});

test('recordFinishedRun and recordStageComplete write tasks.jsonl', () => {
  withFakeHome((root) => {
    recordFinishedRun(root, {
      issue: 99,
      stage: 'implement',
      prompt: 'fix-ci',
      model: 'composer-2.5',
      startedAt: '2026-11-13T11:00:00.000Z',
      finishedAt: '2026-11-13T11:05:00.000Z',
      status: 'finished',
      usage: { input: 100, output: 50 },
    });
    const eventsDir = path.join(dispatchHome(root), 'events');
    fs.mkdirSync(eventsDir, { recursive: true });
    fs.writeFileSync(
      path.join(eventsDir, '99.jsonl'),
      `${JSON.stringify({ at: '2026-11-13T11:00:00.000Z', issue: 99, type: 'phase', to: 'implement' })}\n`,
    );
    const row = recordStageComplete(root, {
      issue: 99,
      from: 'implement',
      to: 'awaiting_ci',
      claimedAt: '2026-11-13T10:00:00.000Z',
    });
    assert.ok(row);
    assert.equal(row.stage, 'implement');
    assert.ok(row.activeSeconds >= 300);
    assert.deepEqual(row.tokens, { input: 100, output: 50 });
    const tasks = fs.readFileSync(path.join(dispatchHome(root), 'metrics', 'tasks.jsonl'), 'utf8');
    assert.match(tasks, /"issue":99/);
    assert.equal(loadCounters(root).tokens['99:implement:composer-2.5:input'], 100);
  });
});

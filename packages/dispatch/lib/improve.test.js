import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { analyzeDispatchImprove, normalizePriorities, rankCandidates } from './improve-analyze.js';
import {
  consumeImproveOutcome,
  loadImproveGoals,
  runImprove,
  writeImproveGoals,
} from './improve.js';
import { dispatchHome } from './paths.js';

/**
 * Isolate dispatchHome under a temp $HOME. When git fails in the fake root,
 * appName falls back to the real checkout basename, so paths land under
 * $HOME/.cursor/worktrees/<real-app>/.dispatch.
 * @param {(root: string, home: string) => void} fn
 */
function withFakeHome(fn) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-improve-'));
  const prev = process.env.HOME;
  process.env.HOME = home;
  const root = path.join(home, 'repo');
  fs.mkdirSync(root, { recursive: true });
  try {
    fn(root, home);
  } finally {
    process.env.HOME = prev;
    fs.rmSync(home, { recursive: true, force: true });
  }
}

test('normalizePriorities keeps order and drops unknowns', () => {
  assert.deepEqual(normalizePriorities(['tokens_per_task', 'nope', 'manual_interventions']), [
    'tokens_per_task',
    'manual_interventions',
  ]);
  assert.deepEqual(normalizePriorities([]), [
    'manual_interventions',
    'ci_iterations_to_green',
    'tokens_per_task',
  ]);
});

test('rankCandidates sorts by operator priority then score', () => {
  const ranked = rankCandidates(
    [
      { id: 'a', priority: 'tokens_per_task', score: 9, title: 'a', evidence: [] },
      { id: 'b', priority: 'manual_interventions', score: 1, title: 'b', evidence: [] },
      { id: 'c', priority: 'ci_iterations_to_green', score: 5, title: 'c', evidence: [] },
    ],
    ['manual_interventions', 'ci_iterations_to_green', 'tokens_per_task'],
  );
  assert.deepEqual(
    ranked.map((r) => r.id),
    ['b', 'c', 'a'],
  );
});

test('goals round-trip', () => {
  withFakeHome((root) => {
    const goals = writeImproveGoals(root, {
      priorities: ['tokens_per_task', 'manual_interventions'],
      windowDays: 3,
      notes: 'focus on spend',
    });
    assert.equal(goals.windowDays, 3);
    const loaded = loadImproveGoals(root);
    assert.deepEqual(loaded.priorities, ['tokens_per_task', 'manual_interventions']);
    assert.equal(loaded.notes, 'focus on spend');
  });
});

test('analyzeDispatchImprove ranks manual interventions first', () => {
  withFakeHome((root) => {
    const metrics = path.join(dispatchHome(root), 'metrics');
    fs.mkdirSync(metrics, { recursive: true });
    fs.mkdirSync(path.join(dispatchHome(root), 'events'), { recursive: true });
    fs.writeFileSync(
      path.join(metrics, 'counters.json'),
      JSON.stringify({
        launches: { 'follow-up': 10, 'fix-ci': 20, 'fix-prepush': 5, resume: 2 },
        publish: { ok: 10, 'prepush-failed': 15 },
        rework: {
          '100:follow-up': 2,
          '100:fix-ci': 3,
          '101:fix-ci': 4,
          '102:follow-up': 1,
        },
        tokens: {
          '100:implement:composer-2.5:input': 25_000_000,
          '100:implement:composer-2.5:output': 50_000,
        },
      }),
    );
    const now = new Date().toISOString();
    const run = (issue, prompt) =>
      JSON.stringify({ at: now, finishedAt: now, issue, prompt, status: 'finished' });
    fs.writeFileSync(
      path.join(metrics, 'runs.jsonl'),
      [
        run(100, 'follow-up'),
        run(100, 'follow-up'),
        run(102, 'follow-up'),
        run(100, 'fix-ci'),
        run(101, 'fix-ci'),
      ].join('\n') + '\n',
    );
    const analysis = analyzeDispatchImprove(root, {
      priorities: ['manual_interventions', 'ci_iterations_to_green', 'tokens_per_task'],
      windowDays: 7,
    });
    assert.ok(analysis.candidates.length >= 1);
    assert.equal(analysis.bottleneck?.id, 'manual_nudge_rate');
    assert.equal(analysis.bottleneck?.owner, 'harness');
    assert.equal(analysis.bottleneck?.priority, 'manual_interventions');
    assert.ok(analysis.stats.followUp >= 10);
    assert.equal(analysis.stats.follow_up_lifetime, 10);
    assert.equal(analysis.stats.follow_up_in_window, 3);
    assert.ok(Array.isArray(analysis.stats.topFollowUpIssues));
  });
});

test('analyzeDispatchImprove counts classified quality parks only', () => {
  withFakeHome((root) => {
    const eventsDir = path.join(dispatchHome(root), 'events');
    fs.mkdirSync(eventsDir, { recursive: true });
    const at = new Date().toISOString();
    fs.writeFileSync(
      path.join(eventsDir, '42.jsonl'),
      [
        JSON.stringify({
          type: 'needs_input',
          at,
          reason: 'Quality failed',
          park_class: 'quality_exhausted',
        }),
        JSON.stringify({
          type: 'blocked',
          at,
          reason: 'CI budget spent',
          park_class: 'quality_exhausted',
        }),
        JSON.stringify({ type: 'needs_input', at, reason: null }),
        JSON.stringify({ type: 'phase', at, from: 'implement', to: 'needs_input' }),
      ].join('\n') + '\n',
    );
    fs.mkdirSync(path.join(dispatchHome(root), 'metrics'), { recursive: true });
    fs.writeFileSync(
      path.join(dispatchHome(root), 'metrics', 'counters.json'),
      JSON.stringify({
        launches: { 'follow-up': 20, 'fix-ci': 20 },
        publish: { ok: 10 },
        rework: { '42:follow-up': 5, '42:fix-ci': 3, '43:fix-ci': 1 },
        tokens: {},
      }),
    );
    const analysis = analyzeDispatchImprove(root, { windowDays: 7 });
    assert.equal(analysis.stats.classifiedNeedsInputInWindow, 1);
    assert.equal(analysis.stats.qualityParksInWindow, 1);
    assert.equal(analysis.stats.quality_exhausted_parks_in_window, 2);
    assert.ok(analysis.stats.topFollowUpIssues.some((r) => r.issue === 42));
  });
});

test('analyzeDispatchImprove does not gate manual_nudge_rate on terminal blocked budget parks alone', () => {
  withFakeHome((root) => {
    const eventsDir = path.join(dispatchHome(root), 'events');
    fs.mkdirSync(eventsDir, { recursive: true });
    const at = new Date().toISOString();
    fs.writeFileSync(
      path.join(eventsDir, '832.jsonl'),
      [
        JSON.stringify({
          type: 'blocked',
          at,
          reason: 'prepush failed',
          park_class: 'resume_budget_exhausted',
        }),
        JSON.stringify({
          type: 'blocked',
          at,
          reason: 'CI budget spent',
          park_class: 'quality_exhausted',
        }),
        JSON.stringify({
          type: 'blocked',
          at,
          reason: 'conflict',
          park_class: 'resume_budget_exhausted',
        }),
      ].join('\n') + '\n',
    );
    fs.mkdirSync(path.join(dispatchHome(root), 'metrics'), { recursive: true });
    fs.writeFileSync(
      path.join(dispatchHome(root), 'metrics', 'counters.json'),
      JSON.stringify({
        launches: { 'follow-up': 0, 'fix-ci': 5, 'fix-prepush': 3 },
        publish: { ok: 8, 'prepush-failed': 3 },
        rework: { '832:fix-prepush': 4 },
        tokens: {},
      }),
    );
    const now = new Date().toISOString();
    fs.writeFileSync(
      path.join(dispatchHome(root), 'metrics', 'runs.jsonl'),
      `${JSON.stringify({ at: now, finishedAt: now, issue: 832, prompt: 'fix-prepush', status: 'finished' })}\n`,
    );
    const analysis = analyzeDispatchImprove(root, { windowDays: 7, now: new Date() });
    assert.equal(analysis.stats.follow_up_in_window, 0);
    assert.equal(
      analysis.candidates.some((c) => c.id === 'manual_nudge_rate'),
      false,
    );
    const heal = analysis.candidates.find((c) => c.id === 'heal_churn');
    if (heal && analysis.bottleneck) {
      assert.notEqual(analysis.bottleneck.id, 'manual_nudge_rate');
    }
  });
});

test('analyzeDispatchImprove gates follow-up share on the window, not lifetime', () => {
  withFakeHome((root) => {
    const metrics = path.join(dispatchHome(root), 'metrics');
    fs.mkdirSync(metrics, { recursive: true });
    const old = new Date(Date.now() - 30 * 24 * 60 * 60 * 1000).toISOString();
    const now = new Date().toISOString();
    fs.writeFileSync(
      path.join(metrics, 'counters.json'),
      JSON.stringify({
        launches: { 'follow-up': 13, 'fix-ci': 40, resume: 20 },
        publish: { ok: 10 },
        rework: {
          '785:follow-up': 6,
          '785:fix-ci': 2,
          '100:fix-ci': 1,
          '101:fix-ci': 1,
          '102:fix-ci': 1,
          '103:fix-ci': 1,
        },
        tokens: {},
      }),
    );
    const line = (at, issue, prompt) =>
      JSON.stringify({ at, finishedAt: at, issue, prompt, status: 'finished' });
    fs.writeFileSync(
      path.join(metrics, 'runs.jsonl'),
      [
        line(old, 785, 'follow-up'),
        line(old, 785, 'follow-up'),
        line(now, 100, 'fix-ci'),
        line(now, 101, 'fix-ci'),
        line(now, 102, 'fix-ci'),
        line(now, 103, 'resume'),
      ].join('\n') + '\n',
    );
    const analysis = analyzeDispatchImprove(root, { windowDays: 7, now: new Date() });
    assert.equal(analysis.stats.follow_up_lifetime, 13);
    assert.equal(analysis.stats.follow_up_in_window, 0);
    assert.equal(analysis.stats.quality_exhausted_parks_in_window, 0);
    assert.equal(
      analysis.candidates.some((c) => c.id === 'manual_nudge_rate'),
      false,
    );
    const edges = analyzeDispatchImprove(root, { windowDays: 7, now: new Date() });
    const ignored = [
      JSON.stringify({ at: now, issue: 0, prompt: 'follow-up' }),
      JSON.stringify({ at: 'not-a-date', issue: 9, prompt: 'follow-up' }),
      JSON.stringify({ at: now, issue: 9, stage: 'fix-prepush' }),
      JSON.stringify({ at: now, issue: 9, prompt: 'implement' }),
    ].join('\n');
    fs.appendFileSync(path.join(metrics, 'runs.jsonl'), `${ignored}\n`);
    const withEdges = analyzeDispatchImprove(root, { windowDays: 7, now: new Date() });
    assert.equal(withEdges.stats.follow_up_in_window, edges.stats.follow_up_in_window + 1);
    assert.equal(withEdges.stats.followUpIssueCount, edges.stats.followUpIssueCount);
    assert.equal(withEdges.stats.autoRework, edges.stats.autoRework + 1);
    assert.ok(analysis.stats.followUpShareLifetime > analysis.stats.followUpShare);
  });
});

test('analyzeDispatchImprove records heal_theme_breakdown_delta from prior brief', () => {
  withFakeHome((root) => {
    const home = dispatchHome(root);
    fs.mkdirSync(path.join(home, 'improve'), { recursive: true });
    fs.mkdirSync(path.join(home, 'metrics'), { recursive: true });
    fs.writeFileSync(
      path.join(home, 'improve', 'brief.json'),
      JSON.stringify({
        stats: { heal_theme_breakdown: { merge_queue: 5, main_guard: 2 } },
      }),
    );
    fs.writeFileSync(
      path.join(home, 'metrics', 'counters.json'),
      JSON.stringify({ launches: {}, publish: { ok: 1 }, rework: {}, tokens: {} }),
    );
    fs.mkdirSync(path.join(home, 'heal'), { recursive: true });
    const at = new Date().toISOString();
    fs.writeFileSync(
      path.join(home, 'heal', 'launches.jsonl'),
      `${JSON.stringify({ at, kind: 'agent', result: 'done', summary: 'merge-queue stale active batch' })}\n`.repeat(
        6,
      ),
    );
    const analysis = analyzeDispatchImprove(root, { windowDays: 7 });
    assert.equal(analysis.stats.heal_theme_breakdown.merge_queue, 6);
    assert.equal(analysis.stats.heal_theme_breakdown_delta.merge_queue, 1);
    assert.equal(analysis.stats.heal_theme_breakdown_delta.main_guard, -2);
  });
});

test('analyzeDispatchImprove breaks heal outcomes into themes', () => {
  withFakeHome((root) => {
    const home = dispatchHome(root);
    fs.mkdirSync(path.join(home, 'heal'), { recursive: true });
    fs.mkdirSync(path.join(home, 'metrics'), { recursive: true });
    const at = new Date().toISOString();
    const row = (summary) => JSON.stringify({ at, kind: 'agent', result: 'done', summary });
    fs.writeFileSync(
      path.join(home, 'heal', 'launches.jsonl'),
      [
        row('Adopted origin/main after refreshMainGuard; main-guard was paused.'),
        row('Unparked false needs_input on green Quality.'),
        row('Cleared a stale active merge-queue batch that was not a fast-forward.'),
        row('tick_errors were error connecting to api.github.com; no registry fault.'),
        row('tick_errors: registry fault on the claim step'),
        row('Spawned for an unrelated slot_idle and a main-guard pause.'),
        JSON.stringify({ at, kind: 'agent', result: 'spawned', pid: 1 }),
      ].join('\n') + '\n',
    );
    fs.writeFileSync(
      path.join(home, 'metrics', 'counters.json'),
      JSON.stringify({ launches: {}, publish: { ok: 1 }, rework: {}, tokens: {} }),
    );
    const analysis = analyzeDispatchImprove(root, { windowDays: 7 });
    assert.equal(analysis.stats.heal_theme_breakdown.main_guard, 2);
    assert.equal(analysis.stats.heal_theme_breakdown.false_needs_input, 1);
    assert.equal(analysis.stats.heal_theme_breakdown.merge_queue, 1);
    assert.equal(analysis.stats.heal_theme_breakdown.infra_transient, 1);
    assert.equal(analysis.stats.heal_theme_breakdown.tick_errors, 2);
    assert.equal(analysis.stats.heal_transient_tick_errors, 1);
  });
});

test('runImprove dry-run and interval skip', () => {
  withFakeHome((root) => {
    const metrics = path.join(dispatchHome(root), 'metrics');
    fs.mkdirSync(metrics, { recursive: true });
    fs.writeFileSync(
      path.join(metrics, 'counters.json'),
      JSON.stringify({
        launches: { 'follow-up': 8, 'fix-ci': 12 },
        publish: { ok: 5, 'prepush-failed': 8 },
        rework: { '1:follow-up': 2, '2:follow-up': 1, '1:fix-ci': 3 },
        tokens: {},
      }),
    );

    const dry = runImprove(root, {
      force: true,
      dryRun: true,
      spawn: () => {
        throw new Error('should not spawn');
      },
    });
    assert.equal(dry.skipped, 'dry_run');
    assert.ok(dry.analysis?.bottleneck);

    const improveDirPath = path.join(dispatchHome(root), 'improve');
    fs.mkdirSync(improveDirPath, { recursive: true });
    fs.writeFileSync(
      path.join(improveDirPath, 'last.json'),
      JSON.stringify({ at: new Date().toISOString(), status: 'done' }),
    );
    const skipped = runImprove(root, {
      force: false,
      spawn: () => {
        throw new Error('should not spawn');
      },
    });
    assert.equal(skipped.skipped, 'interval');
  });
});

function writeNudgeMetrics(root) {
  const metrics = path.join(dispatchHome(root), 'metrics');
  fs.mkdirSync(metrics, { recursive: true });
  fs.mkdirSync(path.join(dispatchHome(root), 'events'), { recursive: true });
  fs.writeFileSync(
    path.join(metrics, 'counters.json'),
    JSON.stringify({
      launches: { 'follow-up': 8 },
      publish: { ok: 5, 'prepush-failed': 1 },
      rework: { '1:follow-up': 2, '2:follow-up': 1 },
      tokens: {},
    }),
  );
  const now = new Date().toISOString();
  const run = (issue, prompt) =>
    JSON.stringify({ at: now, finishedAt: now, issue, prompt, status: 'finished' });
  fs.writeFileSync(
    path.join(metrics, 'runs.jsonl'),
    [run(1, 'follow-up'), run(2, 'follow-up'), run(1, 'follow-up')].join('\n') + '\n',
  );
}

test('runImprove sends harness bottlenecks to the Fedor checkout', () => {
  withFakeHome((root, home) => {
    writeNudgeMetrics(root);
    const fedor = path.join(home, 'fedor');
    fs.mkdirSync(fedor);
    /** @type {{ worktree?: string, prompt?: string } | null} */
    let spawned = null;
    const result = runImprove(root, {
      force: true,
      fedorRoot: fedor,
      findOpen: () => null,
      spawn: (opts) => {
        spawned = opts;
        return { pid: 42, agentId: 'a', runId: 'r' };
      },
    });
    assert.equal(result.started, true);
    assert.equal(result.owner, 'harness');
    assert.equal(spawned?.worktree, fedor);
    assert.match(spawned?.prompt || '', /open one pull request/i);
    assert.match(spawned?.prompt || '', /Do not merge/);
    assert.match(spawned?.prompt || '', /Do not copy run history/);
    assert.equal((spawned?.prompt || '').includes('You do not implement'), false);
  });
});

test('runImprove keeps a project bottleneck on the project checkout', () => {
  withFakeHome((root, home) => {
    const metrics = path.join(dispatchHome(root), 'metrics');
    fs.mkdirSync(metrics, { recursive: true });
    fs.writeFileSync(
      path.join(metrics, 'counters.json'),
      JSON.stringify({
        launches: { 'fix-ci': 12 },
        publish: { ok: 4, 'prepush-failed': 1 },
        rework: { '1:fix-ci': 4, '2:fix-ci': 4 },
        tokens: {},
      }),
    );
    const fedor = path.join(home, 'fedor');
    fs.mkdirSync(fedor);
    /** @type {{ worktree?: string, prompt?: string } | null} */
    let spawned = null;
    const result = runImprove(root, {
      force: true,
      fedorRoot: fedor,
      findOpen: () => null,
      spawn: (opts) => {
        spawned = opts;
        return { pid: 7, agentId: 'a', runId: 'r' };
      },
    });
    assert.equal(result.started, true);
    assert.equal(result.owner, 'project');
    assert.equal(spawned?.worktree, root);
    assert.notEqual(spawned?.worktree, fedor);
    assert.match(spawned?.prompt || '', /AGENTS.md/);
  });
});

test('runImprove skips a harness PR and still uses project metrics only', () => {
  withFakeHome((root, home) => {
    writeNudgeMetrics(root);
    const fedor = path.join(home, 'fedor');
    fs.mkdirSync(fedor);
    const seen = [];
    const result = runImprove(root, {
      fedorRoot: fedor,
      findOpen: (repoDir, id) => {
        seen.push({ repoDir, id });
        return id === 'manual_nudge_rate' ? 15 : null;
      },
      spawn: () => {
        throw new Error('should not spawn');
      },
    });
    assert.equal(result.started, false);
    assert.equal(result.skipped, 'duplicate_open_pr');
    assert.equal(seen[0].repoDir, fedor);
    assert.equal(seen[0].id, 'manual_nudge_rate');
  });
});

test('consumeImproveOutcome records last.json', () => {
  withFakeHome((root) => {
    const improveDirPath = path.join(dispatchHome(root), 'improve');
    fs.mkdirSync(improveDirPath, { recursive: true });
    fs.writeFileSync(
      path.join(improveDirPath, 'outcome.json'),
      JSON.stringify({
        status: 'no_change',
        bottleneckId: null,
        issue: null,
        summary: 'nothing to do',
        at: '2026-11-22T12:00:00.000Z',
      }),
    );
    const last = consumeImproveOutcome(root);
    assert.equal(last?.status, 'no_change');
    assert.ok(fs.existsSync(path.join(improveDirPath, 'last.json')));
  });
});

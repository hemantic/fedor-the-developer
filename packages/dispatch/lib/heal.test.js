import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { clearBareIfSet, observeAfterTick, runHealPlaybook, runHealthCommand } from './heal.js';
import { emptyQueue, saveQueue } from './land.js';
import { loadHealthState } from './health.js';
import { loadCounters, writeObservation } from './metrics.js';
import { dispatchHome, worktreesBase } from './paths.js';
import { saveRegistry } from './registry.js';

function withFakeHome(fn) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-heal-'));
  const prevHome = process.env.HOME;
  const prevEvery = process.env.DISPATCH_HEAL_EVERY_TICKS;
  const prevStrikes = process.env.DISPATCH_HEAL_STRIKES;
  const prevCooldown = process.env.DISPATCH_HEAL_COOLDOWN_MS;
  const prevKey = process.env.CURSOR_API_KEY;
  process.env.HOME = home;
  delete process.env.CURSOR_API_KEY;
  const root = path.join(home, 'repo');
  fs.mkdirSync(root, { recursive: true });
  execFileSync('git', ['init'], { cwd: root, stdio: 'ignore' });
  try {
    return fn(root, home);
  } finally {
    if (prevHome === undefined) {
      delete process.env.HOME;
    } else {
      process.env.HOME = prevHome;
    }
    if (prevEvery == null) {
      delete process.env.DISPATCH_HEAL_EVERY_TICKS;
    } else {
      process.env.DISPATCH_HEAL_EVERY_TICKS = prevEvery;
    }
    if (prevStrikes == null) {
      delete process.env.DISPATCH_HEAL_STRIKES;
    } else {
      process.env.DISPATCH_HEAL_STRIKES = prevStrikes;
    }
    if (prevCooldown == null) {
      delete process.env.DISPATCH_HEAL_COOLDOWN_MS;
    } else {
      process.env.DISPATCH_HEAL_COOLDOWN_MS = prevCooldown;
    }
    if (prevKey == null) {
      delete process.env.CURSOR_API_KEY;
    } else {
      process.env.CURSOR_API_KEY = prevKey;
    }
    fs.rmSync(home, { recursive: true, force: true });
  }
}

test('clearBareIfSet unsets core.bare on a repo', () => {
  withFakeHome((root) => {
    execFileSync('git', ['config', 'core.bare', 'true'], { cwd: root });
    const result = clearBareIfSet(root, root);
    assert.equal(result.fixed, true);
    assert.equal(result.before, 'true');
    assert.notEqual(result.after, 'true');
  });
});

test('playbook clears git_bare without spawning an agent', () => {
  withFakeHome((root) => {
    execFileSync('git', ['config', 'core.bare', 'true'], { cwd: root });
    const { actions, remaining } = runHealPlaybook(root, [{ code: 'git_bare', message: 'bare' }]);
    assert.ok(actions.some((a) => a.fixed));
    assert.equal(
      remaining.some((r) => r.code === 'git_bare'),
      false,
    );
  });
});

test('playbook clears git_bare when both main and merge-queue start bare', () => {
  withFakeHome((root) => {
    execFileSync('git', ['config', 'core.bare', 'true'], { cwd: root });
    const mq = path.join(worktreesBase(root), '.merge-queue');
    fs.mkdirSync(mq, { recursive: true });
    execFileSync('git', ['init'], { cwd: mq, stdio: 'ignore' });
    execFileSync('git', ['config', 'core.bare', 'true'], { cwd: mq });
    const { remaining, actions } = runHealPlaybook(root, [{ code: 'git_bare', message: 'bare' }]);
    assert.ok(actions.some((a) => a.target === 'main' && a.fixed));
    assert.ok(actions.some((a) => a.target === 'merge-queue' && a.fixed));
    assert.equal(
      remaining.some((r) => r.code === 'git_bare'),
      false,
    );
  });
});

test('runHealthCommand uses persisted observation claimable', () => {
  withFakeHome((root) => {
    saveRegistry(
      {
        slots: [],
        claims: {},
        infra: { consecutiveStartFailures: 0, pausedUntil: null },
      },
      root,
    );
    saveQueue(root, emptyQueue());
    writeObservation(root, { claimable: 4 });
    const beat = path.join(dispatchHome(root), 'heartbeat.json');
    fs.mkdirSync(path.dirname(beat), { recursive: true });
    fs.writeFileSync(
      beat,
      JSON.stringify({
        pid: process.pid,
        startedAt: new Date().toISOString(),
        lastTickAt: new Date().toISOString(),
        lastDurationMs: 10,
      }),
    );
    const result = /** @type {{ metrics: { claimable: number }, reasons: { code: string }[] }} */ (
      runHealthCommand(root, { json: true })
    );
    assert.equal(result.metrics.claimable, 4);
    assert.ok(result.reasons.some((r) => r.code === 'claim_stall'));
  });
});

test('playbook keeps git_bare when merge-queue clear fails', () => {
  withFakeHome((root) => {
    const { remaining, actions } = runHealPlaybook(root, [{ code: 'git_bare', message: 'bare' }], {
      clearBare: (_root, dir) => {
        if (path.resolve(dir) === path.resolve(root)) {
          return { fixed: true, before: 'true', after: 'false' };
        }
        return { fixed: false, before: 'true', after: 'true', error: 'locked' };
      },
    });
    assert.ok(actions.some((a) => a.target === 'main' && a.fixed));
    assert.ok(
      actions.some((a) => a.target === 'merge-queue' && a.before === 'true' && a.fixed === false),
    );
    assert.equal(
      remaining.some((r) => r.code === 'git_bare'),
      true,
    );
  });
});

test('playbook absorbs a pending main-guard instead of leaving it for an agent', () => {
  withFakeHome((root) => {
    const { actions, remaining } = runHealPlaybook(
      root,
      [
        { code: 'main_guard', message: 'main-guard paused claiming' },
        { code: 'tick_errors', message: 'tick reported errors (claim) with no progress' },
      ],
      {
        mainGuard: {
          expectedSha: 'abc',
          pausedClaiming: true,
          reason: 'main moved to abc1234 without merge queue',
          workflowDispatchedSha: null,
          qualityGate: 'pending',
        },
      },
    );
    assert.equal(remaining.length, 0);
    assert.equal(
      actions.some((action) => action.action === 'refresh_main_guard' && action.fixed),
      true,
    );
    assert.equal(actions.find((action) => action.action === 'refresh_main_guard')?.adopted, false);
  });
});

test('playbook leaves unrelated tick errors and absorbs a failed main gate', () => {
  withFakeHome((root) => {
    const unrelated = runHealPlaybook(
      root,
      [{ code: 'tick_errors', message: 'tick reported errors (service) with no progress' }],
      {
        mainGuard: {
          expectedSha: 'abc',
          pausedClaiming: true,
          reason: 'main moved',
          workflowDispatchedSha: null,
          qualityGate: 'pending',
        },
      },
    );
    assert.equal(unrelated.remaining.length, 1);
    assert.equal(unrelated.actions.length, 0);

    const failed = runHealPlaybook(
      root,
      [{ code: 'main_guard', message: 'main at abc failed Quality' }],
      {
        mainGuard: {
          expectedSha: 'abc',
          pausedClaiming: true,
          reason: 'main at abc failed Quality; claiming paused until needs_input',
          workflowDispatchedSha: 'b'.repeat(40),
          qualityGate: 'failed',
        },
      },
    );
    assert.equal(failed.remaining.length, 0);
    assert.equal(failed.actions[0].adopted, false);
    assert.equal(failed.actions[0].qualityGate, 'failed');

    const adopted = runHealPlaybook(
      root,
      [{ code: 'main_guard', message: 'main adopted after green Quality' }],
      {
        mainGuard: {
          expectedSha: 'c'.repeat(40),
          pausedClaiming: false,
          reason: null,
          workflowDispatchedSha: null,
          qualityGate: 'green',
        },
      },
    );
    assert.equal(adopted.remaining.length, 0);
    assert.equal(adopted.actions[0].adopted, true);

    const open = runHealPlaybook(root, [{ code: 'claim_stall', message: 'claimable' }]);
    assert.equal(open.remaining.length, 1);
  });
});

test('playbook absorbs merge_queue_stall when Quality is still in flight', () => {
  withFakeHome((root) => {
    const queue = emptyQueue();
    queue.active = {
      candidateSha: 'd'.repeat(40),
      branches: ['1-a'],
      issues: [1],
      startedAt: new Date().toISOString(),
      attempt: 1,
      mode: 'serial',
    };
    saveQueue(root, queue);
    const { actions, remaining } = runHealPlaybook(
      root,
      [{ code: 'merge_queue_stall', message: 'stuck' }],
      {
        ensureTooling: () => ({ ranSetup: false, repairedHollow: false, ok: true }),
        repairHollow: () => ({ repaired: false }),
        fetchQuality: () => ({
          id: 99,
          status: 'queued',
          conclusion: null,
          jobs: 4,
        }),
      },
    );
    assert.equal(remaining.length, 0);
    assert.ok(actions.some((a) => a.action === 'heal_avoided'));
    assert.ok(actions.some((a) => a.action === 'ensure_merge_queue_tooling'));
  });
});

test('playbook merge_queue_stall keeps degraded when tooling is fixed but CI is idle', () => {
  withFakeHome((root) => {
    saveQueue(root, emptyQueue());
    const { remaining } = runHealPlaybook(root, [{ code: 'merge_queue_stall', message: 'stuck' }], {
      ensureTooling: () => ({ ranSetup: true, repairedHollow: false, ok: true }),
      repairHollow: () => ({ repaired: false }),
      fetchQuality: () => null,
    });
    assert.equal(remaining.length, 1);
  });
});

test('observeAfterTick does not strike or spawn while main-guard is paused', () => {
  withFakeHome((root) => {
    process.env.DISPATCH_HEAL_EVERY_TICKS = '1';
    process.env.DISPATCH_HEAL_STRIKES = '1';
    process.env.DISPATCH_HEAL_COOLDOWN_MS = '0';
    saveRegistry(
      {
        slots: [],
        claims: {},
        infra: { consecutiveStartFailures: 0, pausedUntil: null },
      },
      root,
    );
    const queue = emptyQueue();
    queue.mainGuard = {
      expectedSha: 'a'.repeat(40),
      pausedClaiming: true,
      reason: 'main moved to bbbbbbb without merge queue',
      workflowDispatchedSha: 'b'.repeat(40),
      qualityGate: 'pending',
    };
    saveQueue(root, queue);
    const beat = path.join(dispatchHome(root), 'heartbeat.json');
    fs.mkdirSync(path.dirname(beat), { recursive: true });
    fs.writeFileSync(
      beat,
      JSON.stringify({
        pid: process.pid,
        startedAt: new Date().toISOString(),
        lastTickAt: new Date().toISOString(),
        lastDurationMs: 10,
      }),
    );
    let spawnCalls = 0;
    const result = observeAfterTick(root, {
      tickResult: 'ok',
      summary: {
        claimable: 0,
        goRemaining: 0,
        deferred: [],
        claimed: [],
        updated: [],
        errors: [{ step: 'claim', error: 'main guard paused claiming' }],
      },
      claimable: 0,
      forceHealth: true,
      spawnHeal: () => {
        spawnCalls += 1;
        return { pid: 1 };
      },
    });
    assert.equal(spawnCalls, 0);
    assert.equal(result.health?.verdict, 'paused');
    assert.equal(result.health?.reasons[0].code, 'main_guard');
    assert.equal(loadHealthState(root).strikes, 0);
  });
});

test('observeAfterTick does not heal transient GitHub fetch errors while slots are in review', () => {
  withFakeHome((root) => {
    const prevHook = process.env.DISPATCH_NOTIFY_HOOK;
    delete process.env.DISPATCH_NOTIFY_HOOK;
    process.env.DISPATCH_HEAL_EVERY_TICKS = '1';
    process.env.DISPATCH_HEAL_STRIKES = '1';
    process.env.DISPATCH_HEAL_COOLDOWN_MS = '0';

    /** @type {import('./registry.js').Slot[]} */
    const slots = Array.from({ length: 7 }, (_, index) => ({
      issue: 882 + index,
      branch: `${882 + index}-review`,
      worktree: path.join(root, 'missing-worktree'),
      phase: /** @type {import('./registry.js').Slot['phase']} */ ('review'),
      owner: /** @type {import('./registry.js').Slot['owner']} */ ('sdk'),
      lastGate: /** @type {import('./registry.js').Slot['lastGate']} */ ('green'),
      claimedAt: '2026-11-28T10:00:00.000Z',
    }));
    saveRegistry(
      {
        slots,
        claims: {},
        infra: { consecutiveStartFailures: 0, pausedUntil: null },
      },
      root,
    );
    saveQueue(root, emptyQueue());
    const beat = path.join(dispatchHome(root), 'heartbeat.json');
    fs.mkdirSync(path.dirname(beat), { recursive: true });
    fs.writeFileSync(
      beat,
      JSON.stringify({
        pid: process.pid,
        startedAt: '2026-11-28T13:00:00.000Z',
        lastTickAt: new Date().toISOString(),
        lastDurationMs: 10,
      }),
    );

    let spawnCalls = 0;
    const summary = {
      claimable: 0,
      goRemaining: 0,
      deferred: [],
      claimed: [],
      updated: [],
      errors: [{ step: 'fetch', error: 'error connecting to api.github.com' }],
      mergeQueue: { mainGuard: { pausedClaiming: false } },
    };
    let last;
    for (let tick = 0; tick < 7; tick += 1) {
      last = observeAfterTick(root, {
        tickResult: 'ok',
        summary,
        claimable: 0,
        forceHealth: true,
        spawnHeal: () => {
          spawnCalls += 1;
          return { pid: 23923 };
        },
      });
    }
    assert.equal(spawnCalls, 0);
    assert.equal(last.health?.verdict, 'idle_done');
    assert.equal(
      last.health?.reasons.some((reason) => reason.code === 'tick_errors'),
      false,
    );
    assert.equal(loadHealthState(root).strikes, 0);
    assert.equal(loadHealthState(root).infraTransientStreak, 7);
    const notify = fs.readFileSync(path.join(dispatchHome(root), 'notify.log'), 'utf8');
    assert.equal((notify.match(/infra_transient/g) || []).length, 1);
    const held = observeAfterTick(root, {
      tickResult: 'lock_skip',
      summary: { claimable: 0, goRemaining: 0, deferred: [], claimed: [], updated: [], errors: [] },
      claimable: 0,
      forceHealth: true,
      spawnHeal: () => {
        spawnCalls += 1;
        return { pid: 1 };
      },
    });
    assert.equal(held.health?.verdict, 'idle_done');
    assert.equal(loadHealthState(root).infraTransientStreak, 7);
    const cleared = observeAfterTick(root, {
      tickResult: 'ok',
      summary: { claimable: 0, goRemaining: 0, deferred: [], claimed: [], updated: [], errors: [] },
      claimable: 0,
      forceHealth: true,
      spawnHeal: () => {
        spawnCalls += 1;
        return { pid: 1 };
      },
    });
    assert.equal(cleared.health?.verdict, 'idle_done');
    assert.equal(loadHealthState(root).infraTransientStreak, 0);
    assert.equal(spawnCalls, 0);
    if (prevHook === undefined) {
      delete process.env.DISPATCH_NOTIFY_HOOK;
    } else {
      process.env.DISPATCH_NOTIFY_HOOK = prevHook;
    }
  });
});

test('observeAfterTick spawns judge on blocked slot while heuristics are healthy', () => {
  withFakeHome((root) => {
    process.env.DISPATCH_HEAL_EVERY_TICKS = '1';
    process.env.DISPATCH_HEAL_STRIKES = '2';
    process.env.DISPATCH_HEAL_COOLDOWN_MS = '0';
    saveRegistry(
      {
        slots: [
          {
            issue: 700,
            branch: '700-blocked',
            worktree: root,
            phase: 'blocked',
            owner: 'sdk',
            parkClass: 'resume_budget_exhausted',
            claimedAt: new Date().toISOString(),
          },
        ],
        claims: {},
        infra: { consecutiveStartFailures: 0, pausedUntil: null },
      },
      root,
    );
    saveQueue(root, emptyQueue());
    const beat = path.join(dispatchHome(root), 'heartbeat.json');
    fs.mkdirSync(path.dirname(beat), { recursive: true });
    fs.writeFileSync(
      beat,
      JSON.stringify({
        pid: process.pid,
        startedAt: new Date().toISOString(),
        lastTickAt: new Date().toISOString(),
        lastDurationMs: 10,
      }),
    );
    let spawnCalls = 0;
    const result = observeAfterTick(root, {
      tickResult: 'ok',
      summary: { claimable: 0, goRemaining: 0, deferred: [], claimed: [], updated: [] },
      claimable: 0,
      forceHealth: true,
      spawnHeal: () => {
        spawnCalls += 1;
        return { pid: 77 };
      },
    });
    assert.equal(spawnCalls, 1);
    assert.equal(result.health?.verdict, 'idle_done');
    const brief = JSON.parse(
      fs.readFileSync(path.join(dispatchHome(root), 'heal', 'brief.json'), 'utf8'),
    );
    assert.equal(brief.pipeline, 'observe-judge-act');
    assert.ok(brief.softHints.some((h) => h.code === 'blocked_slot'));
  });
});

test('observeAfterTick writes metrics and respects heal cooldown', () => {
  withFakeHome((root) => {
    process.env.DISPATCH_HEAL_EVERY_TICKS = '1';
    process.env.DISPATCH_HEAL_STRIKES = '1';
    process.env.DISPATCH_HEAL_COOLDOWN_MS = '3600000';

    saveRegistry(
      {
        slots: [],
        claims: {},
        infra: { consecutiveStartFailures: 0, pausedUntil: null },
      },
      root,
    );
    saveQueue(root, emptyQueue());

    const beat = path.join(dispatchHome(root), 'heartbeat.json');
    fs.mkdirSync(path.dirname(beat), { recursive: true });
    fs.writeFileSync(
      beat,
      JSON.stringify({
        pid: process.pid,
        startedAt: new Date().toISOString(),
        lastTickAt: new Date().toISOString(),
        lastDurationMs: 10,
      }),
    );

    let spawnCalls = 0;
    const fakeSpawn = () => {
      spawnCalls += 1;
      return { pid: 424242 };
    };

    const first = observeAfterTick(root, {
      tickResult: 'ok',
      summary: { claimable: 2, goRemaining: 2, deferred: [], claimed: [] },
      claimable: 2,
      forceHealth: true,
      spawnHeal: fakeSpawn,
    });
    assert.equal(first.checked, true);
    assert.equal(first.health?.verdict, 'degraded');
    assert.equal(spawnCalls, 1);
    assert.ok(loadHealthState(root).lastHealAt);
    assert.equal(loadHealthState(root).strikes, 1);

    const prom = fs.readFileSync(path.join(dispatchHome(root), 'metrics', 'current.prom'), 'utf8');
    assert.match(prom, /dispatch_ticks_total\{result="ok"\} 1/);

    const before = loadCounters(root).heal_launches['agent:spawned'] || 0;
    observeAfterTick(root, {
      tickResult: 'ok',
      summary: { claimable: 2, goRemaining: 2, deferred: [], claimed: [] },
      claimable: 2,
      forceHealth: true,
      spawnHeal: fakeSpawn,
    });
    const after = loadCounters(root).heal_launches['agent:spawned'] || 0;
    assert.equal(spawnCalls, 1);
    assert.equal(after, before);
  });
});

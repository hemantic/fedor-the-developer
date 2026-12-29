import assert from 'node:assert/strict';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  buildDashboardSnapshot,
  createLiveSnapshot,
  parseGitHubRemote,
  projectDispatcher,
  projectGoQueue,
  refreshGoQueue,
} from './dashboard.js';
import { startDashboardServer } from './dashboard-server.js';

const member = {
  root: '/repos/app',
  label: 'com.app.dispatch',
  configDir: null,
  unitInstalled: true,
  cataloged: true,
  catalogMode: 'installed',
  unitPath: '/Library/LaunchAgents/com.app.dispatch.plist',
  unitKind: 'launchd',
  conflicts: [],
};

function fakeSpawn(code, stdoutText, stderrText) {
  return () => ({
    stdout: {
      on(event, fn) {
        if (event === 'data' && stdoutText) {
          fn(Buffer.from(stdoutText));
        }
      },
    },
    stderr: {
      on(event, fn) {
        if (event === 'data' && stderrText) {
          fn(Buffer.from(stderrText));
        }
      },
    },
    kill() {},
    on(event, fn) {
      if (event === 'close') {
        fn(code);
      }
    },
  });
}

test('parseGitHubRemote reads ssh and https origins', () => {
  assert.deepEqual(parseGitHubRemote('git@github.com:acme/app.git'), {
    owner: 'acme',
    repo: 'app',
  });
  assert.deepEqual(parseGitHubRemote('https://github.com/acme/app'), {
    owner: 'acme',
    repo: 'app',
  });
  assert.equal(parseGitHubRemote('https://gitlab.com/acme/app.git'), null);
});

test('projectGoQueue hides claimed issues and keeps holds', () => {
  const queue = projectGoQueue(
    {
      items: [
        { number: 4, title: 'Taken', createdAt: '2026-01-01T00:00:00.000Z' },
        { number: 9, title: 'Ship it', createdAt: '2026-01-01T00:00:00.000Z' },
      ],
      error: null,
      fetchedAt: '2026-01-01T00:00:01.000Z',
      pending: false,
    },
    [{ issue: 4 }],
    { 9: { nextAttemptAt: '2026-01-02T00:00:00.000Z' } },
  );
  assert.equal(queue.items.length, 1);
  assert.equal(queue.items[0].number, 9);
  assert.equal(queue.items[0].hold, '2026-01-02T00:00:00.000Z');
});

test('projectDispatcher describes the daemon, slots, and merge queue', () => {
  const now = Date.parse('2026-01-01T00:01:00.000Z');
  const view = projectDispatcher(
    member,
    {
      status: {
        daemonAlive: true,
        heartbeat: {
          pid: 42,
          lastTickAt: '2026-01-01T00:00:30.000Z',
          lastDurationMs: 1200,
          startedAt: '2026-01-01T00:00:00.000Z',
        },
        active: 1,
        maxSlots: 3,
        registry: { slots: [], claims: {} },
        mergeQueue: {
          items: [
            {
              issue: 7,
              pr: 8,
              branch: '7-x',
              status: 'queued',
              enqueuedAt: '2026-01-01T00:00:00.000Z',
            },
          ],
          active: null,
          mainGuard: { pausedClaiming: false, expectedSha: null, reason: null },
        },
      },
      slots: [
        {
          slot: { issue: 7, phase: 'implement', owner: 'sdk', branch: '7-x', worktree: '/wt/7' },
          run: { status: 'running', timedOut: false, infra: false },
        },
        {
          slot: { issue: 11, phase: 'plan', owner: 'sdk', branch: '11-plan' },
          run: { status: 'running', timedOut: false, infra: false },
        },
        {
          slot: {
            issue: 8,
            phase: 'blocked',
            owner: 'sdk',
            parkClass: 'resume_budget_exhausted',
            branch: '8-y',
          },
          run: null,
        },
      ],
    },
    now,
  );
  assert.equal(view.shortLabel, 'app');
  assert.equal(view.daemon, 'running');
  assert.equal(view.lastTickAgeSec, 30);
  assert.equal(view.slots.find((slot) => slot.issue === 7).waiting, 'the merge queue');
  assert.equal(view.slots.find((slot) => slot.issue === 11).waiting, 'the agent');
  assert.equal(view.slots.find((slot) => slot.issue === 7).run.status, 'running');
  assert.equal(view.needsYou.length, 1);
  assert.equal(view.needsYou[0].issue, 8);
  assert.equal(view.needsYou[0].waiting, 'you, /retry or /new batch');
  assert.equal(view.mergeQueue.depth, 1);
});

test('projectDispatcher marks a stopped unit without a heartbeat', () => {
  const view = projectDispatcher(member, { statusError: 'registry missing' });
  assert.equal(view.daemon, 'stopped');
  assert.equal(view.daemonAlive, false);
  assert.equal(view.statusError, 'registry missing');
  assert.deepEqual(view.slots, []);
});

test('buildDashboardSnapshot loads a member through its profile directory', () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  const seen = [];
  try {
    buildDashboardSnapshot({
      now: Date.parse('2026-01-01T00:00:00.000Z'),
      members: [{ ...member, configDir: '/profiles/zetique' }],
      load() {
        seen.push(process.env.FEDOR_CONFIG_DIR || null);
        return {
          status: {
            daemonAlive: false,
            active: 0,
            maxSlots: 1,
            registry: { slots: [], claims: {} },
          },
        };
      },
    });
  } finally {
    if (saved === undefined) {
      delete process.env.FEDOR_CONFIG_DIR;
    } else {
      process.env.FEDOR_CONFIG_DIR = saved;
    }
  }
  assert.deepEqual(seen, ['/profiles/zetique']);
});

test('buildDashboardSnapshot keeps one dispatcher when another fails to load', () => {
  const other = { ...member, root: '/repos/other', label: 'com.other.dispatch' };
  const report = buildDashboardSnapshot({
    now: Date.parse('2026-01-01T00:00:00.000Z'),
    members: [member, other],
    load(root) {
      if (root === other.root) {
        throw new Error('boom');
      }
      return {
        statusError: null,
        status: { daemonAlive: false, active: 0, maxSlots: 1, registry: { slots: [], claims: {} } },
      };
    },
  });
  assert.equal(report.dispatchers.length, 2);
  const failed = report.dispatchers.find((row) => row.root === other.root);
  assert.equal(failed.statusError, 'boom');
  assert.equal(report.error, null);
});

test('refreshGoQueue parses gh json and surfaces failures', async () => {
  const ok = await refreshGoQueue('/tmp/app', {
    command: 'gh',
    spawn: fakeSpawn(0, '[{"number":7,"title":"Alpha"}]', ''),
  });
  assert.equal(ok.error, null);
  assert.equal(ok.items[0].title, 'Alpha');

  const bad = await refreshGoQueue('/tmp/app', {
    command: 'gh',
    spawn: fakeSpawn(1, '', 'no auth'),
  });
  assert.equal(bad.items, null);
  assert.match(bad.error, /no auth/);
});

test('live snapshot fills the go queue without blocking the frame', async () => {
  let calls = 0;
  const snapshot = createLiveSnapshot({
    listMembers: () => [member],
    readFast: () => ({
      status: {
        daemonAlive: true,
        heartbeat: { pid: 1, lastTickAt: '2026-01-01T00:00:00.000Z' },
        active: 0,
        maxSlots: 2,
        registry: {
          slots: [],
          claims: { 9: { nextAttemptAt: '2026-01-02T00:00:00.000Z' } },
        },
        mergeQueue: null,
      },
      slots: [],
      events: [],
      log: [],
      improve: null,
    }),
    readHeavy: () => ({
      health: {
        verdict: 'idle_done',
        reasons: [],
        checkedAt: '2026-01-01T00:00:00.000Z',
        progressing: false,
        strikes: 0,
        healInFlight: false,
        lastHealAt: null,
      },
      gauges: { claimable: 0 },
      counters: { ticks: { ok: 1 } },
      summary: null,
    }),
    readGitHub: () => ({ owner: 'acme', repo: 'app' }),
    refreshGoQueue: async () => {
      calls += 1;
      return {
        items: [{ number: 9, title: 'Ship it', createdAt: '2026-01-01T00:00:00.000Z' }],
        error: null,
        fetchedAt: new Date().toISOString(),
      };
    },
  });

  const first = snapshot();
  assert.equal(first.dispatchers[0].queue.pending, true);
  assert.equal(first.dispatchers[0].queue.items, null);
  assert.equal(first.dispatchers[0].github.repo, 'app');
  assert.equal(first.dispatchers[0].health.verdict, 'idle_done');

  await new Promise((resolve) => setImmediate(resolve));
  const second = snapshot();
  assert.equal(calls, 1);
  assert.equal(second.dispatchers[0].queue.pending, false);
  assert.equal(second.dispatchers[0].queue.items[0].title, 'Ship it');
  assert.equal(second.dispatchers[0].queue.items[0].hold, '2026-01-02T00:00:00.000Z');
});

test('dashboard server serves the page, snapshot, and stream', async () => {
  const htmlPath = path.join(os.tmpdir(), `fedor-dash-${process.pid}.html`);
  fs.writeFileSync(htmlPath, '<!doctype html><title>dash</title>');
  const started = startDashboardServer({
    host: '127.0.0.1',
    port: 0,
    intervalMs: 60_000,
    htmlPath,
    snapshot: () => ({
      generatedAt: '2026-01-01T00:00:00.000Z',
      error: null,
      dispatchers: [{ root: '/repos/app', label: 'com.app.dispatch' }],
    }),
  });
  try {
    const url = await started.ready;
    const page = await fetch(url);
    assert.equal(page.status, 200);
    assert.match(await page.text(), /dash/);

    const body = await (await fetch(new URL('/api/snapshot', url))).json();
    assert.equal(body.dispatchers[0].label, 'com.app.dispatch');

    const stream = await new Promise((resolve, reject) => {
      const req = http.get(new URL('/api/stream', url), (res) => {
        res.setEncoding('utf8');
        let buf = '';
        res.on('data', (chunk) => {
          buf += chunk;
          if (buf.includes('data:')) {
            res.destroy();
            resolve(buf);
          }
        });
        res.on('error', (err) => {
          if (err.code !== 'ECONNRESET') {
            reject(err);
          }
        });
      });
      req.on('error', reject);
    });
    assert.match(stream, /com\.app\.dispatch/);

    const missing = await fetch(new URL('/nope', url));
    assert.equal(missing.status, 404);
    const denied = await fetch(new URL('/api/snapshot', url), { method: 'POST' });
    assert.equal(denied.status, 405);
  } finally {
    await started.close();
    fs.unlinkSync(htmlPath);
  }
});

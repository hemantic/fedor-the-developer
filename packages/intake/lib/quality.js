import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { ghJson } from './gh.js';
import { upsertIntakeIssue } from './issues.js';

const DAY_MS = 24 * 60 * 60 * 1000;

/**
 * Count phpstan baseline ignoreErrors entries.
 *
 * @param {string} root
 */
export function countPhpstanBaselineEntries(root) {
  const file = path.join(root, 'phpstan-baseline.neon');
  if (!fs.existsSync(file)) {
    return 0;
  }
  const text = fs.readFileSync(file, 'utf8');
  return (text.match(/^\s+message:/gm) || []).length;
}

/**
 * Compare current baselines to the previous intake snapshot (or origin/main).
 * jscpd no longer uses a committed fingerprint file — new clones fail the
 * diff-versus-base gate in CI, so intake only watches phpstan growth and
 * red Quality jobs on main.
 *
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {{ force?: boolean, now?: number }} [opts]
 */
export function scanQuality(root, state, opts = {}) {
  const now = opts.now ?? Date.now();
  const last = state.lastQualityScanAt ? Date.parse(state.lastQualityScanAt) : 0;
  if (!opts.force && last && now - last < DAY_MS) {
    return { skipped: 'quality scan already ran within 24h', created: [], commented: [] };
  }

  ensureMainFetched(root);
  const current = {
    phpstan: countPhpstanBaselineEntries(root),
    jscpdPhp: 0,
    jscpdJs: 0,
  };
  const previous = state.qualitySnapshot || baselinesOnMain(root);

  /** @type {string[]} */
  const signals = [];
  if (previous?.phpstan != null && current.phpstan > previous.phpstan) {
    signals.push(
      `phpstan-baseline.neon grew from ${previous.phpstan} to ${current.phpstan} entries`,
    );
  }

  for (const job of qualityJobsRedOnMain(root)) {
    signals.push(`Quality job \`${job}\` is red on origin/main`);
  }

  const stall = detectQueuedRunStall(root, now);
  if (stall) {
    signals.push(stall);
  }

  state.lastQualityScanAt = new Date(now).toISOString();
  state.qualitySnapshot = current;

  if (signals.length === 0) {
    return { skipped: 'no quality regression signals', created: [], commented: [], current };
  }

  const body = [
    '## Codebase quality signal',
    '',
    'Intake detected one or more quality regressions on `main`:',
    ...signals.map((signal) => `- ${signal}`),
    '',
    '## Expected work',
    '',
    '- Plan a focused refactor or baseline pay-down (this ticket has `plan-required`).',
    '- Prefer deleting dead code and shrinking baselines over silencing new findings.',
    '- This ticket is always `ship:review` — a human merges.',
    '',
    `Snapshot: phpstan=${current.phpstan}`,
  ].join('\n');

  const result = upsertIntakeIssue(root, state, {
    source: 'quality',
    externalId: 'daily',
    title: 'Quality: baseline or CI regression on main',
    body,
    ship: 'review',
    withGo: true,
    planRequired: true,
  });

  return {
    created: result.action === 'created' && result.issue ? [result.issue] : [],
    commented: result.action === 'commented' && result.issue ? [result.issue] : [],
    current,
    signals,
  };
}

/**
 * @param {string} root
 */
function ensureMainFetched(root) {
  try {
    execFileSync('git', ['fetch', 'origin', 'main', '--quiet'], { cwd: root, stdio: 'ignore' });
  } catch {
    // offline: compare against local files only
  }
}

/**
 * @param {string} root
 */
function baselinesOnMain(root) {
  return {
    phpstan: countBlobLines(root, 'origin/main:phpstan-baseline.neon', /^\s+message:/gm),
    jscpdPhp: 0,
    jscpdJs: 0,
  };
}

/**
 * @param {string} root
 * @param {string} spec
 * @param {RegExp} pattern
 */
function countBlobLines(root, spec, pattern) {
  try {
    const text = execFileSync('git', ['show', spec], {
      cwd: root,
      encoding: 'utf8',
      maxBuffer: 5 * 1024 * 1024,
    });
    return (text.match(pattern) || []).length;
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 * @returns {string[]}
 */
function qualityJobsRedOnMain(root) {
  try {
    const runs = ghJson(
      [
        'run',
        'list',
        '--branch',
        'main',
        '--workflow',
        'Quality',
        '--limit',
        '1',
        '--json',
        'databaseId,conclusion,status',
      ],
      { cwd: root },
    );
    const run = Array.isArray(runs) ? runs[0] : null;
    if (!run || run.status !== 'completed' || run.conclusion === 'success') {
      return [];
    }
    const jobs = ghJson(['run', 'view', String(run.databaseId), '--json', 'jobs'], { cwd: root });
    return (jobs?.jobs || [])
      .filter((job) => job.conclusion === 'failure')
      .map((job) => job.name)
      .filter((name) => /jscpd|analyse|phpstan|lint|static/i.test(name));
  } catch {
    return [];
  }
}

/**
 * Quality runs stuck in `queued` for >10 minutes with no started jobs —
 * the 2026-11-11 runner-stall class. Surfaces via the daily quality ticket.
 *
 * @param {string} root
 * @param {number} now
 * @returns {string | null}
 */
export function detectQueuedRunStall(root, now = Date.now()) {
  try {
    const runs = ghJson(
      [
        'run',
        'list',
        '--workflow',
        'Quality',
        '--status',
        'queued',
        '--limit',
        '10',
        '--json',
        'databaseId,status,createdAt,headBranch',
      ],
      { cwd: root },
    );
    const stalled = (Array.isArray(runs) ? runs : []).filter((run) => {
      const created = Date.parse(run.createdAt || '');
      return Number.isFinite(created) && now - created >= 10 * 60 * 1000;
    });
    if (!stalled.length) {
      return null;
    }
    const sample = stalled
      .slice(0, 3)
      .map((run) => `#${run.databaseId} (${run.headBranch || '?'})`)
      .join(', ');
    return `Quality has ${stalled.length} run(s) queued >10 minutes with no start (${sample}) — check self-hosted runners / docker / proxy on the runner host`;
  } catch {
    return null;
  }
}

import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { inspectRunMeta, readRunMeta } from './agent.js';
import { listFleetMembers, withFleetConfig } from './fleet.js';
import { evaluateHealth, loadHealthState } from './health.js';
import { queuedItems } from './land.js';
import { readObservation } from './metrics.js';
import { collectSnapshot } from './metrics-snapshot.js';
import { issueMergeQueueView } from './merge-queue-status.js';
import {
  daemonLogPath,
  dispatchHome,
  ghCommand,
  improveBriefPath,
  improveGoalsPath,
  improveLastPath,
} from './paths.js';
import { buildStatus, slotWaiting } from './status.js';
import { buildSummary } from './summary.js';

const EVENT_TAIL_BYTES = 32_768;
const LOG_TAIL_BYTES = 32_768;
const EVENT_FILES = 40;
const EVENT_LIMIT = 80;
const LOG_LINES = 40;

/**
 * @param {string} url
 * @returns {{ owner: string, repo: string } | null}
 */
export function parseGitHubRemote(url) {
  const text = String(url || '').trim();
  const match = text.match(/github\.com[:/]([^/:\s]+)\/([^/\s]+?)(?:\.git)?$/i);
  if (!match) {
    return null;
  }
  return { owner: match[1], repo: match[2] };
}

/**
 * @param {string} root
 * @returns {{ owner: string, repo: string } | null}
 */
export function readGitHubRepo(root) {
  try {
    const url = execFileSync('git', ['remote', 'get-url', 'origin'], {
      cwd: root,
      encoding: 'utf8',
      timeout: 2000,
      stdio: ['ignore', 'pipe', 'ignore'],
    }).trim();
    return parseGitHubRemote(url);
  } catch {
    return null;
  }
}

/**
 * Open `go` issues, excluding ones that already occupy a slot.
 *
 * @param {{ items?: Array<{ number?: number, title?: string, createdAt?: string }> | null, error?: string | null, fetchedAt?: string | null, pending?: boolean } | null | undefined} raw
 * @param {Array<{ issue?: number }>} [slots]
 * @param {Record<string, { nextAttemptAt?: string | null, blocked?: boolean }>} [claims]
 */
export function projectGoQueue(raw, slots = [], claims = {}) {
  const taken = new Set(slots.map((slot) => slot.issue));
  const items = Array.isArray(raw?.items)
    ? raw.items
        .filter((issue) => issue && !taken.has(issue.number))
        .map((issue) => {
          const hold = claims[String(issue.number)];
          return {
            number: issue.number,
            title: issue.title || '',
            createdAt: issue.createdAt || null,
            hold: hold?.nextAttemptAt || (hold?.blocked ? 'blocked' : null),
          };
        })
    : null;
  return {
    items,
    error: raw?.error || null,
    fetchedAt: raw?.fetchedAt || null,
    pending: Boolean(raw?.pending),
  };
}

/**
 * Ask GitHub for open `go` issues without blocking the dashboard loop.
 * `spawn` is injectable so tests never launch `gh`.
 *
 * @param {string} root
 * @param {{ spawn?: typeof spawn, command?: string, timeoutMs?: number }} [opts]
 * @returns {Promise<{ items: Array<Record<string, any>> | null, error: string | null, fetchedAt: string }>}
 */
export function refreshGoQueue(root, opts = {}) {
  const spawnFn = opts.spawn ?? spawn;
  const timeoutMs = opts.timeoutMs ?? 8000;
  const args = [
    'issue',
    'list',
    '--label',
    'go',
    '--state',
    'open',
    '--limit',
    '50',
    '--json',
    'number,title,createdAt',
  ];
  return new Promise((resolve) => {
    let settled = false;
    const finish = (value) => {
      if (settled) {
        return;
      }
      settled = true;
      resolve(value);
    };
    let command = opts.command;
    if (!command) {
      try {
        command = ghCommand(root);
      } catch (err) {
        finish({
          items: null,
          error: err?.message || String(err),
          fetchedAt: new Date().toISOString(),
        });
        return;
      }
    }
    let child;
    try {
      child = spawnFn(command, args, { cwd: root, stdio: ['ignore', 'pipe', 'pipe'] });
    } catch (err) {
      finish({
        items: null,
        error: err?.message || String(err),
        fetchedAt: new Date().toISOString(),
      });
      return;
    }
    if (!child || typeof child.on !== 'function') {
      finish({ items: null, error: 'spawn failed', fetchedAt: new Date().toISOString() });
      return;
    }
    let stdout = '';
    let stderr = '';
    child.stdout?.on('data', (buf) => {
      stdout += buf;
    });
    child.stderr?.on('data', (buf) => {
      stderr += buf;
    });
    const timer = setTimeout(() => {
      try {
        child.kill('SIGTERM');
      } catch {
        // already gone
      }
      finish({
        items: null,
        error: 'GitHub queue timed out',
        fetchedAt: new Date().toISOString(),
      });
    }, timeoutMs);
    child.on('error', (err) => {
      clearTimeout(timer);
      finish({
        items: null,
        error: err?.message || String(err),
        fetchedAt: new Date().toISOString(),
      });
    });
    child.on('close', (code) => {
      clearTimeout(timer);
      if (code !== 0) {
        finish({
          items: null,
          error: (stderr || stdout || `gh exited ${code}`).trim().slice(0, 300),
          fetchedAt: new Date().toISOString(),
        });
        return;
      }
      try {
        const parsed = JSON.parse(stdout || '[]');
        finish({
          items: Array.isArray(parsed) ? parsed : [],
          error: null,
          fetchedAt: new Date().toISOString(),
        });
      } catch (err) {
        finish({
          items: null,
          error: err?.message || 'invalid queue json',
          fetchedAt: new Date().toISOString(),
        });
      }
    });
  });
}

/**
 * @param {string} file
 * @param {number} maxBytes
 */
function readTail(file, maxBytes) {
  let stat;
  try {
    stat = fs.statSync(file);
  } catch {
    return '';
  }
  if (!stat.isFile() || stat.size === 0) {
    return '';
  }
  const length = Math.min(stat.size, maxBytes);
  const start = stat.size - length;
  const fd = fs.openSync(file, 'r');
  try {
    const buf = Buffer.alloc(length);
    fs.readSync(fd, buf, 0, length, start);
    let text = buf.toString('utf8');
    if (start > 0) {
      const cut = text.indexOf('\n');
      text = cut === -1 ? '' : text.slice(cut + 1);
    }
    return text;
  } finally {
    fs.closeSync(fd);
  }
}

/**
 * @param {string} file
 */
function readJson(file) {
  try {
    if (!fs.existsSync(file)) {
      return null;
    }
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch {
    return null;
  }
}

/**
 * @param {import('./registry.js').Slot} slot
 */
function inspectSlotRun(slot) {
  if (!slot?.worktree || !fs.existsSync(slot.worktree)) {
    return null;
  }
  try {
    return inspectRunMeta(readRunMeta(slot.worktree));
  } catch {
    return null;
  }
}

/**
 * @param {Record<string, any>} event
 */
function compactEvent(event) {
  const detail = {};
  for (const [key, value] of Object.entries(event)) {
    if (key === 'at' || key === 'issue' || key === 'type' || value == null || value === '') {
      continue;
    }
    const text = typeof value === 'string' ? value : JSON.stringify(value);
    detail[key] = text.length > 240 ? `${text.slice(0, 240)}…` : text;
  }
  return {
    at: event.at || null,
    issue: event.issue ?? null,
    type: event.type || 'event',
    detail,
  };
}

/**
 * @param {string} root
 */
export function readRecentEvents(root) {
  let dir;
  try {
    dir = path.join(dispatchHome(root), 'events');
  } catch {
    return [];
  }
  if (!fs.existsSync(dir)) {
    return [];
  }
  /** @type {Array<{ file: string, mtime: number }>} */
  const files = [];
  for (const name of fs.readdirSync(dir)) {
    if (!name.endsWith('.jsonl')) {
      continue;
    }
    const file = path.join(dir, name);
    let mtime = 0;
    try {
      mtime = fs.statSync(file).mtimeMs;
    } catch {
      mtime = 0;
    }
    files.push({ file, mtime });
  }
  files.sort((a, b) => b.mtime - a.mtime);
  /** @type {Array<Record<string, any>>} */
  const events = [];
  for (const entry of files.slice(0, EVENT_FILES)) {
    for (const line of readTail(entry.file, EVENT_TAIL_BYTES).split('\n')) {
      const trimmed = line.trim();
      if (!trimmed) {
        continue;
      }
      try {
        events.push(JSON.parse(trimmed));
      } catch {
        // skip a torn tail line
      }
    }
  }
  events.sort((a, b) => String(b.at || '').localeCompare(String(a.at || '')));
  return events.slice(0, EVENT_LIMIT).map(compactEvent);
}

/**
 * @param {string} root
 * @returns {string[]}
 */
export function readLogTail(root) {
  let file;
  try {
    file = daemonLogPath(root);
  } catch {
    return [];
  }
  return readTail(file, LOG_TAIL_BYTES)
    .split('\n')
    .map((line) => line.trimEnd())
    .filter((line) => line.length > 0)
    .slice(-LOG_LINES)
    .map((line) => (line.length > 400 ? `${line.slice(0, 400)}…` : line));
}

/**
 * Read improve goals and the last result. Does not create default files.
 *
 * @param {string} root
 */
export function readImprove(root) {
  let goalsFile;
  let lastFile;
  let brief;
  try {
    goalsFile = improveGoalsPath(root);
    lastFile = improveLastPath(root);
    brief = improveBriefPath(root);
  } catch {
    return null;
  }
  const goals = readJson(goalsFile);
  const last = readJson(lastFile);
  return {
    goals:
      goals && typeof goals === 'object'
        ? {
            priorities: Array.isArray(goals.priorities) ? goals.priorities : [],
            windowDays: Number(goals.windowDays) || null,
            notes: typeof goals.notes === 'string' ? goals.notes.slice(0, 500) : '',
          }
        : null,
    last:
      last && typeof last === 'object'
        ? {
            at: last.at || null,
            status: last.status || null,
            bottleneckId: last.bottleneckId || null,
            owner: last.owner || null,
            pr: last.pr ?? null,
            summary: typeof last.summary === 'string' ? last.summary.slice(0, 500) : null,
          }
        : null,
    briefExists: fs.existsSync(brief),
  };
}

/**
 * Local status, slots, and logs. No GitHub calls.
 *
 * @param {string} root
 */
export function readFast(root) {
  /** @type {{ status: any, statusError: string | null, slots: Array<{ slot: any, run: any }>, events: any[], log: string[], improve: any }} */
  const out = {
    status: null,
    statusError: null,
    slots: [],
    events: [],
    log: [],
    improve: null,
  };
  try {
    out.status = buildStatus(root, { queue: false });
    out.slots = (out.status?.registry?.slots || []).map((slot) => ({
      slot,
      run: inspectSlotRun(slot),
    }));
  } catch (err) {
    out.statusError = err?.message || String(err);
  }
  try {
    out.events = readRecentEvents(root);
  } catch {
    out.events = [];
  }
  try {
    out.log = readLogTail(root);
  } catch {
    out.log = [];
  }
  try {
    out.improve = readImprove(root);
  } catch {
    out.improve = null;
  }
  return out;
}

/**
 * Health, gauges, counters, and the day summary. Heavier than {@link readFast}
 * (git probes and a full event scan), so the live loop caches it.
 *
 * @param {string} root
 */
export function readHeavy(root) {
  const observation = readObservation(root);
  const claimable = observation?.claimable != null ? Number(observation.claimable) || 0 : 0;
  const state = loadHealthState(root);
  const snap = collectSnapshot(root, {
    tickResult: 'ok',
    summary: {},
    claimable,
    now: Date.now(),
  });
  const health = evaluateHealth(snap, { infraTransientStreak: state.infraTransientStreak });
  let summary = null;
  let summaryError = null;
  try {
    summary = buildSummary(root);
  } catch (err) {
    summaryError = err?.message || String(err);
  }
  return {
    health: {
      verdict: health.verdict,
      reasons: health.reasons,
      checkedAt: health.checkedAt,
      progressing: health.progressing,
      strikes: state.strikes,
      healInFlight: state.healInFlight,
      lastHealAt: state.lastHealAt,
    },
    gauges: {
      claimable: snap.claimable,
      stallSlots: snap.stallSlots,
      falseNeedsInput: snap.falseNeedsInput,
      runStale: snap.runStale,
      outcomeInvalid: snap.outcomeInvalid,
      gitBare: snap.gitBare,
      tickAgeSeconds: snap.tickAgeSeconds,
      tickDurationSeconds: snap.tickDurationSeconds,
      mqDepth: snap.mqDepth,
      mqOldestAge: snap.mqOldestAge,
      mqStatus: snap.mqStatus,
      phaseCounts: snap.phaseCounts,
      gateCounts: snap.gateCounts,
      awaitingAges: snap.awaitingAges,
      needsOperator: snap.needsOperator,
      awaitingCi: snap.awaitingCi,
      landing: snap.landing,
      rateLimited: snap.rateLimited,
      sdkPaused: snap.sdkPaused,
      mainGuard: snap.mainGuard,
      tokensAvailable: snap.tokensAvailable,
    },
    counters: snap.counters,
    summary,
    summaryError,
  };
}

const PHASE_ORDER = [
  'provisioning',
  'plan',
  'awaiting_approve',
  'implement',
  'awaiting_ci',
  'publishing',
  'review',
  'landing',
  'needs_input',
  'awaiting_series',
  'blocked',
  'cleanup',
];

const NEEDS_YOU = new Set([
  'awaiting_approve',
  'needs_input',
  'awaiting_series',
  'review',
  'blocked',
]);

/**
 * @param {string} phase
 */
function phaseRank(phase) {
  const index = PHASE_ORDER.indexOf(phase);
  return index === -1 ? PHASE_ORDER.length : index;
}

/**
 * @param {import('./fleet.js').FleetMember} member
 * @param {boolean} alive
 */
function daemonState(member, alive) {
  if (alive) {
    return 'running';
  }
  if (member.unitInstalled) {
    return 'stopped';
  }
  if (member.catalogMode === 'foreground') {
    return 'foreground';
  }
  return 'absent';
}

/**
 * @param {string} label
 * @param {string} root
 */
function shortLabel(label, root) {
  const stripped = String(label || '')
    .replace(/^com\./, '')
    .replace(/\.dispatch$/, '');
  return stripped || path.basename(root);
}

/**
 * @param {import('./land.js').MergeQueue | null | undefined} mq
 */
function projectMergeQueue(mq) {
  if (!mq) {
    return null;
  }
  const items = Array.isArray(mq.items) ? mq.items : [];
  const active = mq.active;
  return {
    depth: queuedItems(items).length,
    active: active
      ? {
          mode: active.mode || 'batch',
          issues: active.issues || [],
          candidateSha: active.candidateSha || null,
          startedAt: active.startedAt || null,
          attempt: active.attempt ?? null,
          failureClass: active.failureClass || null,
          failedChecks: active.failedChecks || [],
          formatRepairAttempted: Boolean(active.formatRepairAttempted),
        }
      : null,
    mainGuard: mq.mainGuard || null,
    trainSupervisor: mq.trainSupervisor
      ? {
          status: mq.trainSupervisor.status,
          issues: mq.trainSupervisor.issues || [],
          failureSummary: mq.trainSupervisor.failureSummary || null,
          startedAt: mq.trainSupervisor.startedAt || null,
          shared: Boolean(mq.trainSupervisor.shared),
        }
      : null,
    release: mq.release || null,
    provenSha: mq.provenSha || null,
    nextBatchSize: mq.nextBatchSize ?? null,
    queueNonEmptySince: mq.queueNonEmptySince || null,
    items: items.map((item) => ({
      issue: item.issue,
      pr: item.pr ?? null,
      branch: item.branch || null,
      status: item.status || null,
      enqueuedAt: item.enqueuedAt || null,
      error: item.error || null,
    })),
  };
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {any} run
 * @param {import('./land.js').MergeQueue | null} queue
 */
function projectSlot(slot, run, queue) {
  const mergeQueue = issueMergeQueueView({ issue: slot.issue, slot, queue });
  return {
    issue: slot.issue,
    phase: slot.phase,
    owner: slot.owner,
    branch: slot.branch || null,
    worktree: slot.worktree || null,
    appUrl: slot.appUrl || null,
    port: slot.port ?? null,
    vitePort: slot.vitePort ?? null,
    agentId: slot.agentId || null,
    runId: slot.runId || null,
    waiting: slotWaiting(slot, run, mergeQueue),
    mergeQueue: mergeQueue.state === 'off_train' ? null : mergeQueue,
    resumesUsed: slot.resumesUsed || 0,
    prepushResumesUsed: slot.prepushResumesUsed || 0,
    conflictResumesUsed: slot.conflictResumesUsed || 0,
    ciLastChanceUsed: Boolean(slot.ciLastChanceUsed),
    provision: slot.provision || null,
    lastGate: slot.lastGate || null,
    lastFailureClass: slot.lastFailureClass || null,
    lastFailureSignature: slot.lastFailureSignature || null,
    parkClass: slot.parkClass || null,
    parkDetail: slot.parkDetail || null,
    needsInputReason: slot.needsInputReason || null,
    seriesDependsOn: slot.seriesDependsOn ?? null,
    prConflicting: Boolean(slot.prConflicting),
    claimedAt: slot.claimedAt || null,
    fast: Boolean(slot.fast),
    qualityRunStatus: slot.qualityRunStatus || null,
    ciPendingSince: slot.ciPendingSince || null,
    awaitingCiSince: slot.awaitingCiSince || null,
    reviewGreenSha: slot.reviewGreenSha || null,
    mergeQueueDrop: slot.mergeQueueDrop || null,
    chats: Array.isArray(slot.chats)
      ? slot.chats.map((chat) => ({
          id: chat.id,
          role: chat.role || null,
          kind: chat.kind || null,
          model: chat.model || null,
        }))
      : [],
    run: run
      ? {
          status: run.status,
          error: run.error || null,
          timedOut: Boolean(run.timedOut),
          infra: Boolean(run.infra),
        }
      : null,
  };
}

/**
 * @param {import('./fleet.js').FleetMember} member
 * @param {any} parts
 * @param {number} [now]
 */
export function projectDispatcher(member, parts, now = Date.now()) {
  const status = parts?.status || null;
  const alive = Boolean(status?.daemonAlive);
  const beat = status?.heartbeat || null;
  const lastTickAt = beat?.lastTickAt || null;
  const lastTickAgeSec =
    lastTickAt != null ? Math.max(0, Math.round((now - Date.parse(lastTickAt)) / 1000)) : null;
  const queue = status?.mergeQueue || null;
  const slotEntries =
    parts?.slots ||
    (status?.registry?.slots || []).map((slot) => ({
      slot,
      run: null,
    }));
  const projected = slotEntries.map((entry) => projectSlot(entry.slot, entry.run, queue));
  projected.sort((a, b) => phaseRank(a.phase) - phaseRank(b.phase) || a.issue - b.issue);
  const needsYou = projected.filter((slot) => NEEDS_YOU.has(slot.phase));
  const claims = Object.entries(status?.registry?.claims || {}).map(([issue, claim]) => ({
    issue: Number(issue),
    failures: claim?.failures ?? 0,
    nextAttemptAt: claim?.nextAttemptAt || null,
    blocked: Boolean(claim?.blocked),
    error: claim?.error || null,
  }));
  const heavy = parts?.heavy && !parts.heavy.error ? parts.heavy : null;
  return {
    root: member.root,
    label: member.label || '',
    shortLabel: shortLabel(member.label, member.root),
    name: path.basename(member.root),
    configDir: member.configDir || null,
    unitInstalled: Boolean(member.unitInstalled),
    cataloged: Boolean(member.cataloged),
    catalogMode: member.catalogMode || null,
    unitKind: member.unitKind || null,
    unitPath: member.unitPath || null,
    conflicts: member.conflicts || [],
    daemon: daemonState(member, alive),
    daemonAlive: alive,
    statusError: parts?.statusError || null,
    heartbeat: beat
      ? {
          pid: beat.pid ?? null,
          startedAt: beat.startedAt || null,
          lastTickAt,
          lastDurationMs: beat.lastDurationMs ?? null,
        }
      : null,
    lastTickAt,
    lastTickAgeSec,
    pausedUntil: status?.pausedUntil || null,
    rateLimitedUntil: status?.rateLimitedUntil || null,
    rateLimitReason: status?.rateLimitReason || null,
    active: status?.active ?? 0,
    maxSlots: status?.maxSlots ?? 0,
    slots: projected,
    needsYou,
    claims,
    mergeQueue: projectMergeQueue(queue),
    queue: projectGoQueue(parts?.queue, projected, status?.registry?.claims || {}),
    health: heavy?.health || null,
    gauges: heavy?.gauges || null,
    counters: heavy?.counters || null,
    summary: heavy?.summary || null,
    summaryError: heavy?.summaryError || null,
    heavyError: parts?.heavy?.error || null,
    improve: parts?.improve || null,
    events: parts?.events || [],
    log: parts?.log || [],
    github: parts?.github?.owner && parts?.github?.repo ? parts.github : null,
  };
}

/**
 * @param {{
 *   now?: number,
 *   members?: import('./fleet.js').FleetMember[],
 *   listMembers?: () => import('./fleet.js').FleetMember[],
 *   load?: (root: string, now: number) => any,
 * }} [opts]
 */
export function buildDashboardSnapshot(opts = {}) {
  const now = opts.now ?? Date.now();
  /** @type {import('./fleet.js').FleetMember[]} */
  let members = [];
  let error = null;
  try {
    members = opts.members ?? (opts.listMembers ? opts.listMembers() : listFleetMembers());
  } catch (err) {
    error = err?.message || String(err);
  }
  const load = opts.load ?? ((root) => readFast(root));
  const dispatchers = members.map((member) => {
    try {
      const parts = withFleetConfig(member.configDir, () => load(member.root, now) || {});
      return projectDispatcher(member, parts, now);
    } catch (err) {
      return projectDispatcher(member, { statusError: err?.message || String(err) }, now);
    }
  });
  dispatchers.sort(
    (a, b) => a.shortLabel.localeCompare(b.shortLabel) || a.root.localeCompare(b.root),
  );
  return {
    generatedAt: new Date(now).toISOString(),
    error,
    dispatchers,
  };
}

/**
 * Snapshot source for the live server. Local files refresh every call.
 * Health and the day summary are cached. The GitHub `go` queue refreshes
 * in the background so a slow `gh` cannot stall the stream.
 *
 * @param {{
 *   queueIntervalMs?: number,
 *   heavyIntervalMs?: number,
 *   githubIntervalMs?: number,
 *   memberIntervalMs?: number,
 *   listMembers?: () => import('./fleet.js').FleetMember[],
 *   readFast?: (root: string) => any,
 *   readHeavy?: (root: string) => any,
 *   readGitHub?: (root: string) => { owner: string, repo: string } | null,
 *   refreshGoQueue?: typeof refreshGoQueue,
 * }} [opts]
 */
export function createLiveSnapshot(opts = {}) {
  const queueIntervalMs = opts.queueIntervalMs ?? 30_000;
  const heavyIntervalMs = opts.heavyIntervalMs ?? 8_000;
  const githubIntervalMs = opts.githubIntervalMs ?? 5 * 60_000;
  const memberIntervalMs = opts.memberIntervalMs ?? 5_000;
  const readFastFn = opts.readFast ?? readFast;
  const readHeavyFn = opts.readHeavy ?? readHeavy;
  const readGitHubFn = opts.readGitHub ?? readGitHubRepo;
  const refresh = opts.refreshGoQueue ?? refreshGoQueue;
  /** @type {Map<string, { items: any[] | null, error: string | null, fetchedAt: string | null, pending: boolean }>} */
  const queues = new Map();
  /** @type {Map<string, { at: number, value: any }>} */
  const heavy = new Map();
  /** @type {Map<string, { at: number, value: any }>} */
  const github = new Map();
  /** @type {{ at: number, members: import('./fleet.js').FleetMember[] | null }} */
  let membersCache = { at: 0, members: null };

  /**
   * @param {Map<string, { at: number, value: any }>} cache
   * @param {string} key
   * @param {number} now
   * @param {number} ttl
   * @param {() => any} compute
   */
  function cached(cache, key, now, ttl, compute) {
    const hit = cache.get(key);
    if (hit && now - hit.at < ttl) {
      return hit.value;
    }
    let value;
    try {
      value = compute();
    } catch (err) {
      value = { error: err?.message || String(err) };
    }
    cache.set(key, { at: now, value });
    return value;
  }

  /**
   * @param {string} root
   * @param {number} now
   */
  function kickQueue(root, now) {
    const current = queues.get(root);
    const fetchedAt = current?.fetchedAt ? Date.parse(current.fetchedAt) : 0;
    const fresh = Boolean(current?.fetchedAt) && now - fetchedAt < queueIntervalMs;
    if (current?.pending || fresh) {
      return;
    }
    queues.set(root, {
      items: current?.items ?? null,
      error: current?.error ?? null,
      fetchedAt: current?.fetchedAt ?? null,
      pending: true,
    });
    Promise.resolve()
      .then(() => refresh(root))
      .then((result) => {
        const prev = queues.get(root);
        queues.set(root, {
          items: result?.error ? (prev?.items ?? null) : (result?.items ?? null),
          error: result?.error || null,
          fetchedAt: result?.fetchedAt || new Date().toISOString(),
          pending: false,
        });
      })
      .catch((err) => {
        const prev = queues.get(root);
        queues.set(root, {
          items: prev?.items ?? null,
          error: err?.message || String(err),
          fetchedAt: new Date().toISOString(),
          pending: false,
        });
      });
  }

  return function snapshot() {
    const now = Date.now();
    return buildDashboardSnapshot({
      now,
      listMembers() {
        if (opts.listMembers) {
          return opts.listMembers();
        }
        if (membersCache.members && now - membersCache.at < memberIntervalMs) {
          return membersCache.members;
        }
        const members = listFleetMembers();
        membersCache = { at: now, members };
        return members;
      },
      load(root) {
        const fast = readFastFn(root);
        const githubValue = cached(github, root, now, githubIntervalMs, () => readGitHubFn(root));
        const heavyValue = cached(heavy, root, now, heavyIntervalMs, () => readHeavyFn(root));
        kickQueue(root, now);
        return {
          ...fast,
          github: githubValue,
          heavy: heavyValue,
          queue: queues.get(root) || { items: null, error: null, fetchedAt: null, pending: false },
        };
      },
    });
  };
}

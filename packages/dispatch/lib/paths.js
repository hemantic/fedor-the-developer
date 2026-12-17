import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { getFedorConfig, mainCheckoutFromCwd as coreMainCheckout, serviceLabel } from '@fedor/core';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

/** Absolute path to this package (`packages/dispatch`). */
export function packageRoot() {
  return path.resolve(__dirname, '..');
}

/**
 * Target checkout the dispatcher operates on.
 * `FEDOR_REPO_ROOT` wins; otherwise the git root of `cwd`.
 * This package does not live inside the target repo.
 */
export function repoRoot() {
  if (process.env.FEDOR_REPO_ROOT) {
    return path.resolve(process.env.FEDOR_REPO_ROOT);
  }
  return coreMainCheckout(process.cwd(), process.cwd());
}

/** Basename of the main checkout (not a linked worktree folder name). */
export function appName(root = repoRoot()) {
  return path.basename(mainCheckoutFromCwd(root));
}

/**
 * `~/.fedor/worktrees/<app>` or `~/.cursor/worktrees/<app>`.
 * `FEDOR_WORKTREES_BASE` is an absolute override. Otherwise `.fedor/state-machine.json`
 * `worktreesBase` (`fedor` default, `cursor` to share the Zetique layout).
 *
 * @param {string} [root]
 */
export function worktreesBase(root = repoRoot()) {
  if (process.env.FEDOR_WORKTREES_BASE) {
    return path.resolve(process.env.FEDOR_WORKTREES_BASE);
  }
  const baseName = stateMachine(root).worktreesBase === 'cursor' ? '.cursor' : '.fedor';
  return path.join(os.homedir(), baseName, 'worktrees', appName(root));
}

/**
 * @param {string} [root]
 */
function stateMachine(root = repoRoot()) {
  return getFedorConfig(root).stateMachine;
}

export function dispatchHome(root = repoRoot()) {
  return path.join(worktreesBase(root), '.dispatch');
}

export function registryPath(root = repoRoot()) {
  return path.join(dispatchHome(root), 'registry.json');
}

export function slotDir(worktreePath) {
  return path.join(worktreePath, '.dispatch');
}

export function slotJsonPath(worktreePath) {
  return path.join(slotDir(worktreePath), 'slot.json');
}

export function lockPath(root = repoRoot()) {
  return path.join(dispatchHome(root), 'lock.json');
}

export function heartbeatPath(root = repoRoot()) {
  return path.join(dispatchHome(root), 'heartbeat.json');
}

export function daemonLogPath(root = repoRoot()) {
  return path.join(dispatchHome(root), 'daemon.log');
}

export function provisionResultPath(root, issue) {
  return path.join(dispatchHome(root), 'results', `${issue}.json`);
}

export function provisionJobPath(root, issue) {
  return path.join(dispatchHome(root), 'jobs', `${issue}.json`);
}

/**
 * Concurrent capacity. Prefers `DISPATCH_MAX_IN_FLIGHT`, then
 * `DISPATCH_MAX_SLOTS` (legacy alias), then `.fedor/state-machine.json`.
 */
export function maxSlots(root = repoRoot()) {
  const raw = process.env.DISPATCH_MAX_IN_FLIGHT ?? process.env.DISPATCH_MAX_SLOTS;
  if (raw != null && raw !== '') {
    const n = Number.parseInt(raw, 10);
    return Number.isFinite(n) && n > 0 ? n : 5;
  }
  return stateMachine(root).maxSlots;
}

/** Alias for {@link maxSlots}. */
export function maxInFlight() {
  return maxSlots();
}

export function maxResumes(root = repoRoot()) {
  const raw = process.env.DISPATCH_MAX_RESUMES;
  if (raw != null && raw !== '') {
    const n = Number.parseInt(raw, 10);
    return Number.isFinite(n) && n > 0 ? n : 4;
  }
  return stateMachine(root).maxResumes;
}

/** How long a pending Quality / check keeps its slot before the wait is parked. */
export function ciHoldMs(root = repoRoot()) {
  const raw = process.env.DISPATCH_CI_HOLD_MS;
  if (raw != null && raw !== '') {
    const n = Number.parseInt(raw, 10);
    return Number.isFinite(n) && n >= 0 ? n : 120_000;
  }
  return stateMachine(root).ciHoldMs;
}

/** No Quality run for HEAD after this long in awaiting_ci → watchdog. */
export function ciWatchdogMs() {
  const n = Number.parseInt(process.env.DISPATCH_CI_WATCHDOG_MS ?? String(10 * 60 * 1000), 10);
  return Number.isFinite(n) && n >= 0 ? n : 10 * 60 * 1000;
}

/** Hard cap on one SDK run. A dead process is detected earlier via heartbeat. */
export function runTimeoutMs(root = repoRoot()) {
  const raw = process.env.DISPATCH_RUN_TIMEOUT_MIN;
  const minutes =
    raw != null && raw !== '' ? Number.parseInt(raw, 10) : stateMachine(root).runTimeoutMin;
  const value = Number.isFinite(minutes) && minutes > 0 ? minutes : 120;
  return value * 60 * 1000;
}

export function tickIntervalMs(root = repoRoot()) {
  const raw = process.env.DISPATCH_INTERVAL_MS;
  if (raw != null && raw !== '') {
    const n = Number.parseInt(raw, 10);
    return Number.isFinite(n) && n >= 5000 ? n : 60_000;
  }
  return stateMachine(root).tickIntervalMs;
}

export function modelId(root = repoRoot()) {
  return process.env.DISPATCH_MODEL || stateMachine(root).model || 'composer-2.5';
}

/** `claude-opus-5-5` → `claude`, `gpt-5.6-sol` → `gpt`, `cursor-grok-4.6` → `grok`. */
export function modelFamily(id) {
  return String(id)
    .replace(/^cursor-/, '')
    .split('-')[0];
}

/**
 * Self-review subagents never share the author's model family. A configured
 * reviewer from the same family is ignored.
 *
 * Used for the Cursor SDK last-chance model (`strongerModelId`), not for the
 * post-publish review. That review runs on the Codex CLI.
 */
export function reviewModelId(root = repoRoot()) {
  const author = modelFamily(modelId(root));
  const configured = process.env.DISPATCH_REVIEW_MODEL || stateMachine(root).reviewModel;
  if (configured && modelFamily(configured) !== author) {
    return configured;
  }
  return author === 'claude' ? 'gpt-5.6-sol' : 'claude-opus-5-5';
}

/**
 * Codex CLI model for the post-publish review.
 *
 * The CLI takes a model slug, not a family. `gpt-6.2-astra` is the current
 * Astra line (`gpt-6-astra` is the previous generation).
 */
export function codexReviewModelId() {
  const configured = process.env.DISPATCH_CODEX_REVIEW_MODEL?.trim();
  return configured || 'gpt-6.2-astra';
}

/** Stronger model used on a repeated own CI failure signature. */
export function strongerModelId() {
  return process.env.DISPATCH_STRONGER_MODEL ?? reviewModelId();
}

/**
 * Fill empty environment variables from the checkout `.env`.
 * Does not override variables that are already set.
 *
 * @param {string} root
 */
export function loadProjectEnv(root = repoRoot()) {
  const file = path.join(root, '.env');
  if (!fs.existsSync(file)) {
    return;
  }
  for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
    const match = line.match(/^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)\s*$/);
    if (!match) {
      continue;
    }
    if (process.env[match[1]] != null && process.env[match[1]] !== '') {
      continue;
    }
    let value = match[2].trim();
    if (
      (value.startsWith('"') && value.endsWith('"')) ||
      (value.startsWith("'") && value.endsWith("'"))
    ) {
      value = value.slice(1, -1);
    }
    process.env[match[1]] = value;
  }
}

/** Main checkout path from any linked worktree or the main tree. */
export function mainCheckoutFromCwd(cwd = process.cwd()) {
  return coreMainCheckout(cwd, cwd);
}

export function ensureDir(dir) {
  fs.mkdirSync(dir, { recursive: true });
}

export function metricsDir(root = repoRoot()) {
  return path.join(dispatchHome(root), 'metrics');
}

export function metricsCurrentPath(root = repoRoot()) {
  return path.join(metricsDir(root), 'current.prom');
}

export function metricsCountersPath(root = repoRoot()) {
  return path.join(metricsDir(root), 'counters.json');
}

export function metricsTasksPath(root = repoRoot()) {
  return path.join(metricsDir(root), 'tasks.jsonl');
}

export function metricsRunsPath(root = repoRoot()) {
  return path.join(metricsDir(root), 'runs.jsonl');
}

export function healthStatePath(root = repoRoot()) {
  return path.join(metricsDir(root), 'health.json');
}

export function metricsObservationPath(root = repoRoot()) {
  return path.join(metricsDir(root), 'observation.json');
}

export function metricsCountersLockPath(root = repoRoot()) {
  return path.join(metricsDir(root), 'counters.lock');
}

export function healDir(root = repoRoot()) {
  return path.join(dispatchHome(root), 'heal');
}

export function healBriefPath(root = repoRoot()) {
  return path.join(healDir(root), 'brief.json');
}

export function healRunMetaPath(root = repoRoot()) {
  return path.join(healDir(root), 'run-meta.json');
}

export function healLaunchesPath(root = repoRoot()) {
  return path.join(healDir(root), 'launches.jsonl');
}

export function healOutcomePath(root = repoRoot()) {
  return path.join(healDir(root), 'outcome.json');
}

export function healPromptPath(root = repoRoot()) {
  return path.join(healDir(root), 'prompt.txt');
}

export function mergeQueueSupervisorDir(root = repoRoot()) {
  return path.join(dispatchHome(root), 'merge-queue-supervisor');
}

export function mergeQueueSupervisorMetaPath(root = repoRoot()) {
  return path.join(mergeQueueSupervisorDir(root), 'run-meta.json');
}

export function mergeQueueSupervisorOutcomePath(root = repoRoot()) {
  return path.join(mergeQueueSupervisorDir(root), 'outcome.json');
}

export function mergeQueueSupervisorPromptPath(root = repoRoot()) {
  return path.join(mergeQueueSupervisorDir(root), 'prompt.txt');
}

/** Health check every N daemon ticks. Default 5. */
export function healEveryTicks() {
  const n = Number.parseInt(process.env.DISPATCH_HEAL_EVERY_TICKS ?? '5', 10);
  return Number.isFinite(n) && n > 0 ? n : 5;
}

/** Degraded verdicts in a row before heal. Default 2. */
export function healStrikes() {
  const n = Number.parseInt(process.env.DISPATCH_HEAL_STRIKES ?? '2', 10);
  return Number.isFinite(n) && n > 0 ? n : 2;
}

/** Minimum gap between heal launches. Default 30 minutes. */
export function healCooldownMs() {
  const n = Number.parseInt(process.env.DISPATCH_HEAL_COOLDOWN_MS ?? String(30 * 60 * 1000), 10);
  return Number.isFinite(n) && n >= 0 ? n : 30 * 60 * 1000;
}

/** CI / merge-queue age above this counts as stalled. Default 30 minutes. */
export function stallAgeMs() {
  const n = Number.parseInt(process.env.DISPATCH_STALL_AGE_MS ?? String(30 * 60 * 1000), 10);
  return Number.isFinite(n) && n >= 0 ? n : 30 * 60 * 1000;
}

export function improveDir(root = repoRoot()) {
  return path.join(dispatchHome(root), 'improve');
}

export function improveGoalsPath(root = repoRoot()) {
  return path.join(improveDir(root), 'goals.json');
}

export function improveBriefPath(root = repoRoot()) {
  return path.join(improveDir(root), 'brief.json');
}

export function improvePromptPath(root = repoRoot()) {
  return path.join(improveDir(root), 'prompt.txt');
}

export function improveRunMetaPath(root = repoRoot()) {
  return path.join(improveDir(root), 'run-meta.json');
}

export function improveOutcomePath(root = repoRoot()) {
  return path.join(improveDir(root), 'outcome.json');
}

export function improveLaunchesPath(root = repoRoot()) {
  return path.join(improveDir(root), 'launches.jsonl');
}

export function improveLastPath(root = repoRoot()) {
  return path.join(improveDir(root), 'last.json');
}

export function improveLogPath(root = repoRoot()) {
  return path.join(improveDir(root), 'improve.log');
}

export function maintainDir(root = repoRoot()) {
  return path.join(dispatchHome(root), 'maintain');
}

export function backfillParkClassStatePath(root = repoRoot()) {
  return path.join(maintainDir(root), 'backfill-park-class.json');
}

export function backfillParkClassLogPath(root = repoRoot()) {
  return path.join(maintainDir(root), 'backfill-park-class.jsonl');
}

/** Gap between daemon `backfill-park-class` runs. Default 7 days. */
export function backfillParkClassIntervalMs() {
  const n = Number.parseInt(
    process.env.DISPATCH_BACKFILL_PARK_CLASS_INTERVAL_MS ?? String(7 * 24 * 60 * 60 * 1000),
    10,
  );
  return Number.isFinite(n) && n >= 0 ? n : 7 * 24 * 60 * 60 * 1000;
}

/** Minimum gap between improve runs. Default 24 hours. */
export function improveIntervalMs() {
  const n = Number.parseInt(
    process.env.DISPATCH_IMPROVE_INTERVAL_MS ?? String(24 * 60 * 60 * 1000),
    10,
  );
  return Number.isFinite(n) && n >= 0 ? n : 24 * 60 * 60 * 1000;
}

/** Local hour (0–23) for the daily improve launchd job. Default 9. */
export function improveHourLocal() {
  const n = Number.parseInt(process.env.DISPATCH_IMPROVE_HOUR ?? '9', 10);
  if (!Number.isFinite(n) || n < 0 || n > 23) {
    return 9;
  }
  return Math.floor(n);
}

/** @param {string} [root] */
export function serviceName(root = repoRoot()) {
  return serviceLabel(root, 'dispatch', stateMachine(root).serviceName);
}

/**
 * Daily improve unit. Follows the dispatch label so the pair is
 * `com.<app>.dispatch` and `com.<app>.dispatch-improve`.
 *
 * @param {string} [root]
 */
export function improveServiceName(root = repoRoot()) {
  const name = serviceName(root);
  if (name.endsWith('.dispatch')) {
    return `${name}-improve`;
  }
  return serviceLabel(root, 'dispatch-improve', '');
}

/** @param {string} [root] */
export function ghCommand(root = repoRoot()) {
  if (process.env.FEDOR_GH_COMMAND) {
    return process.env.FEDOR_GH_COMMAND;
  }
  try {
    return getFedorConfig(root).adapters.github.command || 'gh';
  } catch {
    return 'gh';
  }
}

/** @param {string} [root] */
export function agentAdapterKind(root = repoRoot()) {
  try {
    return getFedorConfig(root).adapters.agent.kind || 'cursor-sdk';
  } catch {
    return 'cursor-sdk';
  }
}

/** @param {string} [root] */
export function agentCliCommand(root = repoRoot()) {
  return (
    process.env.FEDOR_AGENT_COMMAND ||
    (() => {
      try {
        return getFedorConfig(root).adapters.agent.command;
      } catch {
        return 'cursor';
      }
    })() ||
    'cursor'
  );
}

/**
 * BB adapter settings from `.fedor/adapters.json`.
 *
 * @param {string} [root]
 * @returns {{
 *   command: string,
 *   provider: string,
 *   model: string,
 *   permissionMode: 'accept-edits'|'auto'|'full',
 *   projectId: string,
 *   serverUrl: string,
 * }}
 */
/**
 * Claude Code adapter settings from `.fedor/adapters.json`.
 * Empty model lets the `claude` CLI use its own default.
 *
 * @param {string} [root]
 * @returns {{
 *   command: string,
 *   model: string,
 *   permissionMode: 'acceptEdits'|'auto'|'bypassPermissions'|'manual'|'dontAsk'|'plan',
 * }}
 */
export function claudeAdapterConfig(root = repoRoot()) {
  try {
    const claude = getFedorConfig(root).adapters.agent.claude || {};
    return {
      command: claude.command || 'claude',
      model: claude.model || '',
      permissionMode: claude.permissionMode || 'bypassPermissions',
    };
  } catch {
    return {
      command: 'claude',
      model: '',
      permissionMode: 'bypassPermissions',
    };
  }
}

export function bbAdapterConfig(root = repoRoot()) {
  try {
    const bb = getFedorConfig(root).adapters.agent.bb || {};
    return {
      command: bb.command || 'bb',
      provider: bb.provider || '',
      model: bb.model || '',
      permissionMode: bb.permissionMode || 'full',
      projectId: bb.projectId || '',
      serverUrl: bb.serverUrl || '',
    };
  } catch {
    return {
      command: 'bb',
      provider: '',
      model: '',
      permissionMode: 'full',
      projectId: '',
      serverUrl: '',
    };
  }
}

/** Cached BB project id for this dispatch home. @param {string} [root] */
export function bbProjectCachePath(root = repoRoot()) {
  return path.join(dispatchHome(root), 'bb-project.json');
}

/** File lock while ensuring a BB project. @param {string} [root] */
export function bbProjectLockPath(root = repoRoot()) {
  return path.join(dispatchHome(root), 'bb-project.lock');
}

/** @param {string} [root] */
export function ciGate(root = repoRoot()) {
  return stateMachine(root).ciGate;
}

/**
 * Shell command run after the worktree is created.
 * Null skips setup. The Zetique profile sets `make setup-worktree`.
 *
 * @param {string} [root]
 */
export function provisionCommand(root = repoRoot()) {
  return stateMachine(root).provisionCommand;
}

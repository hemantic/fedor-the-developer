import { execFileSync } from 'node:child_process';
import os from 'node:os';
import path from 'node:path';
import { getFedorConfig } from './config.js';
import { ensureDir } from './lock.js';

/**
 * Main checkout path from any linked worktree or the main tree.
 * @param {string} [cwd]
 * @param {string} [fallback]
 */
export function mainCheckoutFromCwd(cwd = process.cwd(), fallback = cwd) {
  try {
    const common = execFileSync(
      'git',
      ['rev-parse', '--path-format=absolute', '--git-common-dir'],
      {
        cwd,
        encoding: 'utf8',
      },
    ).trim();
    return path.dirname(common);
  } catch {
    return fallback;
  }
}

/**
 * @param {string} root
 */
export function appName(root) {
  return path.basename(mainCheckoutFromCwd(root, root));
}

/**
 * Launchd/systemd label segment for this checkout. The directory name stays
 * as the slug. Shared names like `com.fedor.dispatch` are not derived here.
 *
 * @param {string} root
 */
export function appSlug(root) {
  const slug = appName(root)
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return slug || 'app';
}

/** Names that every project used to share. Treated as unset. */
const LEGACY_SERVICE_NAMES = new Set([
  '',
  'com.fedor.dispatch',
  'com.fedor.intake',
  'com.fedor.dispatch-improve',
]);

/**
 * `com.<app>.<kind>` unless the profile sets a real per-project label.
 *
 * @param {string} root
 * @param {string} kind `dispatch`, `intake`, or `dispatch-improve`
 * @param {string} [configured]
 */
export function serviceLabel(root, kind, configured = '') {
  const name = String(configured || '').trim();
  if (name && !LEGACY_SERVICE_NAMES.has(name)) {
    return name;
  }
  return `com.${appSlug(root)}.${kind}`;
}

/**
 * @param {string} root
 * @param {'dispatch' | 'intake'} kind
 */
function homeKind(root, kind) {
  const cfg = getFedorConfig(root);
  const baseName = cfg.stateMachine.worktreesBase === 'cursor' ? '.cursor' : '.fedor';
  const override =
    kind === 'dispatch' ? process.env.DISPATCH_STATE_DIR : process.env.INTAKE_STATE_DIR;
  if (override) {
    return override;
  }
  return path.join(os.homedir(), baseName, 'worktrees', appName(root), `.${kind}`);
}

/**
 * @param {string} root
 */
export function worktreesBase(root) {
  const cfg = getFedorConfig(root);
  const baseName = cfg.stateMachine.worktreesBase === 'cursor' ? '.cursor' : '.fedor';
  return path.join(os.homedir(), baseName, 'worktrees', appName(root));
}

/** @param {string} root */
export function dispatchHome(root) {
  return homeKind(root, 'dispatch');
}

/** @param {string} root */
export function intakeHome(root) {
  return homeKind(root, 'intake');
}

/** @param {string} root */
export function registryPath(root) {
  return path.join(dispatchHome(root), 'registry.json');
}

/** @param {string} worktreePath */
export function slotDir(worktreePath) {
  return path.join(worktreePath, '.dispatch');
}

/** @param {string} worktreePath */
export function slotJsonPath(worktreePath) {
  return path.join(slotDir(worktreePath), 'slot.json');
}

/** @param {string} root */
export function dispatchLockPath(root) {
  return path.join(dispatchHome(root), 'lock.json');
}

/** @param {string} root */
export function intakeLockPath(root) {
  return path.join(intakeHome(root), 'lock.json');
}

/** @param {string} root */
export function heartbeatPath(root) {
  return path.join(dispatchHome(root), 'heartbeat.json');
}

/** @param {string} root */
export function daemonLogPath(root) {
  return path.join(dispatchHome(root), 'daemon.log');
}

/** @param {string} root */
export function intakeDaemonLogPath(root) {
  return path.join(intakeHome(root), 'daemon.log');
}

/** @param {string} root */
export function intakeStatePath(root) {
  return path.join(intakeHome(root), 'state.json');
}

/**
 * @param {string} root
 * @param {number|string} issue
 */
export function provisionResultPath(root, issue) {
  return path.join(dispatchHome(root), 'results', `${issue}.json`);
}

/**
 * @param {string} root
 * @param {number|string} issue
 */
export function provisionJobPath(root, issue) {
  return path.join(dispatchHome(root), 'jobs', `${issue}.json`);
}

/** @param {string} root */
export function maxSlots(root) {
  const env = Number.parseInt(process.env.DISPATCH_MAX_SLOTS ?? '', 10);
  if (Number.isFinite(env) && env > 0) {
    return env;
  }
  return getFedorConfig(root).stateMachine.maxSlots;
}

/** @param {string} root */
export function maxResumes(root) {
  const env = Number.parseInt(process.env.DISPATCH_MAX_RESUMES ?? '', 10);
  if (Number.isFinite(env) && env > 0) {
    return env;
  }
  return getFedorConfig(root).stateMachine.maxResumes;
}

/** @param {string} root */
export function ciHoldMs(root) {
  const env = Number.parseInt(process.env.DISPATCH_CI_HOLD_MS ?? '', 10);
  if (Number.isFinite(env) && env >= 0) {
    return env;
  }
  return getFedorConfig(root).stateMachine.ciHoldMs;
}

/** @param {string} root */
export function runTimeoutMs(root) {
  const env = Number.parseInt(process.env.DISPATCH_RUN_TIMEOUT_MIN ?? '', 10);
  const minutes =
    Number.isFinite(env) && env > 0 ? env : getFedorConfig(root).stateMachine.runTimeoutMin;
  return minutes * 60 * 1000;
}

/** @param {string} root */
export function tickIntervalMs(root) {
  const env = Number.parseInt(process.env.DISPATCH_INTERVAL_MS ?? '', 10);
  if (Number.isFinite(env) && env >= 5000) {
    return env;
  }
  return getFedorConfig(root).stateMachine.tickIntervalMs;
}

/** @param {string} root */
export function intakeTickIntervalMs(root) {
  const env = Number.parseInt(process.env.INTAKE_INTERVAL_MS ?? '', 10);
  if (Number.isFinite(env) && env >= 5000) {
    return env;
  }
  return getFedorConfig(root).intake.tickIntervalMs;
}

/** @param {string} [_root] */
export function modelId(_root) {
  return process.env.DISPATCH_MODEL ?? getFedorConfig(_root ?? process.cwd()).stateMachine.model;
}

/** `claude-opus-5-5` → `claude` */
export function modelFamily(id) {
  return String(id)
    .replace(/^cursor-/, '')
    .split('-')[0];
}

/** @param {string} [root] */
export function reviewModelId(root) {
  const author = modelFamily(modelId(root));
  const configured =
    process.env.DISPATCH_REVIEW_MODEL ??
    getFedorConfig(root ?? process.cwd()).stateMachine.reviewModel;
  if (configured && modelFamily(configured) !== author) {
    return configured;
  }
  return author === 'claude' ? 'gpt-5.6-sol' : 'claude-opus-5-5';
}

export { ensureDir };

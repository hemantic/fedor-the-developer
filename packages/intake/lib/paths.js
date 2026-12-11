import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { getFedorConfig, serviceLabel } from '@fedor/core';
import {
  mainCheckoutFromCwd as dispatchMainCheckout,
  repoRoot as dispatchRepoRoot,
  worktreesBase as dispatchWorktreesBase,
} from '../../dispatch/lib/paths.js';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

/** Absolute path to this package (`packages/intake`). */
export function packageRoot() {
  return path.resolve(__dirname, '..');
}

/** Target checkout. Same resolution as dispatch (`FEDOR_REPO_ROOT`, else git root of cwd). */
export function repoRoot() {
  return dispatchRepoRoot();
}

/** Basename of the main checkout (not a linked worktree folder name). */
export function appName(root = repoRoot()) {
  return path.basename(mainCheckoutFromCwd(root));
}

/** Same worktree home as dispatch, so intake and dispatch share one app directory. */
export function worktreesBase(root = repoRoot()) {
  return dispatchWorktreesBase(root);
}

/** @param {string} [root] */
export function serviceName(root = repoRoot()) {
  return serviceLabel(root, 'intake', getFedorConfig(root).intake.serviceName);
}

/**
 * Intake state directory. Override with INTAKE_STATE_DIR for portability.
 *
 * @param {string} [root]
 */
export function intakeHome(root = repoRoot()) {
  if (process.env.INTAKE_STATE_DIR) {
    return path.resolve(process.env.INTAKE_STATE_DIR);
  }
  return path.join(worktreesBase(root), '.intake');
}

export function statePath(root = repoRoot()) {
  return path.join(intakeHome(root), 'state.json');
}

export function lockPath(root = repoRoot()) {
  return path.join(intakeHome(root), 'lock.json');
}

export function heartbeatPath(root = repoRoot()) {
  return path.join(intakeHome(root), 'heartbeat.json');
}

export function daemonLogPath(root = repoRoot()) {
  return path.join(intakeHome(root), 'daemon.log');
}

export function tickIntervalMs() {
  const n = Number.parseInt(process.env.INTAKE_INTERVAL_MS ?? '300000', 10);
  return Number.isFinite(n) && n >= 30_000 ? n : 300_000;
}

export function maxOpenIntakeIssues() {
  const n = Number.parseInt(process.env.INTAKE_MAX_OPEN ?? '3', 10);
  return Number.isFinite(n) && n > 0 ? n : 3;
}

export function sentryEventThreshold() {
  const n = Number.parseInt(process.env.INTAKE_SENTRY_MIN_EVENTS ?? '3', 10);
  return Number.isFinite(n) && n > 0 ? n : 3;
}

export function autoDeployEnabled() {
  const value = process.env.INTAKE_AUTO_DEPLOY ?? '';
  return value === '1' || value.toLowerCase() === 'true' || value.toLowerCase() === 'yes';
}

/**
 * Fill empty environment variables from the checkout `.env`.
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
  return dispatchMainCheckout(cwd);
}

export function ensureDir(dir) {
  fs.mkdirSync(dir, { recursive: true });
}

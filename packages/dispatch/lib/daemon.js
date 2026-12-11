import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { ensureDispatchLabels } from './gh.js';
import { observeAfterTick } from './heal.js';
import { LockBusyError, pidAlive } from './lock.js';
import {
  daemonLogPath,
  ensureDir,
  heartbeatPath,
  improveHourLocal,
  improveLogPath,
  loadProjectEnv,
  packageRoot,
  serviceName,
  tickIntervalMs,
} from './paths.js';
import { maybeBackfillParkClass } from './series-dependency.js';
import { tick } from './tick.js';

const TEMPLATE = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../launchd/com.fedor.dispatch.plist',
);
const IMPROVE_TEMPLATE = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../launchd/com.fedor.dispatch-improve.plist',
);

/** @param {string} [root] */
function labelFor(root) {
  return serviceName(root);
}

/** @param {string} [root] */
function improveLabelFor(root) {
  return `${serviceName(root)}-improve`;
}

/** @param {string} [root] */
function plistPath(root) {
  return path.join(os.homedir(), 'Library', 'LaunchAgents', `${labelFor(root)}.plist`);
}

/** @param {string} [root] */
function improvePlistPath(root) {
  return path.join(os.homedir(), 'Library', 'LaunchAgents', `${improveLabelFor(root)}.plist`);
}

function cliPath() {
  return path.join(packageRoot(), 'cli.js');
}

function domain() {
  return `gui/${process.getuid()}`;
}

/**
 * @param {string} label
 * @param {string} dest
 */
function bootstrapLaunchAgent(label, dest) {
  try {
    execFileSync('launchctl', ['bootout', `${domain()}/${label}`], { stdio: 'ignore' });
  } catch {
    // not loaded yet
  }
  try {
    execFileSync('launchctl', ['bootstrap', domain(), dest], { stdio: 'inherit' });
  } catch (err) {
    // Already loaded / transient I/O — kickstart to pick up a rewritten plist.
    try {
      execFileSync('launchctl', ['kickstart', '-k', `${domain()}/${label}`], { stdio: 'ignore' });
    } catch {
      throw err;
    }
  }
  try {
    execFileSync('launchctl', ['enable', `${domain()}/${label}`], { stdio: 'ignore' });
  } catch {
    // enable is optional on older launchd
  }
}

/**
 * @param {string} label
 * @param {string} dest
 */
function removeLaunchAgent(label, dest) {
  try {
    execFileSync('launchctl', ['bootout', `${domain()}/${label}`], { stdio: 'ignore' });
  } catch {
    // already gone
  }
  if (fs.existsSync(dest)) {
    fs.unlinkSync(dest);
  }
}

/**
 * @param {string} root
 * @param {Record<string, any>} extra
 */
export function writeHeartbeat(root, extra = {}) {
  const file = heartbeatPath(root);
  ensureDir(path.dirname(file));
  fs.writeFileSync(file, `${JSON.stringify({ pid: process.pid, ...extra }, null, 2)}\n`);
}

/**
 * @param {number} ms
 * @param {() => boolean} shouldStop
 */
function sleepInterruptible(ms, shouldStop) {
  const step = 500;
  const deadline = Date.now() + ms;
  return /** @type {Promise<void>} */ (
    new Promise((resolve) => {
      const timer = setInterval(() => {
        if (shouldStop() || Date.now() >= deadline) {
          clearInterval(timer);
          resolve();
        }
      }, step);
    })
  );
}

/**
 * Loop until SIGTERM. launchd restarts the process if it exits.
 *
 * @param {string} root
 */
export async function runDaemon(root) {
  loadProjectEnv(root);
  ensureDispatchLabels(root);
  let stop = false;
  const requestStop = () => {
    stop = true;
  };
  process.on('SIGTERM', requestStop);
  process.on('SIGINT', requestStop);
  writeHeartbeat(root, { startedAt: new Date().toISOString(), lastTickAt: null });

  while (!stop) {
    const started = Date.now();
    /** @type {'ok'|'error'|'lock_skip'|'rate_limited'} */
    let tickResult = 'ok';
    /** @type {Record<string, any>} */
    let summary = {};
    try {
      summary = await tick(root, { waitMs: 0 });
      if (summary.rateLimited) {
        tickResult = 'rate_limited';
      }
      console.log(JSON.stringify({ at: new Date().toISOString(), ...summary }));
    } catch (err) {
      if (err instanceof LockBusyError) {
        tickResult = 'lock_skip';
        summary = { skipped: 'lock' };
        console.log(JSON.stringify({ at: new Date().toISOString(), skipped: 'lock' }));
      } else {
        tickResult = 'error';
        summary = { errors: [{ step: 'tick', error: err?.message || String(err) }] };
        console.error(err?.message || err);
      }
    }
    const durationMs = Date.now() - started;
    writeHeartbeat(root, {
      lastTickAt: new Date().toISOString(),
      lastDurationMs: durationMs,
    });
    try {
      observeAfterTick(root, {
        tickResult,
        summary,
        durationMs,
        claimable: summary.claimable,
      });
    } catch (err) {
      console.error(`dispatch metrics/heal: ${err?.message || err}`);
    }
    try {
      maybeBackfillParkClass(root);
    } catch (err) {
      console.error(`dispatch backfill-park-class: ${err?.message || err}`);
    }
    if (!stop) {
      await sleepInterruptible(tickIntervalMs(), () => stop);
    }
  }
}

/**
 * @param {string} root
 */
export function installDaemon(root) {
  const template = fs.readFileSync(TEMPLATE, 'utf8');
  const rendered = template
    .replaceAll('__LABEL__', labelFor(root))
    .replaceAll('__NODE__', process.execPath)
    .replaceAll('__CLI__', cliPath())
    .replaceAll('__ROOT__', root)
    .replaceAll('__LOG__', daemonLogPath(root));
  const dest = plistPath(root);
  ensureDir(path.dirname(dest));
  ensureDir(path.dirname(daemonLogPath(root)));
  fs.writeFileSync(dest, rendered);
  /** @type {string|null} */
  let daemonError = null;
  try {
    bootstrapLaunchAgent(labelFor(root), dest);
  } catch (err) {
    daemonError = err?.message || String(err);
  }

  const improveDest = installImproveDaemon(root);
  return { daemon: dest, improve: improveDest, daemonError };
}

/**
 * Daily self-improve agent (StartCalendarInterval).
 * @param {string} root
 */
export function installImproveDaemon(root) {
  const template = fs.readFileSync(IMPROVE_TEMPLATE, 'utf8');
  const log = improveLogPath(root);
  const rendered = template
    .replaceAll('__LABEL__', improveLabelFor(root))
    .replaceAll('__NODE__', process.execPath)
    .replaceAll('__CLI__', cliPath())
    .replaceAll('__ROOT__', root)
    .replaceAll('__LOG__', log)
    .replaceAll('__HOUR__', String(improveHourLocal()));
  const dest = improvePlistPath(root);
  ensureDir(path.dirname(dest));
  ensureDir(path.dirname(log));
  fs.writeFileSync(dest, rendered);
  bootstrapLaunchAgent(improveLabelFor(root), dest);
  return dest;
}

/** @param {string} [root] */
export function uninstallDaemon(root) {
  removeLaunchAgent(labelFor(root), plistPath(root));
  removeLaunchAgent(improveLabelFor(root), improvePlistPath(root));
  return { daemon: plistPath(root), improve: improvePlistPath(root) };
}

/**
 * @param {string} root
 */
export function daemonState(root) {
  let heartbeat = null;
  const file = heartbeatPath(root);
  if (fs.existsSync(file)) {
    try {
      heartbeat = JSON.parse(fs.readFileSync(file, 'utf8'));
    } catch {
      heartbeat = null;
    }
  }
  return {
    label: labelFor(root),
    plist: plistPath(root),
    installed: fs.existsSync(plistPath(root)),
    log: daemonLogPath(root),
    heartbeat,
    running: Boolean(heartbeat?.pid && pidAlive(heartbeat.pid)),
    improve: {
      label: improveLabelFor(root),
      plist: improvePlistPath(root),
      installed: fs.existsSync(improvePlistPath(root)),
      log: improveLogPath(root),
      hourLocal: improveHourLocal(),
    },
  };
}

/**
 * @param {string} root
 * @param {number} [lines]
 */
export function readDaemonLog(root, lines = 80) {
  const file = daemonLogPath(root);
  if (!fs.existsSync(file)) {
    return `(no log at ${file})`;
  }
  const text = fs.readFileSync(file, 'utf8').split('\n');
  return text.slice(-lines).join('\n');
}

import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { registerFleetEntry, unregisterFleetEntry } from './fleet.js';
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
  improveServiceName,
  serviceName,
  tickIntervalMs,
} from './paths.js';
import { maybeBackfillParkClass } from './series-dependency.js';
import {
  cliJsPath,
  renderLaunchdDaemon,
  renderLaunchdImprove,
  renderSystemdDaemon,
  renderSystemdImprove,
  renderSystemdImproveTimer,
  serviceEnvironment,
  unitPaths,
} from './service-unit.js';
import { tick } from './tick.js';

/** @param {string} [root] */
function labelFor(root) {
  return serviceName(root);
}

/** @param {string} [root] */
function improveLabelFor(root) {
  return improveServiceName(root);
}

function cliPath() {
  return cliJsPath();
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
 * Foreground runs (no unit file) register in ~/.fedor/dispatchers.json so
 * `fleet` can see them without a service manager.
 *
 * @param {string} root
 */
export async function runDaemon(root) {
  loadProjectEnv(root);
  ensureDispatchLabels(root);
  const foreground = !fs.existsSync(unitPaths(root).daemon);
  if (foreground) {
    registerFleetEntry({
      root,
      label: labelFor(root),
      configDir: process.env.FEDOR_CONFIG_DIR || null,
      mode: 'foreground',
    });
  }
  let stop = false;
  const requestStop = () => {
    stop = true;
  };
  process.on('SIGTERM', requestStop);
  process.on('SIGINT', requestStop);
  writeHeartbeat(root, { startedAt: new Date().toISOString(), lastTickAt: null });

  try {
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
  } finally {
    if (foreground) {
      try {
        unregisterFleetEntry(root);
      } catch {
        // catalog cleanup is best-effort
      }
    }
  }
}

/**
 * @param {string} root
 */
function unitSpec(root, log) {
  return {
    label: labelFor(root),
    root,
    log,
    nodePath: process.execPath,
    cliPath: cliPath(),
    env: serviceEnvironment(root),
    hour: improveHourLocal(),
  };
}

/**
 * @param {string} root
 */
function installLaunchd(root) {
  const units = unitPaths(root);
  const rendered = renderLaunchdDaemon(unitSpec(root, daemonLogPath(root)));
  ensureDir(units.directory);
  ensureDir(path.dirname(daemonLogPath(root)));
  fs.writeFileSync(units.daemon, rendered);
  /** @type {string|null} */
  let daemonError = null;
  try {
    bootstrapLaunchAgent(labelFor(root), units.daemon);
  } catch (err) {
    daemonError = err?.message || String(err);
  }
  /** @type {string} */
  let improve = units.improve;
  try {
    improve = installImproveDaemon(root);
  } catch (err) {
    daemonError = daemonError || err?.message || String(err);
  }
  return { daemon: units.daemon, improve, timer: null, kind: 'launchd', daemonError };
}

/**
 * @param {string} root
 */
function installSystemd(root) {
  const units = unitPaths(root);
  ensureDir(units.directory);
  ensureDir(path.dirname(daemonLogPath(root)));
  ensureDir(path.dirname(improveLogPath(root)));
  fs.writeFileSync(units.daemon, renderSystemdDaemon(unitSpec(root, daemonLogPath(root))));
  fs.writeFileSync(
    units.improve,
    renderSystemdImprove({
      ...unitSpec(root, improveLogPath(root)),
      label: improveLabelFor(root),
    }),
  );
  if (!units.timer) {
    throw new Error('systemd improve timer path is missing');
  }
  fs.writeFileSync(
    units.timer,
    renderSystemdImproveTimer({ label: improveLabelFor(root), hour: improveHourLocal() }),
  );
  /** @type {string|null} */
  let daemonError = null;
  try {
    execFileSync('systemctl', ['--user', 'daemon-reload'], { stdio: 'inherit' });
    execFileSync('systemctl', ['--user', 'enable', '--now', path.basename(units.daemon)], {
      stdio: 'inherit',
    });
    execFileSync('systemctl', ['--user', 'enable', '--now', path.basename(units.timer)], {
      stdio: 'inherit',
    });
  } catch (err) {
    daemonError = err?.message || String(err);
  }
  return {
    daemon: units.daemon,
    improve: units.improve,
    timer: units.timer,
    kind: 'systemd',
    daemonError,
  };
}

/**
 * @param {string} root
 */
export function installDaemon(root) {
  const result =
    process.platform === 'linux' ? installSystemd(root) : installLaunchd(root);
  registerFleetEntry({
    root,
    label: labelFor(root),
    configDir: process.env.FEDOR_CONFIG_DIR || null,
    mode: 'installed',
  });
  return result;
}

/**
 * Daily self-improve agent. On Linux the timer unit is written by installDaemon.
 * @param {string} root
 */
export function installImproveDaemon(root) {
  if (process.platform === 'linux') {
    return unitPaths(root).improve;
  }
  const units = unitPaths(root);
  const log = improveLogPath(root);
  ensureDir(units.directory);
  ensureDir(path.dirname(log));
  fs.writeFileSync(
    units.improve,
    renderLaunchdImprove({
      ...unitSpec(root, log),
      label: improveLabelFor(root),
    }),
  );
  bootstrapLaunchAgent(improveLabelFor(root), units.improve);
  return units.improve;
}

/**
 * @param {string} label
 */
function stopSystemdUnit(label) {
  try {
    execFileSync('systemctl', ['--user', 'disable', '--now', label], { stdio: 'ignore' });
  } catch {
    // not loaded, or systemd --user is unavailable
  }
}

/** @param {string} [root] */
export function uninstallDaemon(root) {
  const units = unitPaths(root);
  if (units.kind === 'systemd') {
    stopSystemdUnit(path.basename(units.timer));
    stopSystemdUnit(path.basename(units.daemon));
    stopSystemdUnit(path.basename(units.improve));
  } else {
    removeLaunchAgent(labelFor(root), units.daemon);
    removeLaunchAgent(improveLabelFor(root), units.improve);
  }
  for (const file of [units.daemon, units.improve, units.timer]) {
    if (file && fs.existsSync(file)) {
      fs.unlinkSync(file);
    }
  }
  try {
    unregisterFleetEntry(root);
  } catch {
    // catalog cleanup is best-effort
  }
  return { daemon: units.daemon, improve: units.improve, timer: units.timer, kind: units.kind };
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
  const units = unitPaths(root);
  return {
    kind: units.kind,
    label: labelFor(root),
    unit: units.daemon,
    plist: units.daemon,
    installed: fs.existsSync(units.daemon),
    target: root,
    configDir: process.env.FEDOR_CONFIG_DIR || null,
    log: daemonLogPath(root),
    heartbeat,
    running: Boolean(heartbeat?.pid && pidAlive(heartbeat.pid)),
    improve: {
      label: improveLabelFor(root),
      unit: units.improve,
      plist: units.improve,
      timer: units.timer,
      installed: fs.existsSync(units.improve),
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

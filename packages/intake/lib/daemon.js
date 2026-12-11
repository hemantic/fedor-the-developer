import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { ensureIntakeLabels } from './gh.js';
import { LockBusyError, pidAlive } from '../../dispatch/lib/lock.js';
import { launchdEnvironmentXml, serviceEnvironment } from '../../dispatch/lib/service-unit.js';
import {
  daemonLogPath,
  ensureDir,
  heartbeatPath,
  loadProjectEnv,
  packageRoot,
  serviceName,
  tickIntervalMs,
} from './paths.js';
import { tick } from './tick.js';

const TEMPLATE = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../launchd/com.fedor.intake.plist',
);

/** @param {string} [root] */
function labelFor(root) {
  return serviceName(root);
}

/** @param {string} [root] */
function plistPath(root) {
  return path.join(os.homedir(), 'Library', 'LaunchAgents', `${labelFor(root)}.plist`);
}

function cliPath() {
  return path.join(packageRoot(), 'cli.js');
}

function domain() {
  return `gui/${process.getuid()}`;
}

/**
 * @param {string} root
 * @param {object} extra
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
  return new Promise((resolve) => {
    const timer = setInterval(() => {
      if (shouldStop() || Date.now() >= deadline) {
        clearInterval(timer);
        resolve();
      }
    }, step);
  });
}

/**
 * @param {string} root
 */
export async function runDaemon(root) {
  loadProjectEnv(root);
  ensureIntakeLabels(root);
  let stop = false;
  const requestStop = () => {
    stop = true;
  };
  process.on('SIGTERM', requestStop);
  process.on('SIGINT', requestStop);
  writeHeartbeat(root, { startedAt: new Date().toISOString(), lastTickAt: null });

  while (!stop) {
    const started = Date.now();
    try {
      const summary = await tick(root, { waitMs: 0 });
      console.log(JSON.stringify({ at: new Date().toISOString(), ...summary }));
    } catch (err) {
      if (err instanceof LockBusyError) {
        console.log(JSON.stringify({ at: new Date().toISOString(), skipped: 'lock' }));
      } else {
        console.error(err?.message || err);
      }
    }
    writeHeartbeat(root, {
      lastTickAt: new Date().toISOString(),
      lastDurationMs: Date.now() - started,
    });
    if (!stop) {
      await sleepInterruptible(tickIntervalMs(), () => stop);
    }
  }
}

/**
 * @param {string} value
 */
function xmlEscape(value) {
  return String(value).replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
}

/**
 * LaunchAgent plist `daemon install` writes. Includes `FEDOR_CONFIG_DIR` when
 * the installer was started with a profile, same as the dispatch unit.
 *
 * @param {string} root
 */
export function renderInstallPlist(root) {
  const template = fs.readFileSync(TEMPLATE, 'utf8');
  return template
    .replaceAll('__LABEL__', xmlEscape(labelFor(root)))
    .replaceAll('__NODE__', xmlEscape(process.execPath))
    .replaceAll('__CLI__', xmlEscape(cliPath()))
    .replaceAll('__ROOT__', xmlEscape(root))
    .replaceAll('__LOG__', xmlEscape(daemonLogPath(root)))
    .replaceAll('__ENV__', launchdEnvironmentXml(serviceEnvironment(root)));
}

/**
 * @param {string} root
 */
export function installDaemon(root) {
  const rendered = renderInstallPlist(root);
  const dest = plistPath(root);
  ensureDir(path.dirname(dest));
  ensureDir(path.dirname(daemonLogPath(root)));
  fs.writeFileSync(dest, rendered);
  try {
    execFileSync('launchctl', ['bootout', `${domain()}/${labelFor(root)}`], { stdio: 'ignore' });
  } catch {
    // not loaded yet
  }
  execFileSync('launchctl', ['bootstrap', domain(), dest], { stdio: 'inherit' });
  try {
    execFileSync('launchctl', ['enable', `${domain()}/${labelFor(root)}`], { stdio: 'ignore' });
  } catch {
    // enable is optional on older launchd
  }
  return dest;
}

/** @param {string} [root] */
export function uninstallDaemon(root) {
  try {
    execFileSync('launchctl', ['bootout', `${domain()}/${labelFor(root)}`], { stdio: 'ignore' });
  } catch {
    // already gone
  }
  const dest = plistPath(root);
  if (fs.existsSync(dest)) {
    fs.unlinkSync(dest);
  }
  return dest;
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

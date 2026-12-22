import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { improveServiceName, packageRoot, serviceName } from './paths.js';

const here = path.dirname(fileURLToPath(import.meta.url));

export function cliJsPath() {
  return path.join(packageRoot(), 'cli.js');
}

/**
 * Environment the service manager must keep. launchd and systemd do not
 * inherit the shell that ran `daemon install`.
 *
 * @param {string} root Target checkout.
 */
export function serviceEnvironment(root) {
  const nodeBin = path.dirname(process.execPath);
  const pathValue = [
    nodeBin,
    path.join(os.homedir(), '.local', 'bin'),
    '/opt/homebrew/bin',
    '/usr/local/bin',
    '/usr/bin',
    '/bin',
    '/usr/sbin',
    '/sbin',
  ]
    .filter((part, index, all) => part && all.indexOf(part) === index)
    .join(path.delimiter);
  /** @type {Record<string, string>} */
  const env = {
    FEDOR_REPO_ROOT: path.resolve(root),
    PATH: pathValue,
  };
  if (process.env.FEDOR_CONFIG_DIR) {
    env.FEDOR_CONFIG_DIR = path.resolve(process.env.FEDOR_CONFIG_DIR);
  }
  return env;
}

/**
 * @param {string} value
 */
function xmlEscape(value) {
  return String(value).replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
}

/**
 * @param {string} value
 */
function systemdQuote(value) {
  return `"${String(value).replaceAll('\\', '\\\\').replaceAll('"', '\\"')}"`;
}

/**
 * @param {string} template
 * @param {Record<string, string>} vars
 */
function fill(template, vars) {
  let out = template;
  for (const [key, value] of Object.entries(vars)) {
    out = out.replaceAll(key, value);
  }
  return out;
}

/**
 * @param {Record<string, string>} env
 */
export function launchdEnvironmentXml(env) {
  return Object.entries(env)
    .map(
      ([key, value]) =>
        `\t\t<key>${xmlEscape(key)}</key>\n\t\t<string>${xmlEscape(value)}</string>`,
    )
    .join('\n');
}

/**
 * @param {{ label: string, root: string, log: string, nodePath: string, cliPath: string, env: Record<string, string> }} spec
 */
export function renderLaunchdDaemon(spec) {
  const template = fs.readFileSync(path.join(here, '../launchd/com.fedor.dispatch.plist'), 'utf8');
  return fill(template, {
    __LABEL__: xmlEscape(spec.label),
    __NODE__: xmlEscape(spec.nodePath),
    __CLI__: xmlEscape(spec.cliPath),
    __ROOT__: xmlEscape(spec.root),
    __LOG__: xmlEscape(spec.log),
    __ENV__: launchdEnvironmentXml(spec.env),
  });
}

/**
 * @param {{ label: string, root: string, log: string, nodePath: string, cliPath: string, env: Record<string, string>, hour: number }} spec
 */
export function renderLaunchdImprove(spec) {
  const template = fs.readFileSync(
    path.join(here, '../launchd/com.fedor.dispatch-improve.plist'),
    'utf8',
  );
  return fill(template, {
    __LABEL__: xmlEscape(spec.label),
    __NODE__: xmlEscape(spec.nodePath),
    __CLI__: xmlEscape(spec.cliPath),
    __ROOT__: xmlEscape(spec.root),
    __LOG__: xmlEscape(spec.log),
    __HOUR__: String(spec.hour),
    __ENV__: launchdEnvironmentXml(spec.env),
  });
}

/**
 * @param {Record<string, string>} env
 */
function systemdEnvLines(env) {
  return Object.entries(env)
    .map(([key, value]) => `Environment=${key}=${systemdQuote(value)}`)
    .join('\n');
}

/**
 * @param {{ label: string, root: string, log: string, nodePath: string, cliPath: string, env: Record<string, string>, args: string }} spec
 */
function renderSystemdService(spec) {
  return [
    '[Unit]',
    `Description=${spec.label}`,
    '',
    '[Service]',
    'Type=simple',
    `WorkingDirectory=${systemdQuote(spec.root)}`,
    systemdEnvLines(spec.env),
    `ExecStart=${systemdQuote(spec.nodePath)} ${systemdQuote(spec.cliPath)} ${spec.args}`,
    'Restart=on-failure',
    'RestartSec=3',
    `StandardOutput=append:${spec.log}`,
    `StandardError=append:${spec.log}`,
    '',
    '[Install]',
    'WantedBy=default.target',
    '',
  ].join('\n');
}

/**
 * @param {{ label: string, root: string, log: string, nodePath: string, cliPath: string, env: Record<string, string> }} spec
 */
export function renderSystemdDaemon(spec) {
  return renderSystemdService({ ...spec, args: 'daemon run' });
}

/**
 * @param {{ label: string, root: string, log: string, nodePath: string, cliPath: string, env: Record<string, string> }} spec
 */
export function renderSystemdImprove(spec) {
  return [
    '[Unit]',
    `Description=${spec.label}`,
    '',
    '[Service]',
    'Type=oneshot',
    `WorkingDirectory=${systemdQuote(spec.root)}`,
    systemdEnvLines(spec.env),
    `ExecStart=${systemdQuote(spec.nodePath)} ${systemdQuote(spec.cliPath)} improve run`,
    `StandardOutput=append:${spec.log}`,
    `StandardError=append:${spec.log}`,
    '',
  ].join('\n');
}

/**
 * @param {{ label: string, hour: number }} spec
 */
export function renderSystemdImproveTimer(spec) {
  const hour = String(spec.hour).padStart(2, '0');
  return [
    '[Unit]',
    `Description=${spec.label}`,
    '',
    '[Timer]',
    `OnCalendar=*-*-* ${hour}:00:00`,
    'Persistent=true',
    '',
    '[Install]',
    'WantedBy=timers.target',
    '',
  ].join('\n');
}

/**
 * Where `daemon install` writes the service for this machine.
 *
 * @param {string} root
 */
export function unitPaths(root) {
  const label = serviceName(root);
  const improveLabel = improveServiceName(root);
  if (process.platform === 'linux') {
    const directory = path.join(os.homedir(), '.config', 'systemd', 'user');
    return {
      kind: 'systemd',
      label,
      improveLabel,
      directory,
      daemon: path.join(directory, `${label}.service`),
      improve: path.join(directory, `${improveLabel}.service`),
      timer: path.join(directory, `${improveLabel}.timer`),
    };
  }
  const directory = path.join(os.homedir(), 'Library', 'LaunchAgents');
  return {
    kind: 'launchd',
    label,
    improveLabel,
    directory,
    daemon: path.join(directory, `${label}.plist`),
    improve: path.join(directory, `${improveLabel}.plist`),
    timer: null,
  };
}

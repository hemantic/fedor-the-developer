import { clearConfigCache } from '@fedor/core';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { queuedItems } from './land.js';
import { dispatchHome } from './paths.js';
import { buildStatus, formatStatus } from './status.js';

/**
 * Machine-wide catalog of known dispatchers. Always under ~/.fedor so it is
 * shared even when a project stores state in ~/.cursor/worktrees.
 *
 * @param {string} [home]
 */
export function fleetCatalogPath(home = os.homedir()) {
  return path.join(home, '.fedor', 'dispatchers.json');
}

/**
 * @typedef {object} FleetCatalogEntry
 * @property {string} root Absolute checkout path.
 * @property {string} label Service label (com.<app>.dispatch).
 * @property {string|null} [configDir]
 * @property {'installed'|'foreground'} [mode]
 * @property {string} [updatedAt]
 */

/**
 * @typedef {object} FleetUnit
 * @property {string} root
 * @property {string} label
 * @property {string|null} [configDir]
 * @property {string} unitPath
 * @property {'launchd'|'systemd'} kind
 */

/**
 * @param {string} [catalogPath]
 * @returns {FleetCatalogEntry[]}
 */
export function loadFleetCatalog(catalogPath = fleetCatalogPath()) {
  if (!fs.existsSync(catalogPath)) {
    return [];
  }
  try {
    const raw = JSON.parse(fs.readFileSync(catalogPath, 'utf8'));
    const entries = Array.isArray(raw?.dispatchers)
      ? raw.dispatchers
      : Array.isArray(raw)
        ? raw
        : [];
    return entries
      .filter((entry) => entry && typeof entry.root === 'string' && entry.root)
      .map((entry) => ({
        root: path.resolve(entry.root),
        label: String(entry.label || ''),
        configDir: entry.configDir ? path.resolve(entry.configDir) : null,
        mode: entry.mode === 'foreground' ? 'foreground' : 'installed',
        updatedAt: entry.updatedAt || null,
      }));
  } catch {
    return [];
  }
}

/**
 * @param {string} catalogPath
 * @param {FleetCatalogEntry[]} entries
 */
function saveFleetCatalog(catalogPath, entries) {
  const dir = path.dirname(catalogPath);
  fs.mkdirSync(dir, { recursive: true });
  const payload = {
    dispatchers: entries.map((entry) => ({
      root: path.resolve(entry.root),
      label: String(entry.label || ''),
      configDir: entry.configDir ? path.resolve(entry.configDir) : null,
      mode: entry.mode === 'foreground' ? 'foreground' : 'installed',
      updatedAt: entry.updatedAt || new Date().toISOString(),
    })),
  };
  fs.writeFileSync(catalogPath, `${JSON.stringify(payload, null, 2)}\n`);
}

/**
 * Upsert a dispatcher into the machine catalog.
 *
 * @param {{ root: string, label: string, configDir?: string|null, mode?: 'installed'|'foreground' }} entry
 * @param {string} [catalogPath]
 */
export function registerFleetEntry(entry, catalogPath = fleetCatalogPath()) {
  const root = path.resolve(entry.root);
  const entries = loadFleetCatalog(catalogPath).filter((row) => row.root !== root);
  entries.push({
    root,
    label: String(entry.label || ''),
    configDir: entry.configDir ? path.resolve(entry.configDir) : null,
    mode: entry.mode === 'foreground' ? 'foreground' : 'installed',
    updatedAt: new Date().toISOString(),
  });
  entries.sort((a, b) => a.root.localeCompare(b.root));
  saveFleetCatalog(catalogPath, entries);
}

/**
 * Remove a dispatcher from the machine catalog.
 *
 * @param {string} root
 * @param {string} [catalogPath]
 */
export function unregisterFleetEntry(root, catalogPath = fleetCatalogPath()) {
  const resolved = path.resolve(root);
  const entries = loadFleetCatalog(catalogPath).filter((row) => row.root !== resolved);
  saveFleetCatalog(catalogPath, entries);
}

/**
 * Parse a launchd plist written by daemon install.
 *
 * @param {string} text
 * @param {string} [unitPath]
 * @returns {FleetUnit|null}
 */
export function parseLaunchdUnit(text, unitPath = '') {
  const label = matchPlistString(text, 'Label');
  if (!isDispatchDaemonLabel(label)) {
    return null;
  }
  const env = parsePlistEnvironment(text);
  const root = env.FEDOR_REPO_ROOT || matchPlistString(text, 'WorkingDirectory') || null;
  if (!root) {
    return null;
  }
  return {
    root: path.resolve(root),
    label,
    configDir: env.FEDOR_CONFIG_DIR ? path.resolve(env.FEDOR_CONFIG_DIR) : null,
    unitPath,
    kind: 'launchd',
  };
}

/**
 * Parse a systemd user unit written by daemon install.
 *
 * @param {string} text
 * @param {string} [unitPath]
 * @returns {FleetUnit|null}
 */
export function parseSystemdUnit(text, unitPath = '') {
  const base = path.basename(unitPath || '', '.service');
  const description = matchSystemdValue(text, 'Description') || base;
  const label = isDispatchDaemonLabel(base)
    ? base
    : isDispatchDaemonLabel(description)
      ? description
      : null;
  if (!label) {
    return null;
  }
  const env = parseSystemdEnvironment(text);
  const root = env.FEDOR_REPO_ROOT || matchSystemdValue(text, 'WorkingDirectory') || null;
  if (!root) {
    return null;
  }
  return {
    root: path.resolve(unquoteSystemd(root)),
    label,
    configDir: env.FEDOR_CONFIG_DIR ? path.resolve(unquoteSystemd(env.FEDOR_CONFIG_DIR)) : null,
    unitPath,
    kind: 'systemd',
  };
}

/**
 * @param {string|null|undefined} label
 */
export function isDispatchDaemonLabel(label) {
  if (!label || typeof label !== 'string') {
    return false;
  }
  if (label.endsWith('.dispatch-improve')) {
    return false;
  }
  return label.endsWith('.dispatch');
}

/**
 * @param {string} text
 * @param {string} key
 * @returns {string|null}
 */
function matchPlistString(text, key) {
  const re = new RegExp(`<key>${escapeRegExp(key)}</key>\\s*<string>([^<]*)</string>`, 'i');
  const match = text.match(re);
  return match ? decodeXml(match[1].trim()) : null;
}

/**
 * @param {string} text
 * @returns {Record<string, string>}
 */
function parsePlistEnvironment(text) {
  /** @type {Record<string, string>} */
  const env = {};
  const block = text.match(/<key>EnvironmentVariables<\/key>\s*<dict>([\s\S]*?)<\/dict>/i);
  if (!block) {
    return env;
  }
  const pairRe = /<key>([^<]+)<\/key>\s*<string>([^<]*)<\/string>/gi;
  let match = pairRe.exec(block[1]);
  while (match) {
    env[decodeXml(match[1].trim())] = decodeXml(match[2].trim());
    match = pairRe.exec(block[1]);
  }
  return env;
}

/**
 * @param {string} text
 * @param {string} key
 * @returns {string|null}
 */
function matchSystemdValue(text, key) {
  const re = new RegExp(`^${escapeRegExp(key)}=(.*)$`, 'im');
  const match = text.match(re);
  return match ? match[1].trim() : null;
}

/**
 * @param {string} text
 * @returns {Record<string, string>}
 */
function parseSystemdEnvironment(text) {
  /** @type {Record<string, string>} */
  const env = {};
  for (const line of text.split('\n')) {
    const match = line.match(/^Environment=([A-Za-z_][A-Za-z0-9_]*)=(.*)$/);
    if (!match) {
      continue;
    }
    env[match[1]] = unquoteSystemd(match[2].trim());
  }
  return env;
}

/**
 * @param {string} value
 */
function unquoteSystemd(value) {
  if (
    (value.startsWith('"') && value.endsWith('"')) ||
    (value.startsWith("'") && value.endsWith("'"))
  ) {
    return value.slice(1, -1).replaceAll('\\"', '"').replaceAll('\\\\', '\\');
  }
  return value;
}

/**
 * @param {string} value
 */
function decodeXml(value) {
  return value
    .replaceAll('&lt;', '<')
    .replaceAll('&gt;', '>')
    .replaceAll('&amp;', '&')
    .replaceAll('&quot;', '"')
    .replaceAll('&apos;', "'");
}

/**
 * @param {string} value
 */
function escapeRegExp(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/**
 * Scan launchd / systemd unit directories for installed dispatch daemons.
 *
 * @param {{ home?: string, platform?: NodeJS.Platform }} [opts]
 * @returns {FleetUnit[]}
 */
export function discoverFleetUnits(opts = {}) {
  const home = opts.home ?? os.homedir();
  const platform = opts.platform ?? process.platform;
  /** @type {FleetUnit[]} */
  const units = [];
  if (platform === 'linux') {
    const directory = path.join(home, '.config', 'systemd', 'user');
    if (!fs.existsSync(directory)) {
      return units;
    }
    for (const name of fs.readdirSync(directory)) {
      if (!name.endsWith('.service') || !isDispatchDaemonLabel(name.replace(/\.service$/, ''))) {
        continue;
      }
      const unitPath = path.join(directory, name);
      try {
        const parsed = parseSystemdUnit(fs.readFileSync(unitPath, 'utf8'), unitPath);
        if (parsed) {
          units.push(parsed);
        }
      } catch {
        // skip unreadable units
      }
    }
    return units;
  }
  const directory = path.join(home, 'Library', 'LaunchAgents');
  if (!fs.existsSync(directory)) {
    return units;
  }
  for (const name of fs.readdirSync(directory)) {
    if (!name.endsWith('.plist')) {
      continue;
    }
    const unitPath = path.join(directory, name);
    try {
      const parsed = parseLaunchdUnit(fs.readFileSync(unitPath, 'utf8'), unitPath);
      if (parsed) {
        units.push(parsed);
      }
    } catch {
      // skip unreadable units
    }
  }
  return units;
}

/**
 * @typedef {object} FleetMember
 * @property {string} root
 * @property {string} label
 * @property {string|null} configDir
 * @property {boolean} unitInstalled
 * @property {boolean} cataloged
 * @property {'installed'|'foreground'|null} catalogMode
 * @property {string|null} unitPath
 * @property {'launchd'|'systemd'|null} unitKind
 * @property {string[]} conflicts
 */

/**
 * Merge unit discovery with the machine catalog. Key is absolute checkout path.
 *
 * @param {{ home?: string, platform?: NodeJS.Platform, catalogPath?: string, units?: FleetUnit[], catalog?: FleetCatalogEntry[] }} [opts]
 * @returns {FleetMember[]}
 */
export function listFleetMembers(opts = {}) {
  const units = opts.units ?? discoverFleetUnits(opts);
  const catalog = opts.catalog ?? loadFleetCatalog(opts.catalogPath ?? fleetCatalogPath(opts.home));
  /** @type {Map<string, FleetMember>} */
  const byRoot = new Map();

  for (const unit of units) {
    const root = path.resolve(unit.root);
    byRoot.set(root, {
      root,
      label: unit.label,
      configDir: unit.configDir || null,
      unitInstalled: true,
      cataloged: false,
      catalogMode: null,
      unitPath: unit.unitPath,
      unitKind: unit.kind,
      conflicts: [],
    });
  }

  for (const entry of catalog) {
    const root = path.resolve(entry.root);
    const existing = byRoot.get(root);
    if (existing) {
      existing.cataloged = true;
      existing.catalogMode = entry.mode || 'installed';
      if (entry.label && existing.label && entry.label !== existing.label) {
        existing.conflicts.push(`catalog label ${entry.label} ≠ unit label ${existing.label}`);
      }
      if (!existing.label && entry.label) {
        existing.label = entry.label;
      }
      if (!existing.configDir && entry.configDir) {
        existing.configDir = entry.configDir;
      }
      continue;
    }
    byRoot.set(root, {
      root,
      label: entry.label || '',
      configDir: entry.configDir || null,
      unitInstalled: false,
      cataloged: true,
      catalogMode: entry.mode || 'installed',
      unitPath: null,
      unitKind: null,
      conflicts: [],
    });
  }

  const members = [...byRoot.values()].sort((a, b) => a.root.localeCompare(b.root));
  markSharedConflicts(members);
  return members;
}

/**
 * Flag members that share a label or dispatch home with another checkout.
 *
 * @param {FleetMember[]} members
 */
function markSharedConflicts(members) {
  /** @type {Map<string, string[]>} */
  const byLabel = new Map();
  /** @type {Map<string, string[]>} */
  const byHome = new Map();

  for (const member of members) {
    if (member.label) {
      const list = byLabel.get(member.label) || [];
      list.push(member.root);
      byLabel.set(member.label, list);
    }
    try {
      const home = dispatchHome(member.root);
      const list = byHome.get(home) || [];
      list.push(member.root);
      byHome.set(home, list);
    } catch {
      // config unavailable for this root
    }
  }

  for (const member of members) {
    if (member.label) {
      const roots = byLabel.get(member.label) || [];
      if (roots.length > 1) {
        member.conflicts.push(
          `shared label ${member.label} with ${roots.filter((r) => r !== member.root).join(', ')}`,
        );
      }
    }
    try {
      const home = dispatchHome(member.root);
      const roots = byHome.get(home) || [];
      if (roots.length > 1) {
        member.conflicts.push(
          `shared dispatch home ${home} with ${roots.filter((r) => r !== member.root).join(', ')}`,
        );
      }
    } catch {
      // ignore
    }
  }
}

/**
 * @param {FleetMember} member
 * @param {ReturnType<typeof buildStatus>|null} [status]
 */
function summarizeMember(member, status) {
  const beat = status?.heartbeat;
  const lastTickAt = beat?.lastTickAt || null;
  const lastTickAgeSec =
    lastTickAt != null
      ? Math.max(0, Math.round((Date.now() - Date.parse(lastTickAt)) / 1000))
      : null;
  const mq = status?.mergeQueue;
  const mergeQueueDepth = mq ? queuedItems(mq.items || []).length : 0;
  const installed = member.unitInstalled || Boolean(status?.daemonAlive);
  return {
    root: member.root,
    label: member.label,
    configDir: member.configDir,
    unitInstalled: member.unitInstalled,
    cataloged: member.cataloged,
    catalogMode: member.catalogMode,
    unitPath: member.unitPath,
    unitKind: member.unitKind,
    conflicts: member.conflicts,
    installed,
    daemonAlive: Boolean(status?.daemonAlive),
    lastTickAt,
    lastTickAgeSec,
    active: status?.active ?? 0,
    maxSlots: status?.maxSlots ?? 0,
    needsYou: status?.needsYou?.length ?? 0,
    mergeQueueDepth,
    statusError: null,
  };
}

/**
 * Run `fn` with the profile directory recorded on a fleet member.
 * Config is cached per checkout and ignores this env var, so the cache is
 * cleared for the duration of the read and again on the way out.
 *
 * @template T
 * @param {string | null | undefined} configDir
 * @param {() => T} fn
 * @returns {T}
 */
export function withFleetConfig(configDir, fn) {
  if (!configDir) {
    return fn();
  }
  const saved = process.env.FEDOR_CONFIG_DIR;
  process.env.FEDOR_CONFIG_DIR = configDir;
  clearConfigCache();
  try {
    return fn();
  } finally {
    if (saved === undefined) {
      delete process.env.FEDOR_CONFIG_DIR;
    } else {
      process.env.FEDOR_CONFIG_DIR = saved;
    }
    clearConfigCache();
  }
}

/**
 * Build a machine-wide fleet report. Does not load a project .env.
 *
 * @param {{ queue?: boolean, home?: string, platform?: NodeJS.Platform, catalogPath?: string, units?: FleetUnit[], catalog?: FleetCatalogEntry[], statusFor?: (root: string, opts: { queue: boolean }) => ReturnType<typeof buildStatus> }} [opts]
 */
export function buildFleetReport(opts = {}) {
  const members = listFleetMembers(opts);
  const queue = Boolean(opts.queue);
  const statusFor = opts.statusFor ?? ((root, statusOpts) => buildStatus(root, statusOpts));
  const dispatchers = members.map((member) => {
    try {
      const status = withFleetConfig(member.configDir, () => statusFor(member.root, { queue }));
      return { ...summarizeMember(member, status), status };
    } catch (err) {
      return {
        ...summarizeMember(member, null),
        installed: member.unitInstalled,
        statusError: err?.message || String(err),
        status: null,
      };
    }
  });
  return { dispatchers };
}

/**
 * Resolve a label or unique path suffix to one fleet member.
 *
 * @param {string} selector
 * @param {FleetMember[]} [members]
 * @param {{ home?: string, platform?: NodeJS.Platform, catalogPath?: string }} [opts]
 */
export function resolveFleetSelector(selector, members, opts = {}) {
  const list = members ?? listFleetMembers(opts);
  const needle = String(selector || '').trim();
  if (!needle) {
    throw new Error('fleet needs a label or checkout path');
  }

  const byLabel = list.filter((member) => member.label === needle);
  if (byLabel.length === 1) {
    return byLabel[0];
  }
  if (byLabel.length > 1) {
    throw new Error(`ambiguous label ${needle}:\n${byLabel.map((m) => `  ${m.root}`).join('\n')}`);
  }

  const resolved = path.resolve(needle);
  const byExact = list.filter((member) => member.root === resolved);
  if (byExact.length === 1) {
    return byExact[0];
  }

  const bySuffix = list.filter(
    (member) =>
      member.root === needle || member.root.endsWith(needle) || member.root.endsWith(`/${needle}`),
  );
  if (bySuffix.length === 1) {
    return bySuffix[0];
  }
  if (bySuffix.length > 1) {
    throw new Error(
      `ambiguous path ${needle}:\n${bySuffix.map((m) => `  ${m.root} (${m.label || 'no label'})`).join('\n')}`,
    );
  }

  throw new Error(
    `no dispatcher matching ${needle}\nknown:\n${list.map((m) => `  ${m.label || '(no label)'}  ${m.root}`).join('\n') || '  (none)'}`,
  );
}

/**
 * @param {ReturnType<typeof buildFleetReport>} report
 */
export function formatFleet(report) {
  const rows = report.dispatchers || [];
  if (!rows.length) {
    return 'No dispatchers found on this machine.';
  }
  const blocks = rows.map((row) => {
    const lines = [];
    lines.push(`${row.label || '(no label)'}  ${row.root}`);
    if (row.conflicts?.length) {
      lines.push(`  conflict: ${row.conflicts.join('; ')}`);
    }
    if (row.statusError) {
      lines.push(`  status: error (${row.statusError})`);
      return lines.join('\n');
    }
    if (row.daemonAlive) {
      const age = row.lastTickAgeSec == null ? '' : `, last tick ${row.lastTickAgeSec}s ago`;
      lines.push(`  Daemon: running${age}`);
    } else if (row.unitInstalled) {
      lines.push('  Daemon: stopped (unit installed)');
    } else if (row.catalogMode === 'foreground') {
      lines.push('  Daemon: not running (foreground catalog entry)');
    } else {
      lines.push('  Daemon: not installed');
    }
    lines.push(`  Active ${row.active}/${row.maxSlots}`);
    lines.push(`  Needs you: ${row.needsYou}`);
    lines.push(`  Merge queue depth: ${row.mergeQueueDepth}`);
    return lines.join('\n');
  });
  return blocks.join('\n\n');
}

/**
 * Full per-repo status for one fleet member.
 *
 * @param {string} selector
 * @param {{ queue?: boolean, json?: boolean, home?: string, platform?: NodeJS.Platform, catalogPath?: string }} [opts]
 */
export function fleetMemberStatus(selector, opts = {}) {
  const member = resolveFleetSelector(selector, undefined, opts);
  const status = withFleetConfig(member.configDir, () =>
    buildStatus(member.root, { queue: Boolean(opts.queue) }),
  );
  return {
    member,
    status,
    text: formatStatus(status),
  };
}

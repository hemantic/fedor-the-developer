import { acquireLockAt } from './lock.js';
import { ensureDir, metricsCountersLockPath, metricsCountersPath, metricsDir } from './paths.js';
import { safeExists, safeReadFile, safeWriteFileAtomic } from './safe-fs.js';

/**
 * @typedef {object} Counters
 * @property {Record<string, number>} ticks
 * @property {Record<string, number>} heal_launches
 * @property {Record<string, number>} ci_class
 * @property {number} ci_watchdog
 * @property {Record<string, number>} publish
 * @property {Record<string, number>} rework
 * @property {Record<string, number>} launches
 * @property {Record<string, number>} tokens
 * @property {Record<string, number>} run_active_seconds
 * @property {Record<string, number>} health_checks
 * @property {Record<string, number>} tick_errors
 */

/**
 * @returns {Counters}
 */
export function emptyCounters() {
  return {
    ticks: {},
    heal_launches: {},
    ci_class: {},
    ci_watchdog: 0,
    publish: {},
    rework: {},
    launches: {},
    tokens: {},
    run_active_seconds: {},
    health_checks: {},
    tick_errors: {},
  };
}

/**
 * @param {string} root
 * @returns {Counters}
 */
export function loadCounters(root) {
  const file = metricsCountersPath(root);
  if (!safeExists(root, file)) {
    return emptyCounters();
  }
  try {
    const raw = JSON.parse(safeReadFile(root, file));
    const base = emptyCounters();
    if (!raw || typeof raw !== 'object') {
      return base;
    }
    for (const key of Object.keys(base)) {
      if (key === 'ci_watchdog') {
        base.ci_watchdog = Number(raw.ci_watchdog) || 0;
        continue;
      }
      if (raw[key] && typeof raw[key] === 'object') {
        for (const [label, value] of Object.entries(raw[key])) {
          const n = Number(value);
          if (Number.isFinite(n) && n >= 0) {
            base[key][label] = n;
          }
        }
      }
    }
    return base;
  } catch {
    return emptyCounters();
  }
}

/**
 * @param {string} root
 * @param {Counters} counters
 */
export function saveCounters(root, counters) {
  ensureDir(metricsDir(root));
  const file = metricsCountersPath(root);
  safeWriteFileAtomic(root, file, `${JSON.stringify(counters, null, 2)}\n`);
}

/**
 * Serialize counter mutations across processes.
 *
 * @param {string} root
 * @param {(counters: Counters) => void} mutate
 * @returns {Counters}
 */
/**
 * @template T
 * @param {string} root
 * @param {(counters: Counters) => T} mutate
 * @returns {T extends void ? Counters : T}
 */
export function withCounters(root, mutate) {
  const release = acquireLockAt(metricsCountersLockPath(root), { waitMs: 5_000 });
  try {
    const counters = loadCounters(root);
    const result = mutate(counters);
    saveCounters(root, counters);
    return /** @type {any} */ (result === undefined ? counters : result);
  } finally {
    release();
  }
}

/**
 * @param {Record<string, number>} map
 * @param {string} key
 * @param {number} [delta]
 */
export function bumpMap(map, key, delta = 1) {
  map[key] = (Number(map[key]) || 0) + delta;
}

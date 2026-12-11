import fs from 'node:fs';
import path from 'node:path';
import { FedorConfigSchema } from './config-schema.js';
import { defaultsDir } from './package-root.js';

/**
 * Deep-merge plain objects. Arrays and non-objects from `overlay` replace.
 * Keys listed in `replaceKeys` always take the overlay value wholesale when present.
 *
 * @param {Record<string, unknown>} base
 * @param {Record<string, unknown>} overlay
 * @param {Set<string>} [replaceKeys]
 */
export function deepMerge(base, overlay, replaceKeys = new Set()) {
  const out = { ...base };
  for (const [key, value] of Object.entries(overlay)) {
    if (value === undefined) {
      continue;
    }
    if (replaceKeys.has(key)) {
      out[key] = value;
      continue;
    }
    const prev = out[key];
    if (
      value &&
      typeof value === 'object' &&
      !Array.isArray(value) &&
      prev &&
      typeof prev === 'object' &&
      !Array.isArray(prev)
    ) {
      out[key] = deepMerge(
        /** @type {Record<string, unknown>} */ (prev),
        /** @type {Record<string, unknown>} */ (value),
        replaceKeys,
      );
    } else {
      out[key] = value;
    }
  }
  return out;
}

/**
 * @param {string} file
 * @returns {Record<string, unknown> | null}
 */
function readJsonIfExists(file) {
  if (!fs.existsSync(file)) {
    return null;
  }
  const raw = JSON.parse(fs.readFileSync(file, 'utf8'));
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    throw new Error(`Config ${file} must be a JSON object`);
  }
  return raw;
}

/**
 * Load one named config fragment: skill defaults, then repo overlay.
 * Fragment files live as `<dir>/<name>.json`.
 *
 * @param {string} name
 * @param {string} repoRoot
 * @param {{ configDir?: string, skillDefaultsDir?: string }} [opts]
 */
export function loadFragment(name, repoRoot, opts = {}) {
  const skillDir = opts.skillDefaultsDir ?? defaultsDir();
  const repoDir = opts.configDir ?? process.env.FEDOR_CONFIG_DIR ?? path.join(repoRoot, '.fedor');

  const base = readJsonIfExists(path.join(skillDir, `${name}.json`)) ?? {};
  const overlay = readJsonIfExists(path.join(repoDir, `${name}.json`));
  if (!overlay) {
    return base;
  }
  // transitions arrays must not half-merge
  return deepMerge(base, overlay, new Set(['transitions']));
}

/**
 * Full fedor config: merge named fragments into the schema shape, then Zod-parse.
 *
 * @param {string} repoRoot
 * @param {{ configDir?: string, skillDefaultsDir?: string }} [opts]
 * @returns {import('./config-schema.js').FedorConfig}
 */
export function loadFedorConfig(repoRoot, opts = {}) {
  const stateMachine = loadFragment('state-machine', repoRoot, opts);
  const adapters = loadFragment('adapters', repoRoot, opts);
  const intake = loadFragment('intake', repoRoot, opts);
  const shipGate = loadFragment('ship-gate', repoRoot, opts);
  const prompts = loadFragment('prompts', repoRoot, opts);
  const labels = loadFragment('labels', repoRoot, opts);

  const merged = {
    stateMachine: deepMerge(
      stateMachine,
      labels.labels ? { labels: labels.labels } : labels,
      new Set(['transitions']),
    ),
    adapters,
    intake: deepMerge(intake, { shipGate }, new Set()),
    prompts,
  };

  // If labels.json is a flat label map (not nested under "labels"), fold it in.
  if (!labels.labels && (labels.go || labels.claimed)) {
    merged.stateMachine = deepMerge(merged.stateMachine, { labels }, new Set());
  }

  return FedorConfigSchema.parse(merged);
}

/** Cached per-repoRoot. Cleared in tests via clearConfigCache. */
/** @type {Map<string, import('./config-schema.js').FedorConfig>} */
const cache = new Map();

/**
 * @param {string} repoRoot
 * @param {{ configDir?: string, skillDefaultsDir?: string, force?: boolean }} [opts]
 */
export function getFedorConfig(repoRoot, opts = {}) {
  const key = `${repoRoot}::${opts.configDir ?? ''}::${opts.skillDefaultsDir ?? ''}`;
  if (!opts.force && cache.has(key)) {
    return /** @type {import('./config-schema.js').FedorConfig} */ (cache.get(key));
  }
  const cfg = loadFedorConfig(repoRoot, opts);
  cache.set(key, cfg);
  return cfg;
}

export function clearConfigCache() {
  cache.clear();
}

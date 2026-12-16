import { LockBusyError } from '../../dispatch/lib/lock.js';
import { withLockAt } from '../../dispatch/lib/lock.js';
import { maybeDeploy } from './deploy.js';
import { ensureIntakeLabelsOnce } from './gh.js';
import { runEnabledModules } from './modules.js';
import { lockPath } from './paths.js';
import { scanQuality } from './quality.js';
import { shipAutoSlots } from './ship-slots.js';
import { loadState, saveState } from './state.js';

/**
 * One intake tick: poll enabled signal modules, ship qualifying PRs, optionally deploy.
 *
 * @param {string} root
 * @param {{ waitMs?: number }} [opts]
 */
export async function tick(root, opts = {}) {
  return withLockAt(lockPath(root), () => tickUnlocked(root), { waitMs: opts.waitMs ?? 20_000 });
}

/**
 * @param {string} root
 */
async function tickUnlocked(root) {
  ensureIntakeLabelsOnce(root);
  const state = loadState(root);
  const summary = {
    sentry: null,
    grafana: null,
    aikido: null,
    quality: null,
    ship: null,
    dependabot: null,
    deploy: null,
    errors: [],
  };

  const modules = await runEnabledModules(root, state);
  Object.assign(summary, modules.summary);
  summary.errors.push(...modules.errors);

  if (summary.grafana?.rollbackSuggested?.length && state.deployInFlight) {
    try {
      summary.deploy = await maybeDeploy(root, state, { forceRollback: true });
    } catch (err) {
      summary.errors.push({ step: 'deploy', error: String(err.message || err) });
    }
  }

  try {
    summary.quality = scanQuality(root, state);
  } catch (err) {
    summary.errors.push({ step: 'quality', error: String(err.message || err) });
  }

  try {
    summary.ship = await shipAutoSlots(root, state);
  } catch (err) {
    summary.errors.push({ step: 'ship', error: String(err.message || err) });
  }

  try {
    if (!summary.deploy) {
      summary.deploy = await maybeDeploy(root, state);
    }
  } catch (err) {
    summary.errors.push({ step: 'deploy', error: String(err.message || err) });
  }

  state.lastTickAt = new Date().toISOString();
  saveState(state, root);
  return summary;
}

export { LockBusyError };

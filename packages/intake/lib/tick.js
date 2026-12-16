import { LockBusyError } from '../../dispatch/lib/lock.js';
import { withLockAt } from '../../dispatch/lib/lock.js';
import { shipDependabot } from './dependabot.js';
import { maybeDeploy } from './deploy.js';
import { ensureIntakeLabelsOnce } from './gh.js';
import { pollAikido } from './aikido.js';
import { pollGrafana } from './grafana.js';
import { lockPath } from './paths.js';
import { scanQuality } from './quality.js';
import { pollSentry } from './sentry.js';
import { shipAutoSlots } from './ship-slots.js';
import { loadState, saveState } from './state.js';

/**
 * One intake tick: poll signals, ship qualifying PRs, optionally deploy.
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

  try {
    summary.sentry = await pollSentry(root, state);
  } catch (err) {
    summary.errors.push({ step: 'sentry', error: String(err.message || err) });
  }

  try {
    summary.grafana = await pollGrafana(root, state, {
      deployInFlight: Boolean(state.deployInFlight),
    });
    if (summary.grafana?.rollbackSuggested?.length && state.deployInFlight) {
      summary.deploy = await maybeDeploy(root, state, { forceRollback: true });
    }
  } catch (err) {
    summary.errors.push({ step: 'grafana', error: String(err.message || err) });
  }

  try {
    summary.aikido = await pollAikido(root, state);
  } catch (err) {
    summary.errors.push({ step: 'aikido', error: String(err.message || err) });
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
    summary.dependabot = await shipDependabot(root, state);
  } catch (err) {
    summary.errors.push({ step: 'dependabot', error: String(err.message || err) });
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

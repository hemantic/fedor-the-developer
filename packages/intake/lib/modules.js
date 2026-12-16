import { getFedorConfig } from '@fedor/core';
import { pollAikido } from './aikido.js';
import { shipDependabot } from './dependabot.js';
import { pollGrafana } from './grafana.js';
import { pollSentry } from './sentry.js';

/**
 * Pluggable external intake inputs. Auth lives in the harness MCP server
 * definition; dependabot uses the existing `gh` adapter.
 */

/** @typedef {import('../../core/src/config-schema.js').FedorConfig} FedorConfig */

/**
 * @type {Array<{
 *   id: 'sentry' | 'grafana' | 'aikido' | 'dependabot',
 *   enabled: (cfg: FedorConfig) => boolean,
 *   run: (ctx: { root: string, state: import('./state.js').IntakeState }) => Promise<object>,
 * }>}
 */
export const intakeModules = [
  {
    id: 'sentry',
    enabled: (cfg) => Boolean(cfg.intake.sentry.enabled),
    run: ({ root, state }) => pollSentry(root, state),
  },
  {
    id: 'grafana',
    enabled: (cfg) => Boolean(cfg.intake.grafana.enabled),
    run: ({ root, state }) =>
      pollGrafana(root, state, {
        deployInFlight: Boolean(state.deployInFlight),
      }),
  },
  {
    id: 'aikido',
    enabled: (cfg) => Boolean(cfg.intake.aikido.enabled),
    run: ({ root, state }) => pollAikido(root, state),
  },
  {
    id: 'dependabot',
    enabled: (cfg) => Boolean(cfg.intake.dependabot.enabled),
    run: ({ root, state }) => shipDependabot(root, state),
  },
];

/**
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {typeof intakeModules} [modules]
 */
export async function runEnabledModules(root, state, modules = intakeModules) {
  const cfg = getFedorConfig(root);
  /** @type {Record<string, object>} */
  const summary = {};
  /** @type {{ step: string, error: string }[]} */
  const errors = [];
  for (const mod of modules) {
    if (!mod.enabled(cfg)) {
      summary[mod.id] = { skipped: 'disabled' };
      continue;
    }
    try {
      summary[mod.id] = await mod.run({ root, state });
    } catch (err) {
      errors.push({ step: mod.id, error: String(err.message || err) });
    }
  }
  return { summary, errors };
}

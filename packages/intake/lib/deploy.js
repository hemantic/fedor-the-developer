import { execFileSync } from 'node:child_process';
import { getFedorConfig } from '@fedor/core';
import { fetchText } from './http.js';
import { createIssue, ghJson } from './gh.js';
import { grafanaScope } from './grafana.js';
import { LABEL_SHIP_REVIEW, LABEL_SOURCE_GRAFANA } from './labels.js';
import { callMcpTool, McpAuthError } from './mcp.js';
import { autoDeployEnabled } from './paths.js';
import { saveState } from './state.js';

/**
 * Commits on origin/main after prodSha (exclusive), first-parent only so
 * merge commits match the SHAs we record from `gh pr merge --merge`.
 *
 * @param {string} root
 * @param {string} prodSha
 * @returns {{ ok: true, commits: string[] } | { ok: false, reason: string }}
 */
export function commitsSinceProd(root, prodSha) {
  try {
    execFileSync('git', ['fetch', 'origin', 'main', '--quiet'], { cwd: root, stdio: 'ignore' });
    const out = execFileSync(
      'git',
      ['rev-list', '--reverse', '--first-parent', `${prodSha}..origin/main`],
      {
        cwd: root,
        encoding: 'utf8',
      },
    ).trim();
    if (!out) {
      return { ok: true, commits: [] };
    }
    return { ok: true, commits: out.split('\n').filter(Boolean) };
  } catch (err) {
    return { ok: false, reason: `could not list commits since prod: ${err.message || err}` };
  }
}

/**
 * Train may move only when every commit since prod was recorded as auto-shipped.
 *
 * @param {string[]} commits
 * @param {string[]} autoShippedShas
 */
export function deployTrainOk(commits, autoShippedShas) {
  if (commits.length === 0) {
    return { ok: true, reason: null };
  }
  const set = new Set(
    autoShippedShas.flatMap((sha) => {
      const full = sha.slice(0, 40);
      return [full, full.slice(0, 12)];
    }),
  );
  const unknown = commits.filter((sha) => !set.has(sha) && !set.has(sha.slice(0, 12)));
  if (unknown.length) {
    return {
      ok: false,
      reason: `deploy train stopped: ${unknown.length} commit(s) on main since prod were not auto-shipped (e.g. ${unknown[0].slice(0, 12)})`,
    };
  }
  return { ok: true, reason: null };
}

/**
 * @param {string} root
 */
export function originMainSha(root) {
  try {
    execFileSync('git', ['fetch', 'origin', 'main', '--quiet'], { cwd: root, stdio: 'ignore' });
    return execFileSync('git', ['rev-parse', 'origin/main'], {
      cwd: root,
      encoding: 'utf8',
    }).trim();
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 * @param {string} sha
 */
export function publishImageGreen(root, sha) {
  try {
    const runs = ghJson(
      [
        'run',
        'list',
        '--workflow',
        'Publish image',
        '--branch',
        'main',
        '--limit',
        '15',
        '--json',
        'databaseId,conclusion,status,headSha',
      ],
      { cwd: root },
    );
    const match = (runs || []).find((run) =>
      String(run.headSha || '').startsWith(sha.slice(0, 12)),
    );
    if (!match) {
      return { ok: false, reason: 'no Publish image run found for SHA yet' };
    }
    if (match.status !== 'completed') {
      return { ok: false, reason: 'Publish image still running' };
    }
    if (match.conclusion !== 'success') {
      return { ok: false, reason: `Publish image conclusion=${match.conclusion}` };
    }
    return { ok: true, reason: null };
  } catch (err) {
    return { ok: false, reason: String(err.message || err) };
  }
}

/**
 * @param {{ root?: string, fetchImpl?: typeof fetchText }} [opts]
 */
export async function checkAppUp(opts = {}) {
  const root = opts.root || process.cwd();
  const healthUrl = getFedorConfig(root).intake.deploy.healthUrl;
  if (!healthUrl) {
    return false;
  }
  const fetchImpl = opts.fetchImpl || fetchText;
  const text = await fetchImpl(healthUrl, { soft: true, timeoutMs: 20_000 });
  return Boolean(text != null);
}

/**
 * Probe production via the harness Grafana MCP server (same module as alert intake).
 *
 * @param {{ root?: string, mcpCall?: typeof callMcpTool, requireProbe?: boolean }} [opts]
 */
export async function checkProbeSuccess(opts = {}) {
  const root = opts.root || process.cwd();
  const cfg = getFedorConfig(root);
  const scope = grafanaScope(root);
  const promql = cfg.intake.deploy.promqlProbe;
  if (!scope.enabled || !promql) {
    if (opts.requireProbe) {
      return { ok: false, reason: 'Grafana module or promqlProbe required for auto-deploy probe check' };
    }
    return { ok: true, skipped: 'grafana probe skipped (module disabled or no promqlProbe)' };
  }

  const mcpCall = opts.mcpCall || callMcpTool;
  let payload;
  try {
    payload = await mcpCall(
      scope.server,
      'grafana_api_request',
      {
        endpoint: `/api/v1/query?query=${encodeURIComponent(promql)}`,
        method: 'GET',
      },
      { repoRoot: root },
    );
  } catch (error) {
    if (
      error instanceof McpAuthError ||
      error?.code === 'MCP_MISSING' ||
      error?.code === 'MCP_AUTH'
    ) {
      if (opts.requireProbe) {
        return { ok: false, reason: error.message || 'Grafana MCP unavailable' };
      }
      return { ok: true, skipped: error.message || 'Grafana MCP unavailable' };
    }
    throw error;
  }

  const value = unwrapPromQueryValue(payload);
  if (value == null) {
    return { ok: false, reason: 'probe_success metric missing' };
  }
  return {
    ok: String(value) === '1',
    reason: String(value) === '1' ? null : `probe_success=${value}`,
  };
}

/**
 * @param {any} payload
 */
function unwrapPromQueryValue(payload) {
  const layers = [payload, payload?.data, payload?.data?.data];
  for (const layer of layers) {
    const value = layer?.data?.result?.[0]?.value?.[1] ?? layer?.result?.[0]?.value?.[1];
    if (value != null) {
      return value;
    }
  }
  return null;
}

/**
 * Run make deploy-prod for a 12-char SHA or tag.
 *
 * @param {string} root
 * @param {string} tag
 */
export function runDeployProd(root, tag) {
  execFileSync('make', ['deploy-prod', `CRM_IMAGE_TAG=${tag}`], {
    cwd: root,
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
    timeout: 15 * 60 * 1000,
  });
}

/**
 * Fast-forward main so compose matches the SHA being rolled.
 *
 * @param {string} root
 * @param {string} [sha]
 */
export function syncMainCheckout(root, sha) {
  execFileSync('git', ['checkout', 'main'], { cwd: root, stdio: 'ignore' });
  execFileSync('git', ['fetch', 'origin', 'main', '--quiet'], { cwd: root, stdio: 'ignore' });
  if (sha) {
    execFileSync('git', ['reset', '--hard', sha], { cwd: root, stdio: 'ignore' });
    return;
  }
  execFileSync('git', ['pull', '--ff-only', 'origin', 'main'], { cwd: root, stdio: 'ignore' });
}

/**
 * Attempt an autonomous production roll when the flag and train allow it.
 *
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {{ forceRollback?: boolean }} [opts]
 */
export async function maybeDeploy(root, state, opts = {}) {
  if (state.deployTrainStopped && !opts.forceRollback) {
    return { skipped: state.deployTrainReason || 'deploy train stopped' };
  }

  if (!autoDeployEnabled() && !opts.forceRollback) {
    return { skipped: 'INTAKE_AUTO_DEPLOY is not set' };
  }

  if (opts.forceRollback && state.previousProdSha) {
    return rollback(
      root,
      state,
      state.previousProdSha,
      'forced rollback after Grafana alert during deploy',
    );
  }

  if (!state.prodSha) {
    return { skipped: 'prodSha unset; set INTAKE_PROD_SHA or record a successful deploy first' };
  }

  const tip = originMainSha(root);
  if (!tip) {
    return { skipped: 'could not resolve origin/main' };
  }
  if (tip.startsWith(state.prodSha.slice(0, 12)) || state.prodSha.startsWith(tip.slice(0, 12))) {
    return { skipped: 'production already on origin/main tip' };
  }

  const since = commitsSinceProd(root, state.prodSha);
  if (since.ok === false) {
    state.deployTrainStopped = true;
    state.deployTrainReason = since.reason;
    return { skipped: since.reason };
  }
  const train = deployTrainOk(since.commits, state.autoShippedShas || []);
  if (!train.ok) {
    state.deployTrainStopped = true;
    state.deployTrainReason = train.reason;
    return { skipped: train.reason };
  }

  const publish = publishImageGreen(root, tip);
  if (!publish.ok) {
    return { skipped: publish.reason };
  }

  const tag = tip.slice(0, 12);
  const previous = state.prodSha;
  let deployStarted = false;
  try {
    syncMainCheckout(root, tip);
    state.deployInFlight = true;
    saveState(state, root);
    deployStarted = true;
    runDeployProd(root, tag);
    const up = await checkAppUp({ root });
    const probe = await checkProbeSuccess({ root, requireProbe: true });
    if (!up || !probe.ok) {
      return rollback(
        root,
        state,
        previous,
        `health failed after deploy (up=${up}, probe=${probe.reason || probe.ok})`,
      );
    }
    state.previousProdSha = previous;
    state.prodSha = tip;
    state.lastDeployAt = new Date().toISOString();
    state.lastDeployError = null;
    state.deployInFlight = false;
    return { deployed: tag };
  } catch (err) {
    state.deployInFlight = false;
    state.lastDeployError = String(err.message || err);
    if (!deployStarted) {
      state.deployTrainStopped = true;
      state.deployTrainReason = `deploy aborted before roll: ${state.lastDeployError}`;
      return { skipped: state.deployTrainReason };
    }
    return rollback(root, state, previous, state.lastDeployError);
  }
}

/**
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {string} previousSha
 * @param {string} reason
 */
function rollback(root, state, previousSha, reason) {
  const tag = previousSha.slice(0, 12);
  try {
    // Use the previous SHA's tree so a broken tip cannot supply the roll script.
    syncMainCheckout(root, previousSha);
    runDeployProd(root, tag);
    state.prodSha = previousSha;
    state.lastDeployError = reason;
    state.deployInFlight = false;
    state.deployTrainStopped = true;
    state.deployTrainReason = reason;
    try {
      createIssue(
        `Deploy rollback: ${tag}`,
        [
          '<!-- intake:grafana:deploy-rollback -->',
          '',
          '## Autonomous deploy rollback',
          '',
          reason,
          '',
          `Rolled production back to \`${tag}\`. Autodeploy will not retry until an operator clears \`deployTrainStopped\` in intake state.`,
        ].join('\n'),
        [LABEL_SOURCE_GRAFANA, LABEL_SHIP_REVIEW],
        root,
      );
    } catch {
      // issue creation is best-effort during incident
    }
    return { rolledBack: tag, reason };
  } catch (err) {
    state.deployInFlight = false;
    state.deployTrainStopped = true;
    state.deployTrainReason = `rollback failed: ${err.message || err}; original: ${reason}`;
    state.lastDeployError = state.deployTrainReason;
    return { error: state.lastDeployError };
  }
}

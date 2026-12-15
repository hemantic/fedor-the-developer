import { getFedorConfig } from '@fedor/core';
import { GRAFANA_PROD_APP_ALERTS, GRAFANA_PROD_INFRA_ALERTS } from './grafana-prod-alerts.js';
import { upsertIntakeIssue } from './issues.js';
import { callMcpTool, McpAuthError } from './mcp.js';

/**
 * @param {string} [root]
 * @returns {{ server: string, url: string, app: string, composeProject: string, enabled: boolean }}
 */
export function grafanaScope(root = process.cwd()) {
  const grafana = getFedorConfig(root).intake.grafana;
  return {
    server: grafana.server || 'grafana',
    url: (grafana.url || '').replace(/\/$/, ''),
    app: grafana.app || '',
    composeProject: grafana.composeProject || '',
    enabled: Boolean(grafana.enabled),
  };
}

/**
 * @param {object} alert
 * @returns {'infra'|'app'}
 */
export function classifyGrafanaAlert(alert) {
  const name = alertName(alert);
  if (GRAFANA_PROD_INFRA_ALERTS.has(name)) {
    return 'infra';
  }
  const labels = alert.labels || {};
  if (labels.severity === 'page' || labels.alertname === 'EndpointDown') {
    return 'infra';
  }
  if (GRAFANA_PROD_APP_ALERTS.has(name)) {
    return 'app';
  }
  if (
    labels.component === 'app' ||
    labels.kind === 'application' ||
    /Exception|Error|5xx/i.test(name)
  ) {
    return 'app';
  }
  return 'infra';
}

/**
 * @param {object} alert
 */
function alertName(alert) {
  return alert.labels?.alertname || alert.annotations?.summary || alert.fingerprint || 'unknown';
}

/**
 * @param {object} alert
 * @param {'infra'|'app'} kind
 */
export function buildGrafanaTicketBody(alert, kind) {
  const name = alertName(alert);
  const state = alert.status?.state || alert.state || 'firing';
  const summary = String(alert.annotations?.summary || alert.annotations?.description || '')
    .replace(/https?:\/\/[^\s)]+/gi, '[url]')
    .replace(/[`*_<>{}]/g, ' ')
    .slice(0, 200);
  const generator = alert.generatorURL || alert.silenceURL || '';
  return [
    '## Grafana signal',
    '',
    `- **Alert:** ${name}`,
    `- **Class:** ${kind}`,
    `- **State:** ${state}`,
    `- **Summary (truncated):** ${summary || '(none)'}`,
    generator ? `- **Link:** ${generator}` : '',
    '',
    kind === 'infra'
      ? [
          'This looks like infrastructure (backend unreachable, probe down).',
          'Do **not** try to fix production by editing application code.',
          'Operator: check `make ps-prod` / `make logs-prod`, `/up`, and deploy-rollback.md.',
          'Intake did not add `go` — claim manually only if a repo change is actually needed.',
        ].join('\n')
      : [
          'Classified as an application or scheduled-job signal.',
          'Investigate Laravel scheduler logs (`make logs-prod`) and matching Sentry issues.',
          'Playbook: `docs/runbooks/monitoring.md` (scheduled job alerts table).',
          'Open a regression test when the root cause is a code defect.',
          'Labelled `ship:auto`; merge still requires the diff gate.',
        ].join('\n'),
  ]
    .filter(Boolean)
    .join('\n');
}

/**
 * Alerts for this app only. Fleet rules on the same Grafana stay out.
 *
 * @param {object} alert
 * @param {{ app?: string, composeProject?: string }} [scope]
 */
export function alertInScope(alert, scope) {
  const labels = alert.labels || {};
  if (scope?.app && labels.app === scope.app) {
    return true;
  }
  return Boolean(scope?.composeProject && labels.compose_project === scope.composeProject);
}

/**
 * @param {object | null | undefined} payload
 */
export function extractGrafanaAlerts(payload) {
  const layers = [payload, payload?.data, payload?.data?.data];
  for (const layer of layers) {
    if (Array.isArray(layer)) {
      return layer;
    }
    if (Array.isArray(layer?.alerts)) {
      return layer.alerts;
    }
    if (Array.isArray(layer?.data?.alerts)) {
      return layer.data.alerts;
    }
  }
  return [];
}

/**
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {{ mcpCall?: typeof callMcpTool, deployInFlight?: boolean }} [opts]
 */
export async function pollGrafana(root, state, opts = {}) {
  const scope = grafanaScope(root);
  let payload;
  try {
    payload = await loadGrafanaPayload(scope, opts, root);
  } catch (error) {
    if (
      error instanceof McpAuthError ||
      error?.code === 'MCP_MISSING' ||
      error?.code === 'MCP_AUTH'
    ) {
      return emptyGrafana(error.message);
    }
    throw error;
  }

  /** @type {number[]} */
  const created = [];
  /** @type {number[]} */
  const commented = [];
  /** @type {string[]} */
  const rollbackSuggested = [];
  /** @type {string[]} */
  const skippedTickets = [];

  const alerts = extractGrafanaAlerts(payload);

  for (const alert of alerts) {
    const status = String(alert.status?.state || alert.state || '').toLowerCase();
    if (status !== 'firing' && status !== 'alerting') {
      continue;
    }
    const name = alertName(alert);
    const fingerprint = String(alert.fingerprint || name);
    const labels = alert.labels || {};

    if (!alertInScope(alert, scope)) {
      skippedTickets.push(`scope:${name}`);
      continue;
    }

    if (labels.severity === 'info' || labels.severity === 'warning') {
      skippedTickets.push(`${labels.severity}:${name}`);
      continue;
    }

    const kind = classifyGrafanaAlert(alert);

    if (kind === 'infra' && opts.deployInFlight) {
      rollbackSuggested.push(name);
      continue;
    }

    const ship = kind === 'app' ? 'auto' : 'review';
    const result = upsertIntakeIssue(root, state, {
      source: 'grafana',
      externalId: fingerprint,
      title: `Grafana: ${name}`.slice(0, 100),
      body: buildGrafanaTicketBody(alert, kind),
      ship,
      withGo: kind === 'app',
    });
    if (result.action === 'created' && result.issue) {
      created.push(result.issue);
    } else if (result.action === 'commented' && result.issue) {
      commented.push(result.issue);
    } else if (result.action === 'skipped') {
      skippedTickets.push(result.reason || 'skipped');
    }
  }

  state.grafanaCursor = new Date().toISOString();
  return { created, commented, rollbackSuggested, skippedTickets };
}

/**
 * @param {string} skipped
 */
function emptyGrafana(skipped) {
  return { skipped, created: [], commented: [], rollbackSuggested: [], skippedTickets: [] };
}

/**
 * @param {ReturnType<typeof grafanaScope>} scope
 * @param {{ mcpCall?: typeof callMcpTool }} opts
 * @param {string} root
 */
async function loadGrafanaPayload(scope, opts, root) {
  const mcpCall = opts.mcpCall || callMcpTool;
  return mcpCall(
    scope.server,
    'grafana_api_request',
    {
      endpoint: '/api/prometheus/grafana/api/v1/alerts',
      method: 'GET',
    },
    { repoRoot: root },
  );
}

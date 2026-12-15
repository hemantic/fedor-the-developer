import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { clearConfigCache } from '@fedor/core';
import { GRAFANA_PROD_APP_ALERTS, GRAFANA_PROD_INFRA_ALERTS } from './grafana-prod-alerts.js';
import {
  alertInScope,
  buildGrafanaTicketBody,
  classifyGrafanaAlert,
  extractGrafanaAlerts,
  pollGrafana,
} from './grafana.js';

const ZETIQUE_SCOPE = {
  app: 'zetique-crm',
  composeProject: 'zetique-crm-prod',
};

/**
 * @param {object} intake
 */
function tempRootWithIntake(intake) {
  clearConfigCache();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'intake-grafana-'));
  const fedor = path.join(root, '.fedor');
  fs.mkdirSync(fedor);
  fs.writeFileSync(path.join(fedor, 'intake.json'), JSON.stringify(intake));
  return root;
}

test('known infra alerts stay infra', () => {
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'ZetiqueSynthetic503' } }), 'infra');
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'EndpointDown' } }), 'infra');
  assert.equal(
    classifyGrafanaAlert({ labels: { alertname: 'DiskFull', severity: 'page' } }),
    'infra',
  );
});

test('unknown alerts default to infra, not app', () => {
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'SomethingWeird' } }), 'infra');
});

test('manifest prod alerts classify as app except explicit infra', () => {
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'ZetiqueCadenceAnomaly' } }), 'app');
  assert.equal(
    classifyGrafanaAlert({ labels: { alertname: 'ZetiqueUpcomingTasksFailed' } }),
    'app',
  );
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'ZetiqueSynthetic503' } }), 'infra');
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'ZetiqueNewProbeRule' } }), 'infra');
});

test('intake alert sets stay aligned with observability manifest', () => {
  const candidates = [
    path.join(process.cwd(), 'observability/prod/manifest.yml'),
    path.resolve(
      path.dirname(fileURLToPath(import.meta.url)),
      '../../../templates/examples/zetique/observability-prod-manifest.yml',
    ),
  ];
  const manifestPath = candidates.find((file) => fs.existsSync(file));
  assert.ok(manifestPath, 'observability prod manifest not found');
  const manifest = fs.readFileSync(manifestPath, 'utf8');
  const alerts = [...manifest.matchAll(/^\s+-\s+(Zetique[A-Za-z0-9]+)/gm)].map((match) => match[1]);
  for (const name of alerts) {
    assert.ok(
      GRAFANA_PROD_APP_ALERTS.has(name) || GRAFANA_PROD_INFRA_ALERTS.has(name),
      `manifest alert ${name} missing from intake sets`,
    );
  }
});

test('application grafana ticket body points at monitoring runbook', () => {
  const body = buildGrafanaTicketBody({ labels: { alertname: 'ZetiqueCadenceAnomaly' } }, 'app');
  assert.match(body, /docs\/runbooks\/monitoring\.md/);
  assert.match(body, /make logs-prod/);
  assert.match(body, /\*\*Class:\*\* app/);
});

test('explicit app markers classify as app', () => {
  assert.equal(
    classifyGrafanaAlert({ labels: { alertname: 'LaravelException', component: 'app' } }),
    'app',
  );
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'Http5xxSpike' } }), 'app');
});

test('info severity alerts are skipped by poll loop', async () => {
  const root = tempRootWithIntake({
    grafana: { enabled: true, ...ZETIQUE_SCOPE },
  });
  try {
    const result = await pollGrafana(
      root,
      { grafanaCursor: null },
      {
        mcpCall: async () => ({
          data: {
            alerts: [
              {
                labels: { alertname: 'ZetiqueCadenceAudit', severity: 'info', app: 'zetique-crm' },
                status: { state: 'firing' },
                fingerprint: 'info-cadence',
              },
            ],
          },
        }),
      },
    );
    assert.deepEqual(result.created, []);
    assert.ok(result.skippedTickets.some((entry) => entry.startsWith('info:')));
  } finally {
    clearConfigCache();
  }
});

test('warning severity alerts are skipped by poll loop', async () => {
  const root = tempRootWithIntake({
    grafana: { enabled: true, ...ZETIQUE_SCOPE },
  });
  try {
    const result = await pollGrafana(
      root,
      { grafanaCursor: null },
      {
        mcpCall: async () => ({
          data: {
            alerts: [
              {
                labels: {
                  alertname: 'ZetiqueUpcomingTasksSilent',
                  severity: 'warning',
                  app: 'zetique-crm',
                },
                status: { state: 'firing' },
                fingerprint: 'warning-upcoming-silent',
              },
            ],
          },
        }),
      },
    );
    assert.deepEqual(result.created, []);
    assert.ok(result.skippedTickets.some((entry) => entry.startsWith('warning:')));
  } finally {
    clearConfigCache();
  }
});

test('alerts for other apps are ignored', () => {
  assert.equal(
    alertInScope({ labels: { app: 'zetique-crm', alertname: 'A' } }, ZETIQUE_SCOPE),
    true,
  );
  assert.equal(
    alertInScope({ labels: { compose_project: 'zetique-crm-prod', alertname: 'B' } }, ZETIQUE_SCOPE),
    true,
  );
  assert.equal(alertInScope({ labels: { app: 'other', alertname: 'C' } }, ZETIQUE_SCOPE), false);
});

test('mcp payload unwraps the grafana api envelope', () => {
  const alerts = extractGrafanaAlerts({
    status: 200,
    data: {
      status: 'success',
      data: { alerts: [{ labels: { alertname: 'ZetiqueQueueDepthHigh' } }] },
    },
  });
  assert.equal(alerts.length, 1);
  assert.equal(alerts[0].labels.alertname, 'ZetiqueQueueDepthHigh');
});

test('mcp grafana call is limited to the configured app', async () => {
  const root = tempRootWithIntake({
    grafana: { enabled: true, server: 'grafana', ...ZETIQUE_SCOPE },
  });
  const calls = [];
  try {
    const result = await pollGrafana(
      root,
      { grafanaCursor: null },
      {
        mcpCall: async (server, tool, args) => {
          calls.push({ server, tool, args });
          return {
            data: {
              alerts: [
                {
                  labels: { alertname: 'OtherAppDown', app: 'other', severity: 'critical' },
                  status: { state: 'firing' },
                  fingerprint: 'other',
                },
              ],
            },
          };
        },
      },
    );
    assert.equal(calls[0].server, 'grafana');
    assert.equal(calls[0].tool, 'grafana_api_request');
    assert.deepEqual(result.created, []);
    assert.deepEqual(result.skippedTickets, ['scope:OtherAppDown']);
  } finally {
    clearConfigCache();
  }
});

test('prometheus Alerting state is recognized', async () => {
  const root = tempRootWithIntake({
    grafana: { enabled: true, ...ZETIQUE_SCOPE },
  });
  try {
    const result = await pollGrafana(
      root,
      { grafanaCursor: null },
      {
        mcpCall: async () => ({
          data: {
            alerts: [
              {
                labels: { alertname: 'ZetiqueCadenceAudit', severity: 'info', app: 'zetique-crm' },
                state: 'Alerting',
                fingerprint: 'cadence',
              },
            ],
          },
        }),
      },
    );
    assert.deepEqual(result.skippedTickets, ['info:ZetiqueCadenceAudit']);
  } finally {
    clearConfigCache();
  }
});

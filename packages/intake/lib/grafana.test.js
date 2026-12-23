import assert from 'node:assert/strict';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { clearConfigCache } from '@fedor/core';
import {
  alertInScope,
  buildGrafanaTicketBody,
  classifyGrafanaAlert,
  extractGrafanaAlerts,
  pollGrafana,
} from './grafana.js';

const profileDir = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../../../templates/examples/example',
);

const scope = {
  app: 'example-app',
  composeProject: 'example-app-prod',
  infraAlertNames: ['Synthetic503', 'EndpointDown'],
  appAlertNames: ['QueueDepthHigh', 'Http5xxSpike'],
};

function withExampleProfile(fn) {
  const saved = process.env.FEDOR_CONFIG_DIR;
  process.env.FEDOR_CONFIG_DIR = profileDir;
  clearConfigCache();
  try {
    return fn();
  } finally {
    if (saved === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = saved;
    clearConfigCache();
  }
}

test('known infra alerts stay infra', () => {
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'Synthetic503' } }, scope), 'infra');
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'EndpointDown' } }, scope), 'infra');
  assert.equal(
    classifyGrafanaAlert({ labels: { alertname: 'DiskFull', severity: 'page' } }, scope),
    'infra',
  );
});

test('unknown alerts default to infra, not app', () => {
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'SomethingWeird' } }, scope), 'infra');
});

test('configured app alerts classify as app except explicit infra', () => {
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'QueueDepthHigh' } }, scope), 'app');
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'Http5xxSpike' } }, scope), 'app');
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'Synthetic503' } }, scope), 'infra');
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'NewProbeRule' } }, scope), 'infra');
});

test('application grafana ticket body points at a monitoring runbook', () => {
  const body = buildGrafanaTicketBody({ labels: { alertname: 'QueueDepthHigh' } }, 'app');
  assert.match(body, /monitoring runbook/);
  assert.match(body, /\*\*Class:\*\* app/);
});

test('explicit app markers classify as app', () => {
  assert.equal(
    classifyGrafanaAlert({ labels: { alertname: 'LaravelException', component: 'app' } }, scope),
    'app',
  );
  assert.equal(classifyGrafanaAlert({ labels: { alertname: 'Http5xxSpike' } }, scope), 'app');
});

test('info severity alerts are skipped by poll loop', async () => {
  await withExampleProfile(async () => {
    process.env.GRAFANA_SERVICE_ACCOUNT_TOKEN = 'test-token';
    const result = await pollGrafana(
      process.cwd(),
      { grafanaCursor: null },
      {
        fetchImpl: async () => ({
          data: {
            alerts: [
              {
                labels: { alertname: 'CadenceAudit', severity: 'info', app: 'example-app' },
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
  });
});

test('warning severity alerts are skipped by poll loop', async () => {
  await withExampleProfile(async () => {
    process.env.GRAFANA_SERVICE_ACCOUNT_TOKEN = 'test-token';
    const result = await pollGrafana(
      process.cwd(),
      { grafanaCursor: null },
      {
        fetchImpl: async () => ({
          data: {
            alerts: [
              {
                labels: {
                  alertname: 'UpcomingTasksSilent',
                  severity: 'warning',
                  app: 'example-app',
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
  });
});

test('alerts for other apps are ignored', () => {
  assert.equal(alertInScope({ labels: { app: 'example-app', alertname: 'A' } }, scope), true);
  assert.equal(
    alertInScope({ labels: { compose_project: 'example-app-prod', alertname: 'B' } }, scope),
    true,
  );
  assert.equal(alertInScope({ labels: { app: 'other', alertname: 'C' } }, scope), false);
});

test('mcp payload unwraps the grafana api envelope', () => {
  const alerts = extractGrafanaAlerts({
    status: 200,
    data: {
      status: 'success',
      data: { alerts: [{ labels: { alertname: 'QueueDepthHigh' } }] },
    },
  });
  assert.equal(alerts.length, 1);
  assert.equal(alerts[0].labels.alertname, 'QueueDepthHigh');
});

test('mcp grafana call is limited to the configured app', async () => {
  await withExampleProfile(async () => {
    const previous = process.env.GRAFANA_SERVICE_ACCOUNT_TOKEN;
    delete process.env.GRAFANA_SERVICE_ACCOUNT_TOKEN;
    const calls = [];
    try {
      const result = await pollGrafana(
        process.cwd(),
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
      if (previous == null) {
        delete process.env.GRAFANA_SERVICE_ACCOUNT_TOKEN;
      } else {
        process.env.GRAFANA_SERVICE_ACCOUNT_TOKEN = previous;
      }
    }
  });
});

test('prometheus Alerting state is recognized', async () => {
  await withExampleProfile(async () => {
    const result = await pollGrafana(
      process.cwd(),
      { grafanaCursor: null },
      {
        mcpCall: async () => ({
          data: {
            alerts: [
              {
                labels: { alertname: 'CadenceAudit', severity: 'info', app: 'example-app' },
                state: 'Alerting',
                fingerprint: 'cadence',
              },
            ],
          },
        }),
      },
    );
    assert.deepEqual(result.skippedTickets, ['info:CadenceAudit']);
  });
});

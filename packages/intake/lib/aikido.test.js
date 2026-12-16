import assert from 'node:assert/strict';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { clearConfigCache } from '@fedor/core';
import {
  aikidoCredentials,
  aikidoScope,
  buildAikidoTicketBody,
  groupInRepo,
  openIssueGroupsUrl,
  pollAikido,
} from './aikido.js';

const profileDir = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../../../templates/examples/zetique',
);

test('zetique profile enables aikido for the crm repo', () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  process.env.FEDOR_CONFIG_DIR = profileDir;
  clearConfigCache();
  try {
    const scope = aikidoScope('/tmp/zetique-crm');
    assert.equal(scope.enabled, true);
    assert.equal(scope.repoName, 'zetique-crm');
    assert.deepEqual(scope.severities, ['critical', 'high']);
  } finally {
    if (saved === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = saved;
    clearConfigCache();
  }
});

test('credentials come from AIKIDO_CLIENT_ID and AIKIDO_CLIENT_SECRET', () => {
  const savedId = process.env.AIKIDO_CLIENT_ID;
  const savedSecret = process.env.AIKIDO_CLIENT_SECRET;
  delete process.env.INTAKE_AIKIDO_CLIENT_ID;
  delete process.env.INTAKE_AIKIDO_CLIENT_SECRET;
  delete process.env.AIKIDO_CLIENT_ID;
  delete process.env.AIKIDO_CLIENT_SECRET;
  assert.equal(aikidoCredentials(), null);
  process.env.AIKIDO_CLIENT_ID = 'client';
  process.env.AIKIDO_CLIENT_SECRET = 'secret';
  assert.deepEqual(aikidoCredentials(), { clientId: 'client', clientSecret: 'secret' });
  if (savedId === undefined) delete process.env.AIKIDO_CLIENT_ID;
  else process.env.AIKIDO_CLIENT_ID = savedId;
  if (savedSecret === undefined) delete process.env.AIKIDO_CLIENT_SECRET;
  else process.env.AIKIDO_CLIENT_SECRET = savedSecret;
});

test('leaked secret findings do not copy the description', () => {
  const body = buildAikidoTicketBody(
    {
      id: 9,
      type: 'leaked_secret',
      severity: 'critical',
      description: 'aws_secret=SHOULD_NOT_APPEAR',
      how_to_fix: 'paste the key',
      locations: [{ type: 'code_repo', name: 'zetique-crm' }],
    },
    { repoName: 'zetique-crm', baseUrl: 'https://app.aikido.dev/api/public/v1' },
  );
  assert.equal(body.includes('SHOULD_NOT_APPEAR'), false);
  assert.match(body, /redacted/);
  assert.match(body, /Issue group:\*\* 9/);
});

test('open groups are filtered by repo name', () => {
  assert.equal(
    groupInRepo({ locations: [{ type: 'code_repo', name: 'zetique-crm' }] }, 'zetique-crm'),
    true,
  );
  assert.equal(
    groupInRepo({ locations: [{ type: 'code_repo', name: 'other' }] }, 'zetique-crm'),
    false,
  );
});

test('poll lists open issue groups and opens a review issue for critical findings', async () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  process.env.FEDOR_CONFIG_DIR = profileDir;
  clearConfigCache();
  const calls = [];
  /** @type {Array<{ source: string, externalId: string, ship: string, withGo: boolean }>} */
  const tickets = [];
  try {
    const result = await pollAikido(
      '/tmp/zetique-crm',
      { externalToIssue: {} },
      {
        credentials: { clientId: 'client', clientSecret: 'secret' },
        fetchImpl: async (url, init) => {
          calls.push({ url, authorization: init.headers.Authorization });
          if (String(url).endsWith('/api/oauth/token')) {
            assert.equal(init.method, 'POST');
            assert.match(init.body, /client_credentials/);
            return { json: { access_token: 'access-token', token_type: 'bearer' } };
          }
          assert.match(String(url), /\/open-issue-groups/);
          assert.match(String(url), /filter_code_repo_name=zetique-crm/);
          assert.match(String(url), /filter_status=open/);
          assert.equal(init.headers.Authorization, 'Bearer access-token');
          return {
            json: [
              {
                id: 24,
                title: 'Prototype pollution',
                type: 'open_source',
                severity: 'critical',
                group_status: 'new',
                description: 'A library is vulnerable',
                how_to_fix: 'Upgrade the package',
                locations: [{ type: 'code_repo', name: 'zetique-crm' }],
                related_cve_ids: ['CVE-2024-0001'],
              },
              {
                id: 25,
                title: 'Low noise',
                type: 'sast',
                severity: 'low',
                locations: [{ type: 'code_repo', name: 'zetique-crm' }],
              },
              {
                id: 26,
                title: 'Other repo',
                type: 'sast',
                severity: 'high',
                locations: [{ type: 'code_repo', name: 'other' }],
              },
            ],
            headers: { 'x-has-next-page': 'false' },
          };
        },
        upsert: (_root, _state, ticket) => {
          tickets.push(ticket);
          return { action: 'created', issue: 41 };
        },
      },
    );
    assert.equal(calls.length, 2);
    assert.match(calls[0].authorization, /^Basic /);
    assert.equal(
      openIssueGroupsUrl('https://app.aikido.dev/api/public/v1', 'zetique-crm', 0).includes(
        'page=0',
      ),
      true,
    );
    assert.deepEqual(result.created, [41]);
    assert.equal(tickets.length, 1);
    assert.equal(tickets[0].source, 'aikido');
    assert.equal(tickets[0].externalId, '24');
    assert.equal(tickets[0].ship, 'review');
    assert.equal(tickets[0].withGo, true);
    assert.ok(result.skippedTickets.includes('low:25'));
    assert.ok(result.skippedTickets.includes('scope:26'));
  } finally {
    if (saved === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = saved;
    clearConfigCache();
  }
});

test('poll skips when the client secret is unset', async () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  const savedId = process.env.AIKIDO_CLIENT_ID;
  const savedSecret = process.env.AIKIDO_CLIENT_SECRET;
  process.env.FEDOR_CONFIG_DIR = profileDir;
  delete process.env.AIKIDO_CLIENT_ID;
  delete process.env.AIKIDO_CLIENT_SECRET;
  delete process.env.INTAKE_AIKIDO_CLIENT_ID;
  delete process.env.INTAKE_AIKIDO_CLIENT_SECRET;
  clearConfigCache();
  try {
    const result = await pollAikido('/tmp/zetique-crm', { externalToIssue: {} });
    assert.equal(result.skipped, 'AIKIDO_CLIENT_ID and AIKIDO_CLIENT_SECRET are not set');
    assert.deepEqual(result.created, []);
  } finally {
    if (saved === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = saved;
    if (savedId === undefined) delete process.env.AIKIDO_CLIENT_ID;
    else process.env.AIKIDO_CLIENT_ID = savedId;
    if (savedSecret === undefined) delete process.env.AIKIDO_CLIENT_SECRET;
    else process.env.AIKIDO_CLIENT_SECRET = savedSecret;
    clearConfigCache();
  }
});

import assert from 'node:assert/strict';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { clearConfigCache } from '@fedor/core';
import {
  aikidoListArgs,
  aikidoScope,
  buildAikidoTicketBody,
  issueInRepo,
  pollAikido,
} from './aikido.js';
import { McpAuthError } from './mcp.js';

const profileDir = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../../../templates/examples/example',
);

test('example profile enables aikido for the target repo', () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  process.env.FEDOR_CONFIG_DIR = profileDir;
  clearConfigCache();
  try {
    const scope = aikidoScope('/tmp/example-app');
    assert.equal(scope.enabled, true);
    assert.equal(scope.server, 'aikido');
    assert.equal(scope.repoName, 'example-app');
    assert.deepEqual(scope.severities, ['critical', 'high']);
    assert.deepEqual(aikidoListArgs(scope, 0), {
      repo_name: 'example-app',
      severity: ['critical', 'high'],
    });
    assert.equal(aikidoListArgs(scope, 1).page, 1);
  } finally {
    if (saved === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = saved;
    clearConfigCache();
  }
});

test('leaked secret findings do not copy the description', () => {
  const body = buildAikidoTicketBody(
    {
      issue_id: '9',
      issue_type: 'leaked_secret',
      issue_severity_label: 'critical',
      issue_title: 'Generic API key',
      issue_remediation: 'secret=SHOULD_NOT_APPEAR',
      location: { type: 'repository', name: 'example-app', branch_name: 'main' },
    },
    { repoName: 'example-app' },
  );
  assert.equal(body.includes('SHOULD_NOT_APPEAR'), false);
  assert.match(body, /redacted/);
  assert.match(body, /aikido-issues/);
  assert.match(body, /ID:\*\* 9/);
});

test('a finding is in scope when its location names the repo', () => {
  assert.equal(
    issueInRepo({ location: { type: 'repository', name: 'example-app' } }, 'example-app'),
    true,
  );
  assert.equal(
    issueInRepo({ location: { type: 'repository', name: 'other' } }, 'example-app'),
    false,
  );
});

test('poll lists findings through aikido_issues_list and opens a review issue', async () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  process.env.FEDOR_CONFIG_DIR = profileDir;
  clearConfigCache();
  /** @type {Array<{ server: string, tool: string, args: object }>} */
  const calls = [];
  /** @type {Array<{ source: string, externalId: string, ship: string, withGo: boolean }>} */
  const tickets = [];
  const page = Array.from({ length: 25 }, (_, index) => ({
    issue_id: String(100 + index),
    issue_title: 'Noise',
    issue_type: 'sast',
    issue_severity_label: 'low',
    location: { type: 'repository', name: 'example-app' },
  }));
  page[0] = {
    issue_id: '24',
    issue_title: 'Prototype pollution',
    issue_type: 'open_source',
    issue_severity_label: 'critical',
    issue_remediation: 'Upgrade the package',
    issue_link: 'https://app.aikido.dev/issues/24',
    location: { type: 'repository', name: 'example-app', branch_name: 'main' },
  };
  try {
    const result = await pollAikido(
      '/tmp/example-app',
      { externalToIssue: {} },
      {
        mcpCall: async (server, tool, args) => {
          calls.push({ server, tool, args });
          if (args.page === 1) {
            return [
              {
                issue_id: '26',
                issue_title: 'Other repo',
                issue_type: 'sast',
                issue_severity_label: 'high',
                location: { type: 'repository', name: 'other' },
              },
            ];
          }
          return page;
        },
        upsert: (_root, _state, ticket) => {
          tickets.push(ticket);
          return { action: 'created', issue: 41 };
        },
      },
    );
    assert.equal(calls.length, 2);
    assert.equal(calls[0].server, 'aikido');
    assert.equal(calls[0].tool, 'aikido_issues_list');
    assert.deepEqual(calls[0].args, {
      repo_name: 'example-app',
      severity: ['critical', 'high'],
    });
    assert.equal(calls[1].args.page, 1);
    assert.deepEqual(result.created, [41]);
    assert.equal(tickets.length, 1);
    assert.equal(tickets[0].source, 'aikido');
    assert.equal(tickets[0].externalId, '24');
    assert.equal(tickets[0].ship, 'review');
    assert.equal(tickets[0].withGo, true);
    assert.ok(result.skippedTickets.includes('low:101'));
    assert.ok(result.skippedTickets.includes('scope:26'));
  } finally {
    if (saved === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = saved;
    clearConfigCache();
  }
});

test('poll skips when the aikido MCP server is not signed in', async () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  process.env.FEDOR_CONFIG_DIR = profileDir;
  clearConfigCache();
  try {
    const result = await pollAikido(
      '/tmp/example-app',
      { externalToIssue: {} },
      {
        mcpCall: async () => {
          throw new McpAuthError('aikido');
        },
      },
    );
    assert.match(result.skipped, /aikido/);
    assert.deepEqual(result.created, []);
  } finally {
    if (saved === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = saved;
    clearConfigCache();
  }
});

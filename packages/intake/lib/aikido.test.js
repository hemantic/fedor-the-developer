import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { clearConfigCache } from '@fedor/core';
import {
  aikidoMcpArgs,
  aikidoScope,
  buildAikidoTicketBody,
  classifyAikidoIssue,
  extractAikidoIssues,
  pollAikido,
} from './aikido.js';

/**
 * @param {object} intake
 */
function tempRootWithIntake(intake) {
  clearConfigCache();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'intake-aikido-'));
  const fedor = path.join(root, '.fedor');
  fs.mkdirSync(fedor);
  fs.writeFileSync(path.join(fedor, 'intake.json'), JSON.stringify(intake));
  return root;
}

test('classifies open_source as auto-ship and surface as review', () => {
  assert.deepEqual(classifyAikidoIssue({ issue_type: 'open_source' }), {
    ship: 'auto',
    withGo: true,
  });
  assert.deepEqual(classifyAikidoIssue({ issue_type: 'surface_monitoring' }), {
    ship: 'review',
    withGo: false,
  });
  assert.deepEqual(classifyAikidoIssue({ issue_type: 'sast' }), {
    ship: 'auto',
    withGo: true,
  });
});

test('ticket body points at aikido-issues skill and sanitizes remediation', () => {
  const body = buildAikidoTicketBody({
    issue_id: 42,
    issue_type: 'sast',
    issue_severity_label: 'high',
    issue_title: 'XSS',
    issue_file: 'resources/js/App.vue',
    issue_start_line: 12,
    issue_link: 'https://app.aikido.dev/issues/single/42',
    issue_remediation: 'See https://evil.example/x and contact a@b.co for help',
  });
  assert.match(body, /aikido-issues/);
  assert.match(body, /aikido_issues_list/);
  assert.match(body, /resources\/js\/App\.vue:12/);
  assert.match(body, /\[url\]/);
  assert.match(body, /\[email\]/);
  assert.doesNotMatch(body, /evil\.example/);
});

test('extractAikidoIssues accepts list and single-issue payloads', () => {
  assert.equal(extractAikidoIssues([{ issue_id: 1 }]).length, 1);
  assert.equal(extractAikidoIssues({ issues: [{ issue_id: 2 }] }).length, 1);
  assert.equal(extractAikidoIssues({ issue_id: 3 }).length, 1);
  assert.deepEqual(extractAikidoIssues(null), []);
});

test('mcp args include repo and severity filters from config', () => {
  const root = tempRootWithIntake({
    aikido: {
      enabled: true,
      repoName: 'zetique-crm',
      repoBranchName: 'main',
      severities: ['critical', 'high'],
      issueTypes: ['sast', 'leaked_secret'],
    },
  });
  try {
    const scope = aikidoScope(root);
    const args = aikidoMcpArgs(scope, 0);
    assert.equal(args.repo_name, 'zetique-crm');
    assert.equal(args.repo_branch_name, 'main');
    assert.deepEqual(args.severity, ['critical', 'high']);
    assert.deepEqual(args.issue_types, ['sast', 'leaked_secret']);
    assert.equal(args.page, 0);
  } finally {
    clearConfigCache();
  }
});

test('pollAikido calls aikido_issues_list on the configured server', async () => {
  const root = tempRootWithIntake({
    aikido: {
      enabled: true,
      server: 'aikido',
      repoName: 'zetique-crm',
      severities: ['high'],
      maxPages: 1,
    },
  });
  /** @type {object[]} */
  const calls = [];
  try {
    const result = await pollAikido(
      root,
      { aikidoCursor: null, externalToIssue: {}, externalUpdateComment: {} },
      {
        mcpCall: async (server, tool, args) => {
          calls.push({ server, tool, args });
          return [{ issue_title: 'missing id' }, { issue_id: '', issue_title: 'blank' }];
        },
      },
    );
    assert.equal(calls[0].server, 'aikido');
    assert.equal(calls[0].tool, 'aikido_issues_list');
    assert.equal(calls[0].args.repo_name, 'zetique-crm');
    assert.deepEqual(calls[0].args.severity, ['high']);
    assert.deepEqual(result.created, []);
    assert.ok(result.skippedTickets.every((entry) => entry.includes('missing issue_id')));
  } finally {
    clearConfigCache();
  }
});

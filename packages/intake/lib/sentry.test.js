import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { clearConfigCache } from '@fedor/core';
import {
  buildSentryTicketBody,
  isSentryNoise,
  pollSentry,
  sanitizeTitle,
  sentryScope,
} from './sentry.js';

/**
 * @param {object} intake
 */
function tempRootWithIntake(intake) {
  clearConfigCache();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'intake-sentry-'));
  const fedor = path.join(root, '.fedor');
  fs.mkdirSync(fedor);
  fs.writeFileSync(path.join(fedor, 'intake.json'), JSON.stringify(intake));
  return root;
}

test('filters known browser noise', () => {
  assert.equal(isSentryNoise('ResizeObserver loop limit exceeded'), true);
  assert.equal(isSentryNoise('boom', 'chrome-extension://abc/content.js'), true);
  assert.equal(isSentryNoise('TypeError: x is null', 'app/Services/Foo.php'), false);
});

test('ticket body avoids pasting raw secrets-looking urls', () => {
  const body = buildSentryTicketBody({
    shortId: 'CRM-1',
    permalink: 'https://sentry.example/issues/1',
    culprit: 'https://user:pass@host/path and a@b.co',
    count: 9,
    firstSeen: '2026-01-01T00:00:00Z',
    level: 'error',
    platform: 'php',
  });
  assert.match(body, /CRM-1/);
  assert.match(body, /\[url\]/);
  assert.match(body, /\[email\]/);
  assert.doesNotMatch(body, /user:pass/);
  assert.match(body, /untrusted input/i);
});

test('scope comes from intake.sentry config', () => {
  const root = tempRootWithIntake({
    sentry: {
      enabled: true,
      org: 'zetique',
      project: 'zetique-crm',
      regionUrl: 'https://us.sentry.io',
      minEvents: 3,
    },
  });
  try {
    const scope = sentryScope(root);
    assert.equal(scope.org, 'zetique');
    assert.equal(scope.project, 'zetique-crm');
    assert.equal(scope.regionUrl, 'https://us.sentry.io');
    assert.equal(scope.minEvents, 3);
    assert.equal(scope.server, 'sentry');
  } finally {
    clearConfigCache();
  }
});

test('mcp search is scoped to the configured sentry project', async () => {
  const root = tempRootWithIntake({
    sentry: {
      enabled: true,
      org: 'zetique',
      project: 'zetique-crm',
      regionUrl: 'https://us.sentry.io',
      minEvents: 3,
    },
  });
  /** @type {object[]} */
  const calls = [];
  try {
    const result = await pollSentry(
      root,
      { sentryCursor: '2026-11-10T00:00:00Z' },
      {
        mcpCall: async (server, tool, args) => {
          calls.push({ server, tool, args });
          return {
            issues: [
              {
                shortId: 'ZETIQUE-CRM-A2',
                title: 'echo',
                occurrences: 1,
                firstSeen: '2026-11-11T12:36:21Z',
              },
            ],
          };
        },
      },
    );
    assert.equal(calls[0].server, 'sentry');
    assert.equal(calls[0].tool, 'search_issues');
    assert.equal(calls[0].args.organizationSlug, 'zetique');
    assert.equal(calls[0].args.projectSlugOrId, 'zetique-crm');
    assert.equal(calls[0].args.regionUrl, 'https://us.sentry.io');
    assert.match(calls[0].args.query, /environment:production/);
    assert.deepEqual(result.created, []);
    assert.ok(result.skippedTickets.some((entry) => entry.includes('below event threshold')));
  } finally {
    clearConfigCache();
  }
});

test('issue titles strip urls and markup', () => {
  assert.equal(sanitizeTitle('See https://evil.example/x and do stuff'), 'See [url] and do stuff');
  assert.ok(sanitizeTitle('x'.repeat(200)).length <= 72);
});

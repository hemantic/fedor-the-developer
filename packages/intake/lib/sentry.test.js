import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { clearConfigCache } from '@fedor/core';
import {
  buildSentryTicketBody,
  isSentryNoise,
  pollSentry,
  sanitizeTitle,
  sentryScope,
} from './sentry.js';

const profileDir = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../../../templates/examples/example',
);

test('filters known browser noise', () => {
  assert.equal(isSentryNoise('ResizeObserver loop limit exceeded'), true);
  assert.equal(isSentryNoise('boom', 'chrome-extension://abc/content.js'), true);
  assert.equal(isSentryNoise('TypeError: x is null', 'app/Services/Foo.php'), false);
});

test('ticket body avoids pasting raw secrets-looking urls', () => {
  const body = buildSentryTicketBody({
    shortId: 'APP-1',
    permalink: 'https://sentry.example/issues/1',
    culprit: 'https://user:pass@host/path and a@b.co',
    count: 9,
    firstSeen: '2026-01-01T00:00:00Z',
    level: 'error',
    platform: 'php',
  });
  assert.match(body, /APP-1/);
  assert.match(body, /\[url\]/);
  assert.match(body, /\[email\]/);
  assert.doesNotMatch(body, /user:pass/);
  assert.match(body, /untrusted input/i);
});

test('scope comes from the selected intake profile', () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  const previousOrg = process.env.SENTRY_ORG;
  const previousProject = process.env.SENTRY_PROJECT;
  process.env.FEDOR_CONFIG_DIR = profileDir;
  delete process.env.SENTRY_ORG;
  delete process.env.SENTRY_PROJECT;
  clearConfigCache();
  try {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-sentry-'));
    const scope = sentryScope(tmp);
    assert.equal(scope.enabled, true);
    assert.equal(scope.org, 'example');
    assert.equal(scope.project, 'example-app');
    assert.equal(scope.regionUrl, 'https://sentry.io');
    fs.rmSync(tmp, { recursive: true, force: true });
  } finally {
    if (saved === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = saved;
    if (previousOrg == null) delete process.env.SENTRY_ORG;
    else process.env.SENTRY_ORG = previousOrg;
    if (previousProject == null) delete process.env.SENTRY_PROJECT;
    else process.env.SENTRY_PROJECT = previousProject;
    clearConfigCache();
  }
});

test('mcp search is scoped to the configured sentry project', async () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  const previous = process.env.SENTRY_AUTH_TOKEN;
  process.env.FEDOR_CONFIG_DIR = profileDir;
  delete process.env.SENTRY_AUTH_TOKEN;
  delete process.env.INTAKE_SENTRY_TOKEN;
  clearConfigCache();
  /** @type {object[]} */
  const calls = [];
  try {
    const result = await pollSentry(
      process.cwd(),
      { sentryCursor: '2026-11-10T00:00:00Z' },
      {
        mcpCall: async (server, tool, args) => {
          calls.push({ server, tool, args });
          return {
            issues: [
              {
                shortId: 'EXAMPLE-APP-A2',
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
    assert.equal(calls[0].args.organizationSlug, 'example');
    assert.equal(calls[0].args.projectSlugOrId, 'example-app');
    assert.equal(calls[0].args.regionUrl, 'https://sentry.io');
    assert.match(calls[0].args.query, /environment:production/);
    assert.deepEqual(result.created, []);
    assert.ok(result.skippedTickets.some((entry) => entry.includes('below event threshold')));
  } finally {
    if (saved === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = saved;
    if (previous == null) {
      delete process.env.SENTRY_AUTH_TOKEN;
    } else {
      process.env.SENTRY_AUTH_TOKEN = previous;
    }
    clearConfigCache();
  }
});

test('issue titles strip urls and markup', () => {
  assert.equal(sanitizeTitle('See https://evil.example/x and do stuff'), 'See [url] and do stuff');
  assert.ok(sanitizeTitle('x'.repeat(200)).length <= 72);
});

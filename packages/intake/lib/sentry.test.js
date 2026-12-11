import assert from 'node:assert/strict';
import test from 'node:test';
import {
  buildSentryTicketBody,
  isSentryNoise,
  pollSentry,
  sanitizeTitle,
  sentryScope,
} from './sentry.js';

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

test('scope defaults to the zetique crm project', () => {
  const previousOrg = process.env.SENTRY_ORG;
  const previousProject = process.env.SENTRY_PROJECT;
  delete process.env.SENTRY_ORG;
  delete process.env.SENTRY_PROJECT;
  const scope = sentryScope();
  if (previousOrg == null) {
    delete process.env.SENTRY_ORG;
  } else {
    process.env.SENTRY_ORG = previousOrg;
  }
  if (previousProject == null) {
    delete process.env.SENTRY_PROJECT;
  } else {
    process.env.SENTRY_PROJECT = previousProject;
  }
  assert.equal(scope.org, 'zetique');
  assert.equal(scope.project, 'zetique-crm');
  assert.equal(scope.regionUrl, 'https://us.sentry.io');
});

test('mcp search is scoped to the configured sentry project', async () => {
  const previous = process.env.SENTRY_AUTH_TOKEN;
  delete process.env.SENTRY_AUTH_TOKEN;
  delete process.env.INTAKE_SENTRY_TOKEN;
  /** @type {object[]} */
  const calls = [];
  const result = await pollSentry(
    process.cwd(),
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
  if (previous == null) {
    delete process.env.SENTRY_AUTH_TOKEN;
  } else {
    process.env.SENTRY_AUTH_TOKEN = previous;
  }
  assert.equal(calls[0].server, 'sentry');
  assert.equal(calls[0].tool, 'search_issues');
  assert.equal(calls[0].args.organizationSlug, 'zetique');
  assert.equal(calls[0].args.projectSlugOrId, 'zetique-crm');
  assert.equal(calls[0].args.regionUrl, 'https://us.sentry.io');
  assert.match(calls[0].args.query, /environment:production/);
  assert.deepEqual(result.created, []);
  assert.ok(result.skippedTickets.some((entry) => entry.includes('below event threshold')));
});

test('issue titles strip urls and markup', () => {
  assert.equal(sanitizeTitle('See https://evil.example/x and do stuff'), 'See [url] and do stuff');
  assert.ok(sanitizeTitle('x'.repeat(200)).length <= 72);
});

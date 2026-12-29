import assert from 'node:assert/strict';
import test from 'node:test';
import { clock, count, github, numbers, relative, short, span } from '../src/format.ts';

const now = Date.parse('2026-12-28T10:00:00Z');

test('a span uses its largest useful unit', () => {
  assert.deepEqual([5, 90, 7200, 3 * 86400].map(span), ['5s', '2m', '2h', '3d']);
});

test('a time is told beside now', () => {
  assert.equal(relative('2026-12-28T09:55:00Z', now), '5m ago');
  assert.equal(relative('2026-12-28T10:05:00Z', now), 'in 5m');
  assert.equal(relative(null, now), 'never');
  assert.match(clock(now), /^\d\d:\d\d:\d\d$/);
});

test('counts and commits are short', () => {
  assert.deepEqual(
    [count(1, 'place'), count(2, 'place'), count(2, 'needs you', 'need you')],
    ['1 place', '2 places', '2 need you'],
  );
  assert.deepEqual([short('0123456789'), short(undefined)], ['0123456', '']);
});

test('only a plain repository name makes a link', () => {
  assert.equal(github('owner/example-app', 'pull', 7), 'https://github.com/owner/example-app/pull/7');
  for (const name of ['', 'example-app', 'owner/app/../x', 'owner/app?x', '//evil.example/x']) {
    assert.equal(github(name, 'issues', 7), '');
  }
  assert.equal(github('owner/example-app', 'issues', Number.NaN), '');
});

test('numbers are added up over the labels that do not help', () => {
  const tokens = { name: 'dispatch_tokens_total', value: 600_000 };
  assert.deepEqual(
    numbers([
      { ...tokens, labels: { issue: '1', kind: 'input' } },
      { ...tokens, labels: { issue: '2', kind: 'input' } },
      { ...tokens, labels: {} },
      { name: 'dispatch_run_active_seconds_total', labels: { stage: 'plan' }, value: 7200 },
      { name: 'dispatch_unknown_to_the_page', labels: {}, value: 1 },
    ]),
    [
      { label: 'Agent time', value: '2h' },
      { label: 'Tokens, input', value: '1.2M' },
      { label: 'Tokens, unknown', value: '600K' },
    ],
  );
});

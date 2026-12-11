import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';

const tickSrc = fs.readFileSync(
  path.join(path.dirname(fileURLToPath(import.meta.url)), 'tick.js'),
  'utf8',
);

test('successful publish does not spawn the codex reviewer', () => {
  const start = tickSrc.indexOf('async function applyPublish');
  assert.ok(start >= 0);
  const end = tickSrc.indexOf('async function applyPublish', start + 1);
  const nextFn = tickSrc.indexOf('\nfunction applyCiWatchdog', start);
  const block = tickSrc.slice(start, nextFn > start ? nextFn : end > start ? end : start + 4000);
  assert.equal(block.includes('maybeSpawnReviewer'), false);
});

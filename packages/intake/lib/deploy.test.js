import assert from 'node:assert/strict';
import test from 'node:test';
import { deployTrainOk } from './deploy.js';

test('empty commit list keeps the train moving only when history was read', () => {
  assert.deepEqual(deployTrainOk([], []), { ok: true, reason: null });
});

test('unknown commits stop the train', () => {
  const result = deployTrainOk(
    ['aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'],
    ['bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'],
  );
  assert.equal(result.ok, false);
  assert.match(result.reason, /deploy train stopped/);
});

test('recorded auto-shipped SHAs keep the train moving', () => {
  const sha = 'cccccccccccccccccccccccccccccccccccccccc';
  assert.equal(deployTrainOk([sha], [sha]).ok, true);
  assert.equal(deployTrainOk([sha], [sha.slice(0, 12)]).ok, true);
});

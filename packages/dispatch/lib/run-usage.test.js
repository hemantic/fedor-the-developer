import assert from 'node:assert/strict';
import test from 'node:test';
import { extractUsage } from './run-usage.js';

test('extractUsage reads common SDK shapes', () => {
  assert.deepEqual(extractUsage({ usage: { inputTokens: 3, outputTokens: 4 } }), {
    input: 3,
    output: 4,
  });
  assert.deepEqual(extractUsage({ usage: { prompt_tokens: 1, completion_tokens: 2 } }), {
    input: 1,
    output: 2,
  });
  assert.equal(extractUsage({ status: 'finished' }), null);
  assert.equal(extractUsage(null), null);
});

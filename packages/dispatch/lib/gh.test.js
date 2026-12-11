import assert from 'node:assert/strict';
import test from 'node:test';
import { ghFailureIsRetryable, labelEditArgs, labelIsMissingError } from './gh.js';

test('GitHub 5xx, rate limit, and timeouts are retried', () => {
  assert.equal(ghFailureIsRetryable({ stderr: 'HTTP 500: internal error' }), true);
  assert.equal(ghFailureIsRetryable({ stderr: 'HTTP 404: Not Found' }), false);
  assert.equal(ghFailureIsRetryable({ stderr: 'You have exceeded a secondary rate limit' }), true);
  assert.equal(ghFailureIsRetryable({ errorCode: 'ETIMEDOUT' }), true);
  assert.equal(ghFailureIsRetryable({ signal: 'SIGTERM' }), true);
  assert.equal(ghFailureIsRetryable({ stderr: 'validation failed' }), false);
});

test('a no-op label transition issues no command', () => {
  assert.deepEqual(labelEditArgs([], []), []);
});

test('labels are added and removed in one edit', () => {
  assert.deepEqual(labelEditArgs(['3. review'], ['1. claimed', 'go']), [
    '--add-label',
    '3. review',
    '--remove-label',
    '1. claimed,go',
  ]);
});

test('only an unresolvable label falls back to per-label edits', () => {
  assert.equal(labelIsMissingError("'3. review' not found"), true);
  assert.equal(labelIsMissingError('could not resolve to a Label'), true);
  assert.equal(labelIsMissingError('HTTP 503 Service Unavailable'), false);
  assert.equal(labelIsMissingError('API rate limit exceeded'), false);
  assert.equal(labelIsMissingError(undefined), false);
});

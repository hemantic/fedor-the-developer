import assert from 'node:assert/strict';
import test from 'node:test';
import { formatSummary } from './summary.js';

test('formatSummary renders today yesterday and needs-you', () => {
  const text = formatSummary({
    today: {
      claimed: 1,
      reviewed: 2,
      landed: 0,
      needsYou: 1,
      ciFailureClasses: { own: 1 },
    },
    yesterday: {
      claimed: 0,
      reviewed: 0,
      landed: 3,
      needsYou: 0,
      ciFailureClasses: {},
    },
    needsYou: [{ issue: 12, phase: 'needs_input', waiting: 'you' }],
  });
  assert.match(text, /## Today/);
  assert.match(text, /claimed: 1/);
  assert.match(text, /landed: 3/);
  assert.match(text, /#12/);
  assert.match(text, /own=1/);
});

import assert from 'node:assert/strict';
import test from 'node:test';
import { intakeMarker, parseIntakeMarker } from './labels.js';

test('intake markers round-trip', () => {
  const marker = intakeMarker('sentry', 'CRM-12A');
  assert.equal(marker, '<!-- intake:sentry:CRM-12A -->');
  assert.deepEqual(parseIntakeMarker(`hello\n${marker}\n`), { source: 'sentry', id: 'CRM-12A' });
  assert.equal(parseIntakeMarker('no marker'), null);
});

import assert from 'node:assert/strict';
import test from 'node:test';
import {
  DISPATCH_STATUS_MARKER,
  formatStatusCommentBody,
  shouldUpsertStatusComment,
} from './status-comment.js';
import { slotWaiting } from './status.js';

test('status comment body includes marker and phase', () => {
  const body = formatStatusCommentBody(
    { phase: 'awaiting_ci', resumesUsed: 2, owner: 'sdk' },
    { waiting: 'CI', failureClass: 'own' },
  );
  assert.match(body, new RegExp(DISPATCH_STATUS_MARKER));
  assert.match(body, /awaiting_ci/);
  assert.match(body, /CI resumes:\*\* 2/);
  assert.match(body, /Prepush resumes:\*\* 0/);
  assert.match(body, /own/);
});

test('a quality_exhausted block tells the operator to retry or start a new batch', () => {
  /** @type {import('./registry.js').Slot} */
  const slot = {
    issue: 12,
    phase: 'blocked',
    owner: 'sdk',
    branch: '12-task',
    worktree: '/tmp/12',
    parkClass: 'quality_exhausted',
  };
  assert.equal(slotWaiting(slot, null), 'you, /retry or /new batch');
  const body = formatStatusCommentBody(slot, {});
  assert.match(body, /\/retry or \/new batch/);
  assert.equal(slotWaiting({ ...slot, parkClass: undefined }, null), 'you, /retry or add go');
});

test('status comment throttles unless phase changed', () => {
  const now = Date.parse('2026-11-12T00:00:00Z');
  const slot = { statusCommentAt: new Date(now - 10_000).toISOString() };
  assert.equal(shouldUpsertStatusComment(slot, { now, phaseChanged: false }), false);
  assert.equal(shouldUpsertStatusComment(slot, { now, phaseChanged: true }), true);
  assert.equal(shouldUpsertStatusComment(slot, { now: now + 61_000, phaseChanged: false }), true);
});

test('status comment refreshes when merge queue state changes', () => {
  const now = Date.parse('2026-11-12T00:00:00Z');
  const slot = { statusCommentAt: new Date(now - 10_000).toISOString() };
  assert.equal(
    shouldUpsertStatusComment(slot, { now, phaseChanged: false, mergeQueueChanged: true }),
    true,
  );
});

test('review status comment explains merge queue when green and not queued', () => {
  const body = formatStatusCommentBody(
    { phase: 'review', issue: 1, owner: 'sdk' },
    { mergeQueueView: { state: 'off_train' } },
  );
  assert.match(body, /add `land`/);
});

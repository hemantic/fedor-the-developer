import assert from 'node:assert/strict';
import test from 'node:test';
import {
  DISPATCH_PHASE_LABELS,
  LABEL_CLAIMED,
  LABEL_PLAN,
  LABEL_READY,
  LABEL_RENAMES,
  LABEL_REVIEW,
  labelsForPhase,
  labelsToRemoveForPhase,
  phaseLabelsToClear,
  skipsPlan,
} from './labels.js';

test('dispatcher labels are numbered without a dispatch prefix', () => {
  assert.deepEqual(DISPATCH_PHASE_LABELS, ['1. claimed', '2. plan', '3. review']);
  assert.equal(LABEL_READY, '4. ready');
  assert.equal(DISPATCH_PHASE_LABELS.includes(LABEL_READY), false);
});

test('a task skips planning unless plan-required is set', () => {
  assert.equal(skipsPlan([]), true);
  assert.equal(skipsPlan(['go']), true);
  assert.equal(skipsPlan(['go', 'plan-required']), false);
  assert.equal(skipsPlan(['go'], true), false);
});

test('each phase has one managed label and drops approved outside approval', () => {
  assert.deepEqual(labelsForPhase('implement'), ['1. claimed']);
  assert.deepEqual(labelsForPhase('awaiting_ci'), ['1. claimed']);
  assert.deepEqual(labelsForPhase('landing'), ['3. review']);
  assert.deepEqual(labelsForPhase('needs_input'), ['needs-input']);
  assert.deepEqual(labelsForPhase('blocked'), ['blocked']);
  assert.equal(labelsToRemoveForPhase('awaiting_approve').includes('approved'), false);
  assert.equal(labelsToRemoveForPhase('review').includes('approved'), true);
  assert.equal(labelsToRemoveForPhase('review').includes('3. review'), false);
});

test('previous dispatcher label names rename in order', () => {
  assert.deepEqual(LABEL_RENAMES, [
    ['dispatch-claimed', LABEL_CLAIMED],
    ['dispatch-plan', LABEL_PLAN],
    ['dispatch-review', LABEL_REVIEW],
    ['ready', LABEL_READY],
  ]);
  assert.deepEqual(phaseLabelsToClear(), [
    '1. claimed',
    '2. plan',
    '3. review',
    'dispatch-claimed',
    'dispatch-plan',
    'dispatch-review',
  ]);
});

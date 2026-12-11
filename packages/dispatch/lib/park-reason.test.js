import assert from 'node:assert/strict';
import test from 'node:test';
import {
  classifyPark,
  detectSeriesDependency,
  formatQualityExhaustedBlockedReason,
  formatResumeBudgetExhaustedBlockedReason,
  formatResumeBudgetParkReason,
  isQualityOrBudgetParkClass,
  operatorRequestedNewBatch,
  parkClassForSpentPrompt,
  parkReasonConfidence,
} from './park-reason.js';

test('detectSeriesDependency finds cross-issue waits', () => {
  assert.deepEqual(detectSeriesDependency('Blocked on #784 landing first.'), {
    dependsOn: 784,
    label: 'Blocked on #784',
  });
  assert.equal(detectSeriesDependency('no series here'), null);
});

test('parkClassForSpentPrompt maps buckets', () => {
  assert.equal(parkClassForSpentPrompt('fix-ci'), 'quality_exhausted');
  assert.equal(parkClassForSpentPrompt('fix-prepush'), 'resume_budget_exhausted');
});

test('classifyPark prefers explicit parkClass', () => {
  const out = classifyPark({ parkClass: 'infra', reason: 'x' });
  assert.equal(out.parkClass, 'infra');
});

test('classifyPark infers quality from reason text', () => {
  const out = classifyPark({ reason: 'Quality failed: PHP tests.' });
  assert.equal(out.parkClass, 'quality_exhausted');
  assert.equal(out.parkDetail, 'ci');
});

test('classifyPark treats an asked-question outcome as agent_question', () => {
  const out = classifyPark({
    reason: 'The agent asked a question. Quality failed on the fixture — should I skip it?',
  });
  assert.equal(out.parkClass, 'agent_question');
  assert.equal(
    parkReasonConfidence(
      'The agent asked a question. Quality failed on the fixture — should I skip it?',
      out,
    ),
    'high',
  );
  const vague = classifyPark({ reason: 'Can you confirm the fiscal year?' });
  assert.equal(vague.parkClass, 'agent_question');
  assert.equal(parkReasonConfidence('Can you confirm the fiscal year?', vague), 'low');
});

test('formatResumeBudgetExhaustedBlockedReason names prepush and override commands', () => {
  const text = formatResumeBudgetExhaustedBlockedReason(
    'fix-prepush',
    { maxResumes: 4, prepushResumesUsed: 4, conflictResumesUsed: 0, resumesUsed: 0 },
    'prepush failed.',
  );
  assert.match(text, /prepush: 4\/4/);
  assert.match(text, /blocked this slot/i);
  assert.match(text, /\/retry/);
});

test('formatQualityExhaustedBlockedReason names the override commands', () => {
  const text = formatQualityExhaustedBlockedReason(
    { maxResumes: 4, resumesUsed: 4, ciLastChanceUsed: true },
    'Quality failed.',
  );
  assert.match(text, /blocked/i);
  assert.match(text, /last chance used: yes/);
  assert.match(text, /\/retry/);
  assert.match(text, /\/new batch/);
});

test('formatResumeBudgetParkReason includes bucket and last chance', () => {
  const text = formatResumeBudgetParkReason(
    'fix-ci',
    { maxResumes: 4, resumesUsed: 4, ciLastChanceUsed: true },
    'Quality failed.',
  );
  assert.match(text, /ci: 4\/4/);
  assert.match(text, /last chance used: yes/);
  assert.match(text, /\/retry/);
});

test('operatorRequestedNewBatch detects override', () => {
  assert.equal(operatorRequestedNewBatch([{ id: 1, body: '/new batch please' }]), true);
  assert.equal(operatorRequestedNewBatch([{ id: 1, body: 'just a note' }]), false);
});

test('parkReasonConfidence marks a vague operator label as low', () => {
  const closed = classifyPark({ reason: 'Pull request was closed without merge.' });
  assert.equal(parkReasonConfidence('Pull request was closed without merge.', closed), 'high');
  const vague = classifyPark({ reason: '' });
  assert.equal(vague.parkClass, 'operator');
  assert.equal(parkReasonConfidence('', vague), 'low');
});

test('isQualityOrBudgetParkClass', () => {
  assert.equal(isQualityOrBudgetParkClass('quality_exhausted'), true);
  assert.equal(isQualityOrBudgetParkClass('agent_question'), false);
});

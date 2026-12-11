import assert from 'node:assert/strict';
import test from 'node:test';
import {
  failedQualityCheckNames,
  implementFollowUp,
  operatorCommentAction,
  qualityGateState,
} from './pr-gate.js';

const lintFailed = {
  name: 'Lint',
  status: 'COMPLETED',
  conclusion: 'FAILURE',
  workflowName: 'Quality',
};
const checkFailed = {
  name: 'check',
  status: 'COMPLETED',
  conclusion: 'FAILURE',
  workflowName: 'Quality',
};
const checkGreen = {
  name: 'check',
  status: 'COMPLETED',
  conclusion: 'SUCCESS',
  workflowName: 'Quality',
};
const checkPending = {
  name: 'check',
  status: 'IN_PROGRESS',
  conclusion: null,
  workflowName: 'Quality',
};

test('red Quality / check is failed even when other jobs passed', () => {
  assert.equal(
    qualityGateState([
      {
        name: 'PHP tests and coverage',
        status: 'COMPLETED',
        conclusion: 'SUCCESS',
        workflowName: 'Quality',
      },
      lintFailed,
      checkFailed,
    ]),
    'failed',
  );
  assert.deepEqual(failedQualityCheckNames([lintFailed, checkFailed]), ['Lint', 'check']);
});

test('green Quality / check is green', () => {
  assert.equal(
    qualityGateState([
      checkGreen,
      { name: 'Lint', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
    ]),
    'green',
  );
});

test('a failed leaf job fails the gate even while check is still pending', () => {
  assert.equal(qualityGateState([checkPending, lintFailed]), 'failed');
});

test('cancelled Quality job stays pending while the workflow run is in flight and other jobs remain', () => {
  assert.equal(
    qualityGateState(
      [
        { name: 'Detect', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
        { name: 'Static', status: 'COMPLETED', conclusion: 'CANCELLED', workflowName: 'Quality' },
        { name: 'Tests / PHP', status: 'QUEUED', conclusion: null, workflowName: 'Quality' },
      ],
      { runStatus: 'queued' },
    ),
    'pending',
  );
});

test('cancelled Quality job stays pending without workflow status when other jobs remain', () => {
  assert.equal(
    qualityGateState([
      { name: 'Detect', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
      { name: 'Static', status: 'COMPLETED', conclusion: 'CANCELLED', workflowName: 'Quality' },
      { name: 'Tests / PHP', status: 'QUEUED', conclusion: null, workflowName: 'Quality' },
    ]),
    'pending',
  );
});

test('non-Quality checks alone are absent, never green', () => {
  assert.equal(
    qualityGateState([
      {
        name: 'Codacy Static Code Analysis',
        status: 'COMPLETED',
        conclusion: 'SUCCESS',
        workflowName: 'Codacy',
      },
    ]),
    'absent',
  );
});

test('Codacy with an empty workflowName does not keep the gate pending', () => {
  const leaves = [
    { name: 'Detect', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
    { name: 'Static', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
    { name: 'Analyse / PHP', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
    { name: 'Tests / PHP', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
    { name: 'JS', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
  ];
  assert.equal(
    qualityGateState([
      ...leaves,
      {
        name: 'Codacy Static Code Analysis',
        status: 'COMPLETED',
        conclusion: 'ACTION_REQUIRED',
        workflowName: '',
      },
    ]),
    'green',
  );
});

test('a leftover queued check aggregate yields to finished green leaves', () => {
  assert.equal(
    qualityGateState([
      { name: 'Detect', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
      { name: 'Static', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
      { name: 'JS', status: 'COMPLETED', conclusion: 'SUCCESS', workflowName: 'Quality' },
      { name: 'check', status: 'QUEUED', conclusion: null, workflowName: 'Quality' },
    ]),
    'green',
  );
});

test('a completed workflow run without success is failed', () => {
  assert.equal(
    qualityGateState([checkPending], { runStatus: 'completed', runConclusion: 'failure' }),
    'failed',
  );
});

test('missing checks are absent', () => {
  assert.equal(qualityGateState([]), 'absent');
  assert.equal(qualityGateState(null), 'absent');
});

test('an idle implement slot with no PR is resumed', () => {
  assert.equal(
    implementFollowUp({ phase: 'implement', runStatus: 'error', hasPr: false, gate: 'absent' }),
    'resume',
  );
});

test('a red PR is resumed after the SDK run stops', () => {
  assert.equal(
    implementFollowUp({ phase: 'implement', runStatus: 'error', hasPr: true, gate: 'failed' }),
    'resume',
  );
  assert.equal(
    implementFollowUp({ phase: 'review', runStatus: 'finished', hasPr: true, gate: 'failed' }),
    'resume',
  );
});

test('a running SDK run is not interrupted', () => {
  assert.equal(
    implementFollowUp({ phase: 'implement', runStatus: 'running', hasPr: true, gate: 'failed' }),
    'wait',
  );
});

test('operator comments in review are sent back to the agent', () => {
  assert.equal(
    operatorCommentAction({
      phase: 'review',
      runStatus: 'finished',
      hasAgent: true,
      commentCount: 1,
    }),
    'implement',
  );
  assert.equal(
    operatorCommentAction({
      phase: 'review',
      runStatus: 'running',
      hasAgent: true,
      commentCount: 1,
    }),
    'wait',
  );
  assert.equal(
    operatorCommentAction({
      phase: 'plan',
      runStatus: 'finished',
      hasAgent: true,
      commentCount: 1,
    }),
    'plan',
  );
});

test('pending checks wait, green checks move to review', () => {
  assert.equal(
    implementFollowUp({ phase: 'implement', runStatus: 'finished', hasPr: true, gate: 'pending' }),
    'wait',
  );
  assert.equal(
    implementFollowUp({ phase: 'implement', runStatus: 'error', hasPr: true, gate: 'green' }),
    'review',
  );
});

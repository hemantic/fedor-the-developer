import assert from 'node:assert/strict';
import test from 'node:test';
import { classifyQualityFailure, failureSignature } from './ci-fail.js';

test('completed run with no jobs is infra', () => {
  const result = classifyQualityFailure({
    run: { status: 'completed', conclusion: 'failure' },
    jobs: [],
  });
  assert.equal(result.class, 'infra');
});

test('startup/cancelled-only failures are infra', () => {
  const result = classifyQualityFailure({
    jobs: [
      { name: 'check', conclusion: 'CANCELLED' },
      { name: 'setup', conclusion: 'STARTUP_FAILURE' },
    ],
  });
  assert.equal(result.class, 'infra');
});

test('matching origin/main failures are inherited', () => {
  const result = classifyQualityFailure({
    jobs: [{ name: 'Lint', conclusion: 'FAILURE' }],
    baseRunJobs: [{ name: 'Lint', conclusion: 'FAILURE' }],
  });
  assert.equal(result.class, 'inherited');
  assert.deepEqual(result.failedChecks, ['Lint']);
});

test('leaf app failures are own', () => {
  const result = classifyQualityFailure({
    jobs: [{ name: 'PHP tests and coverage', conclusion: 'FAILURE' }],
    baseRunJobs: [{ name: 'Lint', conclusion: 'SUCCESS' }],
  });
  assert.equal(result.class, 'own');
});

test('container startup failure is infra even when the job name is a product check', () => {
  const result = classifyQualityFailure({
    jobs: [
      {
        name: 'Analyse / PHP',
        conclusion: 'FAILURE',
        steps: [
          { name: 'Set up job', conclusion: 'SUCCESS' },
          { name: 'Initialize containers', conclusion: 'FAILURE' },
          { name: 'Analyse PHP', conclusion: 'SKIPPED' },
        ],
      },
      {
        name: 'Static',
        conclusion: 'FAILURE',
        steps: [
          { name: 'Initialize containers', conclusion: 'FAILURE' },
          { name: 'Lint PHP', conclusion: 'SKIPPED' },
          { name: 'Static summary', conclusion: 'FAILURE' },
        ],
      },
    ],
  });
  assert.equal(result.class, 'infra');
  assert.match(result.summary, /Container startup/);
});

test('a product step failure stays own beside a container startup failure', () => {
  const result = classifyQualityFailure({
    jobs: [
      {
        name: 'JS',
        conclusion: 'FAILURE',
        steps: [{ name: 'Initialize containers', conclusion: 'FAILURE' }],
      },
      {
        name: 'Analyse / PHP',
        conclusion: 'FAILURE',
        steps: [
          { name: 'Initialize containers', conclusion: 'SUCCESS' },
          { name: 'Analyse PHP', conclusion: 'FAILURE' },
        ],
      },
    ],
  });
  assert.equal(result.class, 'own');
});

test('failure signatures are stable', () => {
  assert.equal(failureSignature(['Lint', 'check']), failureSignature(['check', 'Lint']));
});

import assert from 'node:assert/strict';
import test from 'node:test';
import { decide } from './decide.js';

/**
 * @param {Partial<import('./decide.js').Observations>} [overrides]
 * @returns {import('./decide.js').Observations}
 */
function obs(overrides = {}) {
  return {
    runStatus: 'finished',
    runTimedOut: false,
    launchInFlight: false,
    atCapacity: false,
    operatorComments: [],
    approved: false,
    retryRequested: false,
    landRequested: false,
    pullRequest: 'none',
    issueClosed: false,
    hasPr: true,
    gate: 'pending',
    conflicting: false,
    worktreeExists: true,
    provisionStatus: 'idle',
    provisionAlive: false,
    provisionAttempts: 0,
    provisionBlocked: false,
    provisionInfra: false,
    provisionError: '',
    provisionReady: true,
    agentNeedsInput: false,
    resumesUsed: 0,
    prepushResumesUsed: 0,
    conflictResumesUsed: 0,
    maxResumes: 4,
    ciLastChanceUsed: false,
    infraRunError: false,
    infraPaused: false,
    prClosedWithoutMerge: false,
    worktreeDirty: false,
    ciHoldExpired: false,
    outcome: null,
    failureClass: null,
    failedChecks: [],
    sameFailureSignature: false,
    ciWatchdogExpired: false,
    hasCommitsToPublish: false,
    infraRerunUsed: false,
    inheritedNotified: false,
    ...overrides,
  };
}

/**
 * @param {Partial<import('./registry.js').Slot>} [overrides]
 * @returns {import('./registry.js').Slot}
 */
function slot(overrides = {}) {
  return {
    issue: 1,
    branch: '1-task',
    worktree: '/tmp/1-task',
    phase: 'implement',
    owner: 'sdk',
    fast: true,
    ...overrides,
  };
}

/**
 * @param {import('./decide.js').Decision} decision
 */
function types(decision) {
  return decision.actions.map((action) => action.type);
}

test('a merged pull request is marked ready', () => {
  const decision = decide(slot({ phase: 'review' }), obs({ pullRequest: 'merged' }));
  assert.equal(decision.phase, 'cleanup');
  assert.deepEqual(decision.actions, [{ type: 'cleanup', markReady: true }]);
});

test('a closed issue with no pull request is dropped', () => {
  const decision = decide(slot(), obs({ issueClosed: true, pullRequest: 'none', hasPr: false }));
  assert.equal(decision.actions[0].markReady, false);
});

test('an unknown pull request query keeps a closed issue', () => {
  // Idle + pending gate parks in awaiting_ci; unknown PR state is not merged/none.
  const decision = decide(
    slot({ phase: 'review' }),
    obs({ issueClosed: true, pullRequest: 'unknown', gate: 'green' }),
  );
  assert.equal(decision.phase, 'review');
  assert.deepEqual(decision.actions, []);
});

test('chat handoff records comments and does not launch', () => {
  const decision = decide(
    slot({ owner: 'chat', phase: 'implement' }),
    obs({ operatorComments: [{ id: 1, body: 'ship it' }] }),
  );
  assert.deepEqual(types(decision), ['advance-comments']);
  assert.equal(decision.phase, 'implement');
});

test('a chat slot with a green pull request moves to review', () => {
  const decision = decide(slot({ owner: 'chat', phase: 'implement' }), obs({ gate: 'green' }));
  assert.equal(decision.phase, 'review');
  assert.deepEqual(decision.actions, []);
});

test('a chat slot in provisioning with a finished setup moves to implement', () => {
  const decision = decide(
    slot({ owner: 'chat', phase: 'provisioning', fast: true }),
    obs({ provisionStatus: 'ok' }),
  );
  assert.equal(decision.phase, 'implement');
});

test('a merged linked pull request on another branch is marked ready', () => {
  const decision = decide(
    slot({ phase: 'implement' }),
    obs({ pullRequest: 'merged', hasPr: false }),
  );
  assert.equal(decision.phase, 'cleanup');
  assert.equal(decision.actions[0].markReady, true);
});

test('a chat slot with a red check releases the SDK agent', () => {
  const decision = decide(slot({ owner: 'chat', phase: 'review' }), obs({ gate: 'failed' }));
  assert.equal(decision.phase, 'implement');
  assert.deepEqual(types(decision), ['spend-resume', 'release-to-sdk']);
  assert.equal(
    decision.actions.find((action) => action.type === 'release-to-sdk').prompt,
    'fix-ci',
  );
});

test('a chat slot with a dirty worktree does not release the SDK agent', () => {
  const decision = decide(
    slot({ owner: 'chat', phase: 'review' }),
    obs({ gate: 'failed', worktreeDirty: true }),
  );
  assert.equal(decision.phase, 'needs_input');
  assert.equal(decision.actions[0].kind, 'needs-input');
  assert.equal(types(decision).includes('release-to-sdk'), false);
});

test('a pull request closed without merge waits for operator input', () => {
  const decision = decide(
    slot(),
    obs({ prClosedWithoutMerge: true, hasPr: false, gate: 'absent' }),
  );
  assert.equal(decision.phase, 'needs_input');
  assert.ok(types(decision).includes('cancel'));
  assert.equal(types(decision).includes('launch'), false);
});

test('a closed issue with a merged linked pull request is marked ready', () => {
  const decision = decide(
    slot({ phase: 'review' }),
    obs({ issueClosed: true, pullRequest: 'merged', hasPr: false }),
  );
  assert.equal(decision.phase, 'cleanup');
  assert.equal(decision.actions[0].markReady, true);
});

test('a finished provision starts implementation or planning', () => {
  assert.equal(
    decide(slot({ phase: 'provisioning', fast: true }), obs({ provisionStatus: 'ok' })).phase,
    'implement',
  );
  assert.equal(
    decide(slot({ phase: 'provisioning', fast: false }), obs({ provisionStatus: 'ok' })).phase,
    'plan',
  );
});

test('a running provision is left alone', () => {
  const decision = decide(
    slot({ phase: 'provisioning' }),
    obs({ provisionStatus: 'running', provisionAlive: true }),
  );
  assert.deepEqual(decision.actions, []);
});

test('the third provision backoff still retries and the next failure blocks', () => {
  const retry = decide(
    slot({ phase: 'provisioning' }),
    obs({ provisionStatus: 'error', provisionBlocked: false, provisionError: 'setup failed' }),
  );
  assert.deepEqual(types(retry), ['retry-provision']);
  const blocked = decide(
    slot({ phase: 'provisioning' }),
    obs({ provisionStatus: 'error', provisionBlocked: true, provisionError: 'setup failed' }),
  );
  assert.equal(blocked.phase, 'blocked');
  assert.equal(blocked.actions[0].kind, 'blocked');
});

test('an SDK start failure does not block the slot', () => {
  const decision = decide(
    slot({ phase: 'provisioning' }),
    obs({ provisionStatus: 'error', provisionInfra: true, provisionBlocked: true }),
  );
  assert.equal(decision.phase, 'provisioning');
  assert.equal(decision.actions[0].infra, true);
});

test('a plan run that finishes waits for approval', () => {
  const decision = decide(slot({ phase: 'plan', fast: false }), obs({ runStatus: 'error' }));
  assert.equal(decision.phase, 'awaiting_approve');
});

test('approval starts implementation when a slot is free', () => {
  const full = decide(
    slot({ phase: 'awaiting_approve' }),
    obs({ approved: true, atCapacity: true }),
  );
  assert.equal(full.phase, 'awaiting_approve');
  assert.deepEqual(types(full), ['hold-comments']);
  const open = decide(slot({ phase: 'awaiting_approve' }), obs({ approved: true }));
  assert.equal(open.phase, 'implement');
  assert.ok(types(open).includes('launch'));
});

test('a green pull request moves to review', () => {
  const decision = decide(slot(), obs({ gate: 'green', runStatus: 'error' }));
  assert.equal(decision.phase, 'review');
});

test('a red pull request resumes until the budget is spent', () => {
  const resume = decide(slot(), obs({ gate: 'failed', runStatus: 'error', failureClass: 'own' }));
  assert.equal(resume.phase, 'implement');
  assert.ok(types(resume).includes('spend-resume'));
  assert.equal(resume.actions.find((action) => action.type === 'launch').prompt, 'fix-ci');
  const lastChance = decide(
    slot(),
    obs({ gate: 'failed', runStatus: 'error', failureClass: 'own', resumesUsed: 4 }),
  );
  assert.equal(lastChance.phase, 'implement');
  assert.ok(types(lastChance).includes('mark-ci-last-chance'));
  assert.equal(lastChance.actions.find((action) => action.type === 'launch').strongerModel, true);
  const spent = decide(
    slot(),
    obs({
      gate: 'failed',
      runStatus: 'error',
      failureClass: 'own',
      resumesUsed: 4,
      ciLastChanceUsed: true,
    }),
  );
  assert.equal(spent.phase, 'blocked');
  assert.equal(spent.actions[0].kind, 'blocked');
  assert.equal(spent.actions[0].parkClass, 'quality_exhausted');
});

test('a spent prepush budget does not block CI fix-ci launches', () => {
  const decision = decide(
    slot({ phase: 'awaiting_ci' }),
    obs({
      gate: 'failed',
      failureClass: 'own',
      resumesUsed: 0,
      prepushResumesUsed: 4,
    }),
  );
  assert.equal(decision.phase, 'implement');
  assert.equal(decision.actions.find((action) => action.type === 'spend-resume').bucket, 'ci');
  assert.equal(decision.actions.find((action) => action.type === 'launch').prompt, 'fix-ci');
});

test('CI resumes do not block conflict fixes', () => {
  const decision = decide(
    slot({ phase: 'review' }),
    obs({ gate: 'green', conflicting: true, resumesUsed: 4, ciLastChanceUsed: true }),
  );
  assert.equal(decision.phase, 'implement');
  assert.equal(
    decision.actions.find((action) => action.type === 'spend-resume').bucket,
    'conflict',
  );
});

test('pending checks wait and a running agent is not interrupted', () => {
  assert.deepEqual(decide(slot(), obs({ gate: 'failed', runStatus: 'running' })).actions, []);
  assert.equal(decide(slot(), obs({ gate: 'pending', runStatus: 'running' })).phase, 'implement');
  // Idle agent + pending gate parks in awaiting_ci (dispatcher owns CI watch).
  assert.equal(decide(slot(), obs({ gate: 'pending' })).phase, 'awaiting_ci');
});

test('a pending check parks awaiting_ci without cancelling a live agent', () => {
  const parked = decide(slot(), obs({ gate: 'pending', ciHoldExpired: true }));
  assert.equal(parked.phase, 'awaiting_ci');
  assert.deepEqual(parked.actions, []);
  const waiting = decide(
    slot(),
    obs({ gate: 'pending', runStatus: 'running', ciHoldExpired: true }),
  );
  assert.equal(waiting.phase, 'implement');
  assert.deepEqual(waiting.actions, []);
  assert.equal(types(waiting).includes('cancel'), false);
});

test('a parked CI wait resumes on own failure even at capacity', () => {
  // awaiting_ci already occupies a slot — fix-ci reuses it rather than adding load.
  const full = decide(
    slot({ phase: 'awaiting_ci' }),
    obs({ gate: 'failed', failureClass: 'own', atCapacity: true }),
  );
  assert.equal(full.phase, 'implement');
  assert.ok(types(full).includes('spend-resume'));
  assert.equal(full.actions.find((action) => action.type === 'launch').prompt, 'fix-ci');
  const open = decide(slot({ phase: 'awaiting_ci' }), obs({ gate: 'failed', failureClass: 'own' }));
  assert.equal(open.phase, 'implement');
  assert.ok(types(open).includes('spend-resume'));
  assert.equal(open.actions.find((action) => action.type === 'launch').prompt, 'fix-ci');
  const green = decide(slot({ phase: 'awaiting_ci' }), obs({ gate: 'green' }));
  assert.equal(green.phase, 'review');
});

test('an idle implement slot with no pull request resumes', () => {
  const decision = decide(slot(), obs({ hasPr: false, gate: 'absent', runStatus: 'error' }));
  assert.equal(decision.actions.find((action) => action.type === 'launch').prompt, 'resume');
});

test('review comments go back to the agent when capacity allows', () => {
  const comment = { id: 9, body: 'change the label' };
  const held = decide(
    slot({ phase: 'review' }),
    obs({ gate: 'green', operatorComments: [comment], atCapacity: true }),
  );
  assert.deepEqual(types(held), ['hold-comments']);
  const sent = decide(
    slot({ phase: 'review' }),
    obs({ gate: 'green', operatorComments: [comment] }),
  );
  assert.equal(sent.phase, 'implement');
  assert.equal(sent.actions.find((action) => action.type === 'launch').prompt, 'follow-up');
  assert.ok(types(sent).includes('reset-resumes'));
});

test('a conflicting pull request is sent back to implementation', () => {
  const decision = decide(slot({ phase: 'review' }), obs({ gate: 'green', conflicting: true }));
  assert.equal(decision.phase, 'implement');
  assert.equal(decision.actions.find((action) => action.type === 'launch').prompt, 'fix-conflict');
  assert.equal(
    decision.actions.find((action) => action.type === 'spend-resume').bucket,
    'conflict',
  );
});

test('a base-branch conflict ignores resumes already spent on CI', () => {
  const decision = decide(
    slot({ phase: 'review' }),
    obs({ gate: 'green', conflicting: true, resumesUsed: 5, conflictResumesUsed: 0 }),
  );
  assert.equal(decision.phase, 'implement');
  assert.equal(decision.actions.find((action) => action.type === 'launch').prompt, 'fix-conflict');
});

test('repeated conflict resolutions stop at their own budget', () => {
  const decision = decide(
    slot({ phase: 'review' }),
    obs({ gate: 'green', conflicting: true, resumesUsed: 0, conflictResumesUsed: 4 }),
  );
  assert.equal(decision.phase, 'blocked');
  assert.equal(decision.actions[0].kind, 'blocked');
  assert.equal(decision.actions[0].parkClass, 'resume_budget_exhausted');
  assert.match(decision.actions[0].reason, /conflicts with the base branch/);
});

test('a dead run is an infrastructure retry and does not spend the budget', () => {
  const decision = decide(slot(), obs({ infraRunError: true, runStatus: 'error', gate: 'failed' }));
  assert.equal(decision.actions[0].infra, true);
  assert.equal(types(decision).includes('spend-resume'), false);
});

test('the agent asking a question parks the slot', () => {
  const decision = decide(slot(), obs({ agentNeedsInput: true, gate: 'pending' }));
  assert.equal(decision.phase, 'needs_input');
});

test('agent needs-input naming blocked on #N parks awaiting_series', () => {
  const decision = decide(
    slot(),
    obs({
      agentNeedsInput: true,
      agentNeedsInputBodies: ['<!-- dispatch-agent:needs-input -->\nblocked on #1121'],
      outcome: { status: 'blocked', summary: 'blocked on #1121' },
      gate: 'pending',
    }),
  );
  assert.equal(decision.phase, 'awaiting_series');
  assert.equal(decision.actions[0].parkClass, 'series_dependency');
  assert.equal(decision.actions[0].parkDetail, '1121');
  assert.match(decision.actions[0].reason, /1121/);
});

test('a green agent question stays parked', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'agent_question',
      needsInputReason: 'The agent asked a question.',
    }),
    obs({ gate: 'green', hasPr: true }),
  );
  assert.equal(decision.phase, 'needs_input');
});

test('a stale quality park with an empty reason returns to review', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'quality_exhausted',
      needsInputReason: '',
    }),
    obs({ gate: 'absent', hasPr: true }),
  );
  assert.equal(decision.phase, 'review');
  assert.deepEqual(types(decision), []);
});

test('a resume-budget park unparks when Quality is green and the reason is stale', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'failed',
      parkClass: 'resume_budget_exhausted',
      needsInputReason: 'prepush still fails after the resume budget',
    }),
    obs({ gate: 'green', hasPr: true }),
  );
  assert.equal(decision.phase, 'review');
});

test('an operator park and a non-CI legacy reason stay parked on green', () => {
  const operator = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'operator',
      needsInputReason: 'Waiting for instructions.',
    }),
    obs({ gate: 'green', hasPr: true }),
  );
  assert.equal(operator.phase, 'needs_input');
  const pushFailed = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'operator',
      parkDetail: 'push-failed',
    }),
    obs({ gate: 'green', hasPr: true }),
  );
  assert.equal(pushFailed.phase, 'review');
  const pushFailedRepublish = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'operator',
      parkDetail: 'push-failed',
    }),
    obs({ gate: 'green', hasPr: true, hasCommitsToPublish: true }),
  );
  assert.equal(pushFailedRepublish.phase, 'publishing');
  assert.deepEqual(
    pushFailedRepublish.actions.map((a) => a.type),
    ['publish'],
  );
  const series = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'series_dependency',
      needsInputReason: 'Waiting on the previous issue.',
    }),
    obs({ gate: 'green', hasPr: true }),
  );
  assert.equal(series.phase, 'needs_input');
  const dirty = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'worktree_dirty',
      needsInputReason: 'Worktree has uncommitted changes.',
    }),
    obs({ gate: 'green', hasPr: true }),
  );
  assert.equal(dirty.phase, 'needs_input');
  const product = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      needsInputReason: 'Please check the year-end date.',
    }),
    obs({ gate: 'green', hasPr: true }),
  );
  assert.equal(product.phase, 'needs_input');
});

test('a failed Quality gate does not unpark a budget park', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'quality_exhausted',
      needsInputReason: 'Quality failed.',
    }),
    obs({ gate: 'failed', hasPr: true }),
  );
  assert.equal(decision.phase, 'needs_input');
});

test('legacy quality_exhausted needs_input reconciles to blocked when CI last chance is spent', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      parkClass: 'quality_exhausted',
      needsInputReason: 'Quality failed.',
    }),
    obs({
      gate: 'failed',
      hasPr: true,
      resumesUsed: 4,
      ciLastChanceUsed: true,
    }),
  );
  assert.equal(decision.phase, 'blocked');
  assert.equal(decision.actions[0].kind, 'blocked');
  assert.equal(decision.actions[0].parkClass, 'quality_exhausted');
});

test('legacy resume_budget_exhausted needs_input reconciles to blocked when prepush is spent', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      parkClass: 'resume_budget_exhausted',
      parkDetail: 'prepush',
      needsInputReason: 'prepush failed',
    }),
    obs({ gate: 'failed', hasPr: true, prepushResumesUsed: 4 }),
  );
  assert.equal(decision.phase, 'blocked');
  assert.equal(decision.actions[0].parkClass, 'resume_budget_exhausted');
});

test('a pending Quality run does not unpark a resume-budget wait', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      parkClass: 'resume_budget_exhausted',
      needsInputReason: 'prepush failed',
    }),
    obs({ gate: 'pending', hasPr: true }),
  );
  assert.equal(decision.phase, 'needs_input');
});

test('green Quality clears a stale needs-input park', () => {
  const decision = decide(
    slot({ phase: 'needs_input', lastGate: 'green', needsInputReason: 'prepush failed' }),
    obs({ gate: 'green', hasPr: true }),
  );
  assert.equal(decision.phase, 'review');
  assert.deepEqual(types(decision), []);
});

test('a green conflict wait stays in needs-input', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      lastGate: 'green',
      needsInputReason: 'The pull request conflicts with the base branch.',
    }),
    obs({ gate: 'green', hasPr: true, conflicting: true }),
  );
  assert.equal(decision.phase, 'needs_input');
});

test('an operator reply leaves needs-input and resets the budget', () => {
  const decision = decide(
    slot({ phase: 'needs_input' }),
    obs({ operatorComments: [{ id: 3, body: 'use the existing field' }] }),
  );
  assert.equal(decision.phase, 'implement');
  assert.ok(types(decision).includes('reset-resumes'));
  assert.ok(types(decision).includes('mark-nudge-batch'));
});

test('a second operator comment waits until the SDK run finishes', () => {
  const decision = decide(
    slot({ phase: 'needs_input', nudgeBatchPending: true }),
    obs({ operatorComments: [{ id: 4, body: 'one more tweak' }], runStatus: 'finished' }),
  );
  assert.equal(decision.phase, 'needs_input');
  assert.deepEqual(types(decision), ['hold-comments']);
});

test('/new batch overrides follow-up batching', () => {
  const decision = decide(
    slot({ phase: 'review', nudgeBatchPending: true }),
    obs({
      gate: 'green',
      operatorComments: [{ id: 5, body: '/new batch — change the copy' }],
    }),
  );
  assert.equal(decision.phase, 'implement');
  assert.ok(types(decision).includes('mark-nudge-batch'));
});

test('resume budget parks carry parkClass metadata', () => {
  const spent = decide(
    slot(),
    obs({
      gate: 'failed',
      runStatus: 'error',
      failureClass: 'own',
      resumesUsed: 4,
      ciLastChanceUsed: true,
    }),
  );
  assert.equal(spent.phase, 'blocked');
  assert.equal(spent.actions.find((a) => a.type === 'comment')?.parkClass, 'quality_exhausted');
  assert.match(spent.actions.find((a) => a.type === 'comment')?.reason || '', /\/retry/);
  assert.match(spent.actions.find((a) => a.type === 'comment')?.reason || '', /\/new batch/);
});

test('/retry from a resume-budget park launches a single follow-up', () => {
  const decision = decide(
    slot({ phase: 'needs_input', parkClass: 'quality_exhausted' }),
    obs({
      operatorComments: [{ id: 6, body: '/retry' }],
      retryRequested: true,
    }),
  );
  assert.equal(decision.phase, 'implement');
  assert.ok(types(decision).includes('launch'));
  assert.equal(decision.actions.find((a) => a.type === 'launch')?.prompt, 'follow-up');
});

test('a spent CI last chance with a series reason waits on the dependency', () => {
  const decision = decide(
    slot(),
    obs({
      gate: 'failed',
      runStatus: 'error',
      failureClass: 'own',
      resumesUsed: 4,
      ciLastChanceUsed: true,
      failedChecks: ['blocked on #784'],
    }),
  );
  assert.equal(decision.phase, 'awaiting_series');
  assert.equal(decision.actions[0].parkClass, 'series_dependency');
});

test('quality_exhausted /retry waits while a run is in flight or the cap is full', () => {
  const running = decide(
    slot({ phase: 'blocked', parkClass: 'quality_exhausted' }),
    obs({
      runStatus: 'running',
      operatorComments: [{ id: 11, body: '/retry', retry: true }],
    }),
  );
  assert.equal(running.phase, 'blocked');
  assert.deepEqual(running.actions, []);
  const full = decide(
    slot({ phase: 'blocked', parkClass: 'quality_exhausted' }),
    obs({
      atCapacity: true,
      operatorComments: [{ id: 12, body: '/new batch once more' }],
    }),
  );
  assert.equal(full.phase, 'blocked');
  assert.deepEqual(
    full.actions.map((a) => a.type),
    ['hold-comments'],
  );
});

test('/retry from a blocked quality_exhausted slot launches one follow-up', () => {
  const decision = decide(
    slot({ phase: 'blocked', parkClass: 'quality_exhausted' }),
    obs({
      operatorComments: [{ id: 7, body: '/retry', retry: true }],
      retryRequested: true,
    }),
  );
  assert.equal(decision.phase, 'implement');
  assert.equal(decision.actions.find((a) => a.type === 'launch')?.prompt, 'follow-up');
});

test('/new batch from a blocked quality_exhausted slot launches one follow-up', () => {
  const decision = decide(
    slot({ phase: 'blocked', parkClass: 'quality_exhausted' }),
    obs({
      operatorComments: [{ id: 8, body: '/new batch fix the assertion' }],
    }),
  );
  assert.equal(decision.phase, 'implement');
  assert.equal(decision.actions.find((a) => a.type === 'launch')?.prompt, 'follow-up');
});

test('a quality_exhausted block reruns when the live failure is container startup', () => {
  const decision = decide(
    slot({
      phase: 'blocked',
      parkClass: 'quality_exhausted',
      resumesUsed: 4,
      ciLastChanceUsed: true,
    }),
    obs({ gate: 'failed', failureClass: 'infra', failedChecks: ['Analyse / PHP', 'JS'] }),
  );
  assert.equal(decision.phase, 'awaiting_ci');
  assert.deepEqual(types(decision), ['rerun-ci']);
});

test('a green gate clears an infrastructure park', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      parkClass: 'infra',
      needsInputReason: 'Quality failed as infrastructure after one automatic rerun.',
    }),
    obs({ gate: 'green', hasPr: true }),
  );
  assert.equal(decision.phase, 'review');
  assert.deepEqual(decision.actions, []);
});

test('a stale infra park with a green gate launches fix-conflict when the PR conflicts', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      parkClass: 'infra',
      needsInputReason: 'Quality failed as infrastructure after one automatic rerun.',
    }),
    obs({ gate: 'green', hasPr: true, conflicting: true, runStatus: 'finished' }),
  );
  assert.equal(decision.phase, 'implement');
  assert.ok(decision.actions.some((a) => a.type === 'launch' && a.prompt === 'fix-conflict'));
});

test('an infrastructure park stays while Quality is still red', () => {
  const decision = decide(
    slot({
      phase: 'needs_input',
      parkClass: 'infra',
      needsInputReason: 'Quality failed as infrastructure after one automatic rerun.',
    }),
    obs({ gate: 'failed', failureClass: 'infra', hasPr: true }),
  );
  assert.equal(decision.phase, 'needs_input');
  assert.deepEqual(decision.actions, []);
});

test('a quality_exhausted block leaves for review when Quality is green', () => {
  const decision = decide(
    slot({ phase: 'blocked', parkClass: 'quality_exhausted' }),
    obs({ gate: 'green' }),
  );
  assert.equal(decision.phase, 'review');
  assert.deepEqual(decision.actions, []);
});

test('a second container-startup failure after the infra rerun asks the operator', () => {
  const decision = decide(
    slot({ phase: 'blocked', parkClass: 'quality_exhausted' }),
    obs({ gate: 'failed', failureClass: 'infra', infraRerunUsed: true }),
  );
  assert.equal(decision.phase, 'needs_input');
  assert.equal(decision.actions[0].parkClass, 'infra');
});

test('a plain comment does not leave a quality_exhausted block', () => {
  const decision = decide(
    slot({ phase: 'blocked', parkClass: 'quality_exhausted' }),
    obs({
      operatorComments: [{ id: 9, body: 'take another look' }],
      retryRequested: true,
    }),
  );
  assert.equal(decision.phase, 'blocked');
  assert.deepEqual(decision.actions, []);
});

test('a needs_input outcome is an agent question even when the text mentions Quality', () => {
  const decision = decide(
    slot(),
    obs({
      outcome: {
        status: 'needs_input',
        question: 'The agent asked a question. Quality failed on the fixture — should I skip it?',
        at: '2026-11-27T00:00:00Z',
      },
    }),
  );
  assert.equal(decision.phase, 'needs_input');
  assert.equal(decision.actions[0].parkClass, 'agent_question');
});

test('/retry returns a blocked slot to provisioning', () => {
  const decision = decide(slot({ phase: 'blocked' }), obs({ retryRequested: true, hasPr: false }));
  assert.equal(decision.phase, 'provisioning');
  assert.deepEqual(types(decision), ['retry-provision', 'advance-comments']);
});

test('a timed-out run is cancelled and resumed', () => {
  const decision = decide(slot(), obs({ runStatus: 'running', runTimedOut: true, hasPr: false }));
  assert.ok(types(decision).includes('cancel'));
  assert.equal(decision.phase, 'implement');
});

test('one slot at the cap does not wake review for a red check', () => {
  const decision = decide(
    slot({ phase: 'review' }),
    obs({ gate: 'failed', atCapacity: true, runStatus: 'finished' }),
  );
  assert.equal(decision.phase, 'review');
  assert.deepEqual(decision.actions, []);
});

test('a green gate with land requested moves to landing', () => {
  const decision = decide(
    slot({ phase: 'review' }),
    obs({
      gate: 'green',
      landRequested: true,
      operatorComments: [{ id: 9, body: '/land', land: true }],
    }),
  );
  assert.equal(decision.phase, 'landing');
  assert.deepEqual(types(decision), ['advance-comments']);
});

test('landing waits on the merge queue', () => {
  const decision = decide(slot({ phase: 'landing' }), obs({ gate: 'green', landRequested: true }));
  assert.equal(decision.phase, 'landing');
  assert.deepEqual(decision.actions, []);
});

test('awaiting_ci with a failed run and no check job resumes own failures', () => {
  const decision = decide(
    slot({ phase: 'awaiting_ci' }),
    obs({
      gate: 'failed',
      failureClass: 'own',
      failedChecks: ['PHP tests and coverage'],
      runStatus: 'finished',
    }),
  );
  assert.equal(decision.phase, 'implement');
  assert.ok(types(decision).includes('spend-resume'));
  assert.equal(decision.actions.find((action) => action.type === 'launch').prompt, 'fix-ci');
});

test('infra Quality failures rerun without spending resumes', () => {
  const decision = decide(
    slot({ phase: 'awaiting_ci' }),
    obs({ gate: 'failed', failureClass: 'infra', runStatus: 'finished' }),
  );
  assert.equal(decision.phase, 'awaiting_ci');
  assert.deepEqual(types(decision), ['rerun-ci']);
  assert.equal(types(decision).includes('spend-resume'), false);
});

test('inherited Quality failures do not spend resumes', () => {
  const decision = decide(
    slot({ phase: 'awaiting_ci' }),
    obs({
      gate: 'failed',
      failureClass: 'inherited',
      failedChecks: ['Lint'],
      runStatus: 'finished',
    }),
  );
  assert.equal(decision.phase, 'awaiting_ci');
  assert.equal(types(decision).includes('spend-resume'), false);
  assert.equal(decision.actions.find((action) => action.type === 'comment')?.kind, 'inherited');
});

test('no_change outcome with a clean tree moves to review', () => {
  const decision = decide(
    slot({ phase: 'implement' }),
    obs({
      gate: 'absent',
      hasPr: false,
      outcome: { status: 'no_change', at: '2026-11-11T00:00:00Z' },
      worktreeDirty: false,
      hasCommitsToPublish: false,
      runStatus: 'finished',
    }),
  );
  assert.equal(decision.phase, 'review');
  assert.deepEqual(decision.actions, []);
});

test('done outcome publishes then awaits CI', () => {
  const decision = decide(
    slot({ phase: 'implement' }),
    obs({
      gate: 'absent',
      hasPr: false,
      outcome: { status: 'done', summary: 'shipped', at: '2026-11-11T00:00:00Z' },
      runStatus: 'finished',
    }),
  );
  assert.equal(decision.phase, 'publishing');
  assert.deepEqual(types(decision), ['publish']);
});

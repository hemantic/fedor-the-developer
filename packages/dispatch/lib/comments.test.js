import assert from 'node:assert/strict';
import test from 'node:test';
import {
  buildConflictPrompt,
  buildFixCiPrompt,
  buildImplementPrompt,
  buildInitialPrompt,
  buildOperatorFollowUpPrompt,
  buildPlanRevisionPrompt,
  buildFixPrepushPrompt,
  buildReleasePrompt,
  buildResumePrompt,
  buildReviewPrompt,
} from './agent.js';
import {
  DISPATCH_AGENT_MARKER,
  commentRequestsApproval,
  commentRequestsLand,
  isOperatorComment,
  isPlanChangeRequest,
} from './comments.js';
import { codexReviewModelId } from './paths.js';

test('dispatch slot banner is not an operator comment', () => {
  assert.equal(isOperatorComment('### Dispatch slot ready\n\n- **Issue:** #1'), false);
});

test('agent marker is not an operator comment', () => {
  assert.equal(
    isOperatorComment(`${DISPATCH_AGENT_MARKER}\n## Revised approach\n\nDetails.`),
    false,
  );
});

test('intake markers are not operator comments', () => {
  assert.equal(
    isOperatorComment('<!-- intake-update:grafana:alert-1 -->\n\nSignal seen again by intake.'),
    false,
  );
  assert.equal(isOperatorComment('<!-- intake:ship-merged -->\n\nMerged.'), false);
  assert.equal(isOperatorComment('<!-- dispatch-bot -->\nDispatch paused.'), false);
});

test('legacy plan posts are not operator comments', () => {
  assert.equal(isOperatorComment('## Implementation plan — #260\n\n**Status:** waiting'), false);
  assert.equal(isOperatorComment('## Implementation plan (#258) — revision 6\n'), false);
  assert.equal(
    isOperatorComment('## Plan status — no substantive change\n\nCanonical plan.'),
    false,
  );
});

test('operator change request is kept', () => {
  assert.equal(isPlanChangeRequest('Please also sync locked filings.'), true);
  assert.equal(isPlanChangeRequest('Change step 2.\n\n## Implementation plan\nquoted below'), true);
});

test('approval is an operator comment but not a plan change request', () => {
  assert.equal(isOperatorComment('/approve'), true);
  assert.equal(isPlanChangeRequest('/approve'), false);
  assert.equal(isPlanChangeRequest('  /approve\n'), false);
  assert.equal(commentRequestsApproval('/approve'), true);
  assert.equal(commentRequestsApproval('approved'), true);
  assert.equal(commentRequestsApproval('please approved'), false);
  assert.equal(isPlanChangeRequest('approved'), false);
});

test('/land requests a merge-queue land and is not a plan change', () => {
  assert.equal(commentRequestsLand('/land'), true);
  assert.equal(commentRequestsLand('  /land please'), true);
  assert.equal(commentRequestsLand('please /land'), false);
  assert.equal(isPlanChangeRequest('/land'), false);
});

test('blank comments and bot users are ignored', () => {
  assert.equal(isOperatorComment('  \n'), false);
  assert.equal(isPlanChangeRequest(''), false);
  assert.equal(isOperatorComment('Looks good', { login: 'codacy-analysis-bot[bot]' }), false);
  assert.equal(isOperatorComment('## Codacy\n\nIssues found'), false);
});

test('planning prompt posts one marked plan and waits', () => {
  const prompt = buildInitialPrompt({
    worktree: '/tmp',
    issue: 260,
    title: 'Sync filing date',
    body: 'Body',
    fast: false,
  });
  assert.ok(prompt.includes('Post exactly one plan'));
  assert.ok(prompt.includes('wait for approval'));
  assert.ok(prompt.includes(DISPATCH_AGENT_MARKER));
});

test('work prompts keep the dispatcher contract and leave how-to out', () => {
  const prompts = [
    buildInitialPrompt({ worktree: '/tmp', issue: 317, title: 'T', body: 'B', fast: true }),
    buildInitialPrompt({ worktree: '/tmp', issue: 317, title: 'T', body: 'B', fast: false }),
    buildImplementPrompt({ worktree: '/tmp', issue: 317, title: 'T', body: 'B' }),
    buildResumePrompt({ issue: 317, title: 'T', hasPr: true }),
    buildOperatorFollowUpPrompt({ issue: 317, title: 'T', relay: 'Please also sync.' }),
    buildPlanRevisionPrompt('Please change step 2.', 317),
    buildReleasePrompt({ issue: 317, title: 'T' }),
    buildFixPrepushPrompt({ issue: 317, title: 'T', body: 'Body text' }),
    buildFixCiPrompt({ issue: 317, title: 'T', body: 'Body text', failedChecks: ['Lint'] }),
    buildConflictPrompt({ issue: 317, title: 'T', body: 'Body text' }),
  ];
  for (const prompt of prompts) {
    assert.ok(prompt.includes('#317'));
    assert.ok(prompt.includes('outcome.json') || prompt.includes('Do not edit application code'));
    assert.ok(prompt.includes('do not run `cli.js handoff`'));
    assert.ok(prompt.includes('dispatch SDK agent'));
    assert.ok(prompt.includes('.dispatch/chats.json'));
    assert.ok(prompt.includes('packages/dispatch/cli.js'));
    assert.ok(prompt.includes(' chat <id>'));
    assert.equal(prompt.includes('git fetch origin'), false);
    assert.equal(prompt.includes('review-changes in autonomous mode'), false);
    assert.equal(prompt.includes('Forward-only migrations'), false);
  }
  const conflict = buildConflictPrompt({ issue: 317, title: 'T', body: 'Body text' });
  assert.ok(conflict.includes('Merge `origin/main`'));
  assert.ok(conflict.includes('Body text'));
  const fixCi = buildFixCiPrompt({
    issue: 317,
    title: 'T',
    body: 'Issue body',
    failedChecks: ['Lint'],
  });
  assert.ok(fixCi.includes('Issue body'));
  assert.ok(fixCi.includes('ci-failure.md'));
  assert.ok(fixCi.includes('Failing checks: Lint'));
});

test('implement prompts do not embed self-review; review prompt does and skips outcome', () => {
  const implement = [
    buildInitialPrompt({ worktree: '/tmp', issue: 317, title: 'T', body: 'B', fast: true }),
    buildImplementPrompt({ worktree: '/tmp', issue: 317, title: 'T', body: 'B' }),
  ];
  for (const prompt of implement) {
    assert.equal(prompt.includes('review-changes'), false);
    assert.ok(prompt.includes('The dispatcher publishes'));
  }
  const review = buildReviewPrompt({
    issue: 317,
    title: 'T',
    body: 'Body',
    headSha: 'abc123',
    reviewModel: codexReviewModelId(),
  });
  assert.ok(review.includes('review-changes'));
  assert.ok(review.includes('Autonomous mode'));
  assert.ok(review.includes('abc123'));
  assert.ok(review.includes(`model "${codexReviewModelId()}"`));
  assert.ok(review.includes('Codex CLI'));
  assert.ok(review.includes('Do not write `.dispatch/outcome.json`'));
  assert.ok(review.includes('cli.js handoff'));
  assert.equal(review.includes('.dispatch/chats.json'), false);
  assert.match(review, /spawn_agent|Codex subagents/);
  for (const track of [
    'Backend',
    'Frontend',
    'ACL',
    'Tests',
    'Duplication',
    'Database',
    'Documentation',
  ]) {
    assert.ok(review.includes(track), `missing track ${track}`);
  }
  assert.equal(review.includes('Use Codex subagents when'), false);
});

test('revision prompt does not ask for a plan unless the operator requested a change', () => {
  const prompt = buildPlanRevisionPrompt('@hemantic:\nPlease change step 2.');
  assert.ok(prompt.includes('only if they explicitly ask to change the plan'));
  assert.ok(prompt.includes('stop without commenting'));
  assert.ok(prompt.includes(DISPATCH_AGENT_MARKER));
  assert.ok(prompt.includes('Please change step 2.'));
});

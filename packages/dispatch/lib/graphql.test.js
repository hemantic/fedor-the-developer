import assert from 'node:assert/strict';
import test from 'node:test';
import {
  buildTickQuery,
  normalizeChecks,
  normalizeClaimedIssues,
  normalizeComments,
  normalizeGoIssues,
  normalizeIssue,
  normalizePullRequest,
  normalizeReviewThreads,
  normalizeReviews,
  mergeTickParts,
  normalizeTickData,
  planTickQueries,
  TICK_NODE_BUDGET,
  tickNodeCost,
} from './graphql.js';

test('the query asks for every slot and the go queue in one request', () => {
  const { query, variables, aliases } = buildTickQuery([
    { issue: 404, branch: '404-archive' },
    { issue: 452, branch: '452-oauth' },
  ]);

  assert.equal(variables.branch0, '404-archive');
  assert.equal(variables.branch1, '452-oauth');
  assert.equal(variables.issue0, 404);
  assert.equal(variables.issue1, 452);
  assert.deepEqual(aliases, [
    { issue: 404, issueAlias: 'slot0Issue', prsAlias: 'slot0Prs' },
    { issue: 452, issueAlias: 'slot1Issue', prsAlias: 'slot1Prs' },
  ]);
  assert.match(query, /\$branch0: String!/);
  assert.match(query, /\$branch1: String!/);
  assert.match(query, /\$issue0: Int!/);
  assert.match(query, /slot0Issue: issue\(number: \$issue0\)/);
  assert.match(query, /slot1Prs: pullRequests\(headRefName: \$branch1/);
  assert.match(query, /go: issues\(/);
  assert.match(query, /labels: \["go"\]/);
  assert.match(query, /claimed: issues\(/);
  assert.match(query, /labels: \["1\. claimed"\]/);
});

test('comments and reviews are paged from the newest end', () => {
  const { query } = buildTickQuery([{ issue: 404, branch: '404-archive' }]);
  // A tick only reads past its stored cursor, so paging from the oldest end
  // would hide every new comment once a slot passes one page.
  for (const field of ['comments', 'reviews', 'reviewThreads']) {
    assert.ok(
      !new RegExp(`${field}\\(first:`).test(query),
      `${field} must page from the newest end`,
    );
    assert.match(query, new RegExp(`${field}\\(last: \\d+\\)`));
  }
});

test('claimed issues carry label names as strings, the way reconcile reads them', () => {
  assert.deepEqual(
    normalizeClaimedIssues({
      nodes: [
        {
          number: 11,
          title: 'claimed',
          labels: { nodes: [{ name: '1. claimed' }, { name: 'approved' }] },
        },
        { number: 12, labels: null },
        { title: 'no number' },
      ],
    }),
    [
      { number: 11, title: 'claimed', labels: ['1. claimed', 'approved'] },
      { number: 12, title: '', labels: [] },
    ],
  );
});

test('no slot value reaches the query body', () => {
  const { query } = buildTickQuery([{ issue: '7) { x } #', branch: 'evil") { x } #' }]);
  assert.ok(!query.includes('evil'), 'branch names travel as variables only');
  assert.ok(!query.includes(') { x }'), 'issue numbers travel as variables only');
});

test('an empty slot list asks for the go queue alone, with no unused fragment', () => {
  const { query, variables, aliases } = buildTickQuery([]);
  assert.deepEqual(aliases, []);
  assert.deepEqual(variables, {});
  assert.match(query, /go: issues\(/);
  assert.ok(!query.includes('pullRequests('), 'no branch selection without slots');
  // GraphQL rejects a declared fragment that nothing spreads.
  assert.ok(!query.includes('fragment '), 'no fragment is declared when none is spread');
});

test('check runs are flattened into the shape pr-gate reads', () => {
  const checks = normalizeChecks([
    {
      __typename: 'CheckRun',
      name: 'check',
      status: 'COMPLETED',
      conclusion: 'SUCCESS',
      checkSuite: { workflowRun: { databaseId: 42, workflow: { name: 'Quality' } } },
    },
    { __typename: 'StatusContext', context: 'codacy/pr', state: 'SUCCESS' },
  ]);

  assert.deepEqual(checks[0], {
    __typename: 'CheckRun',
    name: 'check',
    status: 'COMPLETED',
    conclusion: 'SUCCESS',
    workflowName: 'Quality',
    workflowRunId: 42,
  });
  assert.deepEqual(checks[1], {
    __typename: 'StatusContext',
    context: 'codacy/pr',
    state: 'SUCCESS',
  });
});

test('a check run without a workflow carries no workflow name', () => {
  const [check] = normalizeChecks([{ __typename: 'CheckRun', name: 'solo', status: 'COMPLETED' }]);
  assert.equal(check.workflowName, undefined);
});

test('missing check contexts normalize to an empty list', () => {
  assert.deepEqual(normalizeChecks(null), []);
  assert.deepEqual(normalizeChecks(undefined), []);
});

test('comments keep the numeric id the cursor compares', () => {
  const comments = normalizeComments({
    nodes: [
      { databaseId: 11, body: 'first', author: { login: 'ann' } },
      { databaseId: 12, body: '', author: null },
      { id: 'MDEyOk', body: 'no database id', author: { login: 'bot' } },
    ],
  });

  assert.deepEqual(comments, [
    { id: 11, body: 'first', user: { login: 'ann' } },
    { id: 12, body: '', user: { login: undefined } },
  ]);
});

test('inline review comments are flattened across threads', () => {
  const comments = normalizeReviewThreads({
    nodes: [
      { comments: { nodes: [{ databaseId: 1, body: 'a', author: { login: 'ann' } }] } },
      { comments: { nodes: [{ databaseId: 2, body: 'b', author: { login: 'bob' } }] } },
      { comments: null },
    ],
  });

  assert.deepEqual(
    comments.map((comment) => comment.id),
    [1, 2],
  );
});

test('only rejections and reviews with a body are relayed', () => {
  const reviews = normalizeReviews({
    nodes: [
      { databaseId: 1, body: '  ', state: 'CHANGES_REQUESTED', author: { login: 'ann' } },
      { databaseId: 2, body: 'looks good', state: 'COMMENTED', author: { login: 'bob' } },
      { databaseId: 3, body: '', state: 'APPROVED', author: { login: 'cat' } },
    ],
  });

  assert.deepEqual(reviews, [
    { id: 1, body: 'Review: CHANGES_REQUESTED', user: { login: 'ann' } },
    { id: 2, body: 'looks good', user: { login: 'bob' } },
  ]);
});

test('a pull request carries its checks, comments and reviews', () => {
  const pr = normalizePullRequest({
    number: 421,
    state: 'OPEN',
    mergedAt: null,
    mergeable: 'CONFLICTING',
    headRefName: '404-archive',
    comments: { nodes: [{ databaseId: 5, body: 'ping', author: { login: 'ann' } }] },
    reviews: {
      nodes: [{ databaseId: 6, body: 'fix', state: 'COMMENTED', author: { login: 'bob' } }],
    },
    reviewThreads: {
      nodes: [
        { comments: { nodes: [{ databaseId: 7, body: 'inline', author: { login: 'cat' } }] } },
      ],
    },
    commits: {
      nodes: [
        {
          commit: {
            statusCheckRollup: {
              contexts: {
                nodes: [{ __typename: 'CheckRun', name: 'check', status: 'IN_PROGRESS' }],
              },
            },
          },
        },
      ],
    },
  });

  assert.equal(pr.number, 421);
  assert.equal(pr.mergeable, 'CONFLICTING');
  assert.equal(pr.statusCheckRollup.length, 1);
  assert.deepEqual(
    pr.comments.map((comment) => comment.id),
    [5],
  );
  assert.deepEqual(
    pr.reviews.map((review) => review.id),
    [6],
  );
  assert.deepEqual(
    pr.reviewComments.map((comment) => comment.id),
    [7],
  );
});

test('a pull request without checks reports an empty rollup, not a failure', () => {
  const pr = normalizePullRequest({ number: 1, state: 'OPEN', commits: { nodes: [] } });
  assert.deepEqual(pr.statusCheckRollup, []);
});

test('a numberless pull request node is dropped', () => {
  assert.equal(normalizePullRequest({ state: 'OPEN' }), null);
  assert.equal(normalizePullRequest(null), null);
});

test('an issue exposes labels, comments and linked pull requests', () => {
  const issue = normalizeIssue({
    number: 404,
    state: 'OPEN',
    title: 'Archive fields',
    body: 'body',
    labels: { nodes: [{ name: '3. review' }, { name: 'bug' }] },
    comments: { nodes: [{ databaseId: 9, body: 'hi', author: { login: 'ann' } }] },
    closedByPullRequestsReferences: { nodes: [{ number: 421, state: 'MERGED' }] },
  });

  assert.deepEqual(issue.labels, [{ name: '3. review' }, { name: 'bug' }]);
  assert.equal(issue.comments.length, 1);
  assert.deepEqual(
    issue.linkedPrs.map((pr) => pr.number),
    [421],
  );
});

test('the go queue keeps the order and fields the claim loop reads', () => {
  const issues = normalizeGoIssues({
    nodes: [
      {
        number: 7,
        title: 'older',
        body: 'b',
        createdAt: '2026-01-01T00:00:00Z',
        labels: { nodes: [{ name: 'go' }] },
      },
      { number: 8, title: 'newer', createdAt: '2026-02-01T00:00:00Z', labels: null },
    ],
  });

  assert.deepEqual(
    issues.map((issue) => issue.number),
    [7, 8],
  );
  assert.deepEqual(issues[0].labels, [{ name: 'go' }]);
  assert.deepEqual(issues[1].labels, []);
  assert.equal(issues[1].body, '');
});

test('one response splits into per-slot views', () => {
  const { aliases } = buildTickQuery([
    { issue: 404, branch: 'a' },
    { issue: 452, branch: 'b' },
  ]);
  const data = normalizeTickData(
    {
      data: {
        repository: {
          go: { nodes: [{ number: 9, title: 'queued', createdAt: 'x', labels: { nodes: [] } }] },
          claimed: {
            nodes: [{ number: 10, title: 'held', labels: { nodes: [{ name: '1. claimed' }] } }],
          },
          slot0Issue: {
            number: 404,
            state: 'OPEN',
            labels: { nodes: [] },
            comments: { nodes: [] },
            closedByPullRequestsReferences: { nodes: [{ number: 421, state: 'MERGED' }] },
          },
          slot0Prs: { nodes: [{ number: 421, state: 'MERGED' }] },
          slot1Issue: null,
          slot1Prs: { nodes: [] },
        },
      },
    },
    aliases,
  );

  assert.equal(data.goIssues.length, 1);
  assert.deepEqual(data.claimedIssues, [{ number: 10, title: 'held', labels: ['1. claimed'] }]);
  assert.equal(data.byIssue.get(404).issue.state, 'OPEN');
  assert.deepEqual(
    data.byIssue.get(404).branchPrs.map((pr) => pr.number),
    [421],
  );
  assert.deepEqual(
    data.byIssue.get(404).linkedPrs.map((pr) => pr.number),
    [421],
  );
  assert.equal(data.byIssue.get(452).issue, null, 'an unreadable issue is reported as null');
  assert.deepEqual(data.byIssue.get(452).linkedPrs, []);
});

test('twenty-one slots used to exceed the GitHub node cap and are now split', () => {
  const slots = Array.from({ length: 21 }, (_, index) => ({
    issue: 600 + index,
    branch: `600-slot-${index}`,
  }));

  // The count GitHub rejected on 10 Nov 2026: one query for 21 slots.
  assert.equal(tickNodeCost(21, true), 555_090);
  assert.ok(tickNodeCost(21, true) > TICK_NODE_BUDGET);

  const plans = planTickQueries(slots);
  assert.ok(plans.length > 1, 'the registry no longer fits in one request');
  assert.equal(plans[0].includeQueue, true);
  assert.ok(plans.slice(1).every((plan) => plan.includeQueue === false));

  const seen = [];
  for (const plan of plans) {
    assert.ok(
      tickNodeCost(plan.aliases.length, plan.includeQueue) <= TICK_NODE_BUDGET,
      'each request stays under the budget',
    );
    if (!plan.includeQueue) {
      assert.ok(!plan.query.includes('go: issues'));
      assert.ok(!plan.query.includes('claimed: issues'));
    }
    seen.push(...plan.aliases.map((alias) => alias.issue));
  }
  assert.deepEqual(
    seen,
    slots.map((slot) => slot.issue),
  );
});

test('a follow-up batch keeps the first queues when aliases restart', () => {
  const first = normalizeTickData(
    {
      data: {
        repository: {
          go: { nodes: [{ number: 9, title: 'queued', createdAt: 'x', labels: { nodes: [] } }] },
          claimed: {
            nodes: [{ number: 10, title: 'held', labels: { nodes: [{ name: '1. claimed' }] } }],
          },
          slot0Issue: {
            number: 404,
            state: 'OPEN',
            labels: { nodes: [] },
            comments: { nodes: [] },
            closedByPullRequestsReferences: { nodes: [] },
          },
          slot0Prs: { nodes: [{ number: 421, state: 'OPEN' }] },
        },
      },
    },
    [{ issue: 404, issueAlias: 'slot0Issue', prsAlias: 'slot0Prs' }],
  );
  const second = normalizeTickData(
    {
      data: {
        repository: {
          slot0Issue: {
            number: 452,
            state: 'OPEN',
            labels: { nodes: [] },
            comments: { nodes: [] },
            closedByPullRequestsReferences: { nodes: [] },
          },
          slot0Prs: { nodes: [] },
        },
      },
    },
    [{ issue: 452, issueAlias: 'slot0Issue', prsAlias: 'slot0Prs' }],
  );

  assert.deepEqual(second.goIssues, []);
  assert.deepEqual(second.claimedIssues, []);

  const merged = mergeTickParts([
    { includeQueue: true, data: first },
    { includeQueue: false, data: second },
  ]);

  assert.deepEqual(
    merged.goIssues.map((issue) => issue.number),
    [9],
  );
  assert.deepEqual(merged.claimedIssues, [{ number: 10, title: 'held', labels: ['1. claimed'] }]);
  assert.equal(merged.byIssue.get(404).branchPrs[0].number, 421);
  assert.equal(merged.byIssue.get(452).issue.number, 452);
});

test('a handful of slots still travels in one request, queues included', () => {
  const plans = planTickQueries([
    { issue: 404, branch: '404-archive' },
    { issue: 452, branch: '452-oauth' },
  ]);
  assert.equal(plans.length, 1);
  assert.equal(plans[0].includeQueue, true);
  assert.match(plans[0].query, /go: issues\(/);
  assert.match(plans[0].query, /claimed: issues\(/);
});

test('an empty response does not throw', () => {
  const data = normalizeTickData(null, [{ issue: 1, issueAlias: 'a', prsAlias: 'b' }]);
  assert.equal(data.byIssue.get(1).issue, null);
  assert.deepEqual(data.goIssues, []);
  assert.deepEqual(data.claimedIssues, []);
});

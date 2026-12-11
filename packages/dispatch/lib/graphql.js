/**
 * GraphQL reads for one tick.
 *
 * The REST path cost one `gh` call per field per slot — a two-slot tick spent
 * about fifteen seconds waiting on sequential requests. A tick now reads
 * issues, pull requests, and the two queues through GraphQL. GitHub rejects a
 * query whose possible-node count exceeds 500,000, and parked slots stay in
 * this read, so the slots are split into requests that stay under that cap.
 * The normalizers below reshape each response into exactly what the REST
 * helpers used to return, so `pr-gate`, `pull-request`, `reconcile`, and
 * `decide` stay untouched. Outside these requests a tick reads GitHub only to
 * resolve `owner/name` (once per process) and to identify a numbered worktree
 * it has never seen.
 */
import { gh, repoSlug } from './gh.js';
import { LABEL_CLAIMED, LABEL_GO } from './labels.js';

/**
 * Newest-first page sizes. A tick only looks at comments past its stored
 * cursor, so the newest page is enough unless a slot collects more than this
 * between two ticks.
 *
 * shortcut: a slot that gets more than 100 new comments in one tick interval
 * drops the oldest of them; raise these if an issue ever gets that busy.
 */
const COMMENT_PAGE = 100;
const REVIEW_PAGE = 50;
const THREAD_PAGE = 50;
const THREAD_COMMENT_PAGE = 20;
const GO_PAGE = 50;
const CLAIMED_PAGE = 50;
const LINKED_PR_PAGE = 10;
const BRANCH_PR_PAGE = 10;
const CHECK_PAGE = 100;
const LABEL_PAGE = 50;

/**
 * GitHub rejects the query before it runs once the calculated node count
 * passes this. `tickNodeCost` matched a live rejection of 555,090 for 21
 * slots, so the budget below is the same count with margin.
 */
const GITHUB_NODE_LIMIT = 500_000;
export const TICK_NODE_BUDGET = 450_000;

if (TICK_NODE_BUDGET >= GITHUB_NODE_LIMIT) {
  throw new Error('TICK_NODE_BUDGET must stay under the GitHub node cap');
}

const COMMENT_FIELDS = 'nodes { databaseId body author { login } }';

const PR_FRAGMENT = `fragment PrFull on PullRequest {
  number
  state
  mergedAt
  mergeable
  headRefName
  comments(last: ${COMMENT_PAGE}) { ${COMMENT_FIELDS} }
  reviews(last: ${REVIEW_PAGE}) { nodes { databaseId body state author { login } } }
  reviewThreads(last: ${THREAD_PAGE}) {
    nodes { comments(last: ${THREAD_COMMENT_PAGE}) { ${COMMENT_FIELDS} } }
  }
  commits(last: 1) {
    nodes {
      commit {
        statusCheckRollup {
          contexts(first: ${CHECK_PAGE}) {
            nodes {
              __typename
              ... on CheckRun {
                name
                status
                conclusion
                checkSuite { workflowRun { databaseId workflow { name } } }
              }
              ... on StatusContext { context state }
            }
          }
        }
      }
    }
  }
}`;

const ISSUE_FRAGMENT = `fragment SlotIssue on Issue {
  number
  state
  title
  body
  labels(first: ${LABEL_PAGE}) { nodes { name } }
  comments(last: ${COMMENT_PAGE}) { ${COMMENT_FIELDS} }
  closedByPullRequestsReferences(first: ${LINKED_PR_PAGE}, includeClosedPrs: true) {
    nodes { ...PrFull }
  }
}`;

/**
 * GraphQL aliases for one slot. Index-based so a branch name can never
 * produce an invalid alias.
 *
 * @param {number} index
 */
function aliasesFor(index) {
  return {
    issue: `slot${index}Issue`,
    prs: `slot${index}Prs`,
    branch: `branch${index}`,
    number: `issue${index}`,
  };
}

/**
 * Nodes a connection can return: its own page, plus that page times the nodes
 * nested under each item. This is the sum GitHub reports as "possible nodes".
 *
 * @param {number} page
 * @param {number} [nestedPerNode]
 */
function connectionNodes(page, nestedPerNode = 0) {
  return page + page * nestedPerNode;
}

/** Nodes under one pull request, not counting the pull request node itself. */
function pullRequestInnerNodes() {
  return (
    COMMENT_PAGE +
    REVIEW_PAGE +
    connectionNodes(THREAD_PAGE, THREAD_COMMENT_PAGE) +
    connectionNodes(1, CHECK_PAGE)
  );
}

/** Nodes one slot adds: its issue fields, linked pull requests, and branch pull requests. */
function slotNodeCost() {
  const inner = pullRequestInnerNodes();
  return (
    connectionNodes(BRANCH_PR_PAGE, inner) +
    LABEL_PAGE +
    COMMENT_PAGE +
    connectionNodes(LINKED_PR_PAGE, inner)
  );
}

/** Nodes in the `go` and `1. claimed` queues. */
function queueNodeCost() {
  return connectionNodes(GO_PAGE, LABEL_PAGE) + connectionNodes(CLAIMED_PAGE, LABEL_PAGE);
}

/**
 * Possible nodes GitHub will charge for this many slots.
 *
 * @param {number} slotCount
 * @param {boolean} [includeQueue]
 */
export function tickNodeCost(slotCount, includeQueue = true) {
  const slots = slotCount * slotNodeCost();
  return includeQueue ? slots + queueNodeCost() : slots;
}

/**
 * Build one tick read. `includeQueue` is false on follow-up batches: the
 * queues are the same on every request, so only the first one asks for them.
 *
 * @param {Array<{ issue: number | string, branch: string }>} slots
 * @param {{ includeQueue?: boolean }} [options]
 * @returns {{ query: string, variables: Record<string, string | number>, aliases: Array<{ issue: number, issueAlias: string, prsAlias: string }> }}
 */
export function buildTickQuery(slots, options = {}) {
  const includeQueue = options.includeQueue !== false;
  /** @type {Record<string, string | number>} */
  const variables = {};
  /** @type {string[]} */
  const params = ['$owner: String!', '$name: String!'];
  /** @type {string[]} */
  const selections = [];
  if (includeQueue) {
    selections.push(
      `go: issues(first: ${GO_PAGE}, states: OPEN, labels: ["${LABEL_GO}"], orderBy: { field: CREATED_AT, direction: ASC }) {
      nodes { number title body createdAt labels(first: ${LABEL_PAGE}) { nodes { name } } }
    }`,
      `claimed: issues(first: ${CLAIMED_PAGE}, states: OPEN, labels: ["${LABEL_CLAIMED}"]) {
      nodes { number title labels(first: ${LABEL_PAGE}) { nodes { name } } }
    }`,
    );
  }
  /** @type {Array<{ issue: number, issueAlias: string, prsAlias: string }>} */
  const aliases = [];

  slots.forEach((slot, index) => {
    const alias = aliasesFor(index);
    params.push(`$${alias.branch}: String!`, `$${alias.number}: Int!`);
    variables[alias.branch] = slot.branch;
    variables[alias.number] = Number(slot.issue);
    selections.push(`${alias.issue}: issue(number: $${alias.number}) { ...SlotIssue }`);
    selections.push(
      `${alias.prs}: pullRequests(headRefName: $${alias.branch}, states: [OPEN, CLOSED, MERGED], first: ${BRANCH_PR_PAGE}, orderBy: { field: CREATED_AT, direction: DESC }) {
        nodes { ...PrFull }
      }`,
    );
    aliases.push({ issue: Number(slot.issue), issueAlias: alias.issue, prsAlias: alias.prs });
  });

  // GraphQL rejects an unused fragment, so an empty registry asks for the
  // `go` queue alone. Without this the first claim of a fresh registry fails.
  const fragments = slots.length ? `\n${ISSUE_FRAGMENT}\n${PR_FRAGMENT}` : '';
  const query = `query DispatchTick(${params.join(', ')}) {
  repository(owner: $owner, name: $name) {
${selections.join('\n')}
  }
}${fragments}`;

  return { query, variables, aliases };
}

/**
 * Split a tick into GraphQL requests that stay under `TICK_NODE_BUDGET`.
 * The first request carries the queues. A single slot that itself exceeds
 * the budget is still sent alone: shrinking the page sizes is then the only
 * remaining lever, and GitHub's error surfaces on that request.
 *
 * @param {Array<{ issue: number | string, branch: string }>} slots
 * @returns {Array<{ query: string, variables: Record<string, string | number>, aliases: Array<{ issue: number, issueAlias: string, prsAlias: string }>, includeQueue: boolean }>}
 */
export function planTickQueries(slots) {
  const slotCost = slotNodeCost();
  const queueCost = queueNodeCost();
  if (slots.length === 0) {
    return [{ ...buildTickQuery([]), includeQueue: true }];
  }

  /** @type {Array<{ query: string, variables: Record<string, string | number>, aliases: Array<{ issue: number, issueAlias: string, prsAlias: string }>, includeQueue: boolean }>} */
  const batches = [];
  let index = 0;
  let includeQueue = true;
  while (index < slots.length) {
    if (includeQueue && queueCost + slotCost > TICK_NODE_BUDGET) {
      batches.push({ ...buildTickQuery([]), includeQueue: true });
      includeQueue = false;
      continue;
    }
    const overhead = includeQueue ? queueCost : 0;
    const room = Math.max(1, Math.floor((TICK_NODE_BUDGET - overhead) / slotCost));
    const take = Math.min(room, slots.length - index);
    batches.push({
      ...buildTickQuery(slots.slice(index, index + take), { includeQueue }),
      includeQueue,
    });
    includeQueue = false;
    index += take;
  }
  return batches;
}

/**
 * GraphQL check contexts in the shape `gh pr view --json statusCheckRollup`
 * produced, because `pr-gate` reads that shape.
 *
 * @param {Array<Record<string, any>> | null | undefined} contexts
 * @returns {Array<Record<string, any>>}
 */
export function normalizeChecks(contexts) {
  if (!Array.isArray(contexts)) {
    return [];
  }
  return contexts.map((node) => {
    if (node?.__typename === 'StatusContext') {
      return { __typename: 'StatusContext', context: node.context, state: node.state };
    }
    const workflowRunId = node?.checkSuite?.workflowRun?.databaseId;
    return {
      __typename: 'CheckRun',
      name: node?.name,
      status: node?.status,
      conclusion: node?.conclusion,
      workflowName: node?.checkSuite?.workflowRun?.workflow?.name,
      ...(workflowRunId != null ? { workflowRunId } : {}),
    };
  });
}

/**
 * @param {{ nodes?: Array<Record<string, any>> } | null | undefined} connection
 * @returns {Array<{ id: number, body: string, user: { login: string | undefined } }>}
 */
export function normalizeComments(connection) {
  const nodes = connection?.nodes;
  if (!Array.isArray(nodes)) {
    return [];
  }
  return nodes
    .filter((node) => typeof node?.databaseId === 'number')
    .map((node) => ({
      id: node.databaseId,
      body: node.body || '',
      user: { login: node.author?.login },
    }));
}

/**
 * Inline review comments across every thread, flattened the way
 * `GET /pulls/{n}/comments` returned them.
 *
 * @param {{ nodes?: Array<{ comments?: { nodes?: Array<Record<string, any>> } }> } | null | undefined} connection
 */
export function normalizeReviewThreads(connection) {
  const threads = connection?.nodes;
  if (!Array.isArray(threads)) {
    return [];
  }
  return threads.flatMap((thread) => normalizeComments(thread?.comments));
}

/**
 * Reviews worth relaying: a rejection, or any review that carries a body.
 *
 * @param {{ nodes?: Array<Record<string, any>> } | null | undefined} connection
 */
export function normalizeReviews(connection) {
  const nodes = connection?.nodes;
  if (!Array.isArray(nodes)) {
    return [];
  }
  return nodes
    .filter((node) => typeof node?.databaseId === 'number')
    .filter((node) => node.state === 'CHANGES_REQUESTED' || (node.body || '').trim())
    .map((node) => ({
      id: node.databaseId,
      body: (node.body || '').trim() || `Review: ${node.state}`,
      user: { login: node.author?.login },
    }));
}

/**
 * One pull request in the shape `resolvePullRequestState` and `pr-gate` expect, with
 * its comments and reviews carried alongside.
 *
 * @param {Record<string, any> | null | undefined} node
 * @returns {import('./pull-request.js').PullRequestView | null}
 */
export function normalizePullRequest(node) {
  if (!node || typeof node.number !== 'number') {
    return null;
  }
  const rollup = node.commits?.nodes?.[0]?.commit?.statusCheckRollup;
  return {
    number: node.number,
    state: node.state,
    mergedAt: node.mergedAt,
    mergeable: node.mergeable,
    headRefName: node.headRefName,
    statusCheckRollup: normalizeChecks(rollup?.contexts?.nodes),
    comments: normalizeComments(node.comments),
    reviewComments: normalizeReviewThreads(node.reviewThreads),
    reviews: normalizeReviews(node.reviews),
  };
}

/**
 * @param {{ nodes?: Array<Record<string, any>> } | null | undefined} connection
 * @returns {import('./pull-request.js').PullRequestView[]}
 */
function normalizePullRequests(connection) {
  const nodes = connection?.nodes;
  if (!Array.isArray(nodes)) {
    return [];
  }
  return nodes.map(normalizePullRequest).filter((pr) => pr !== null);
}

/**
 * @param {Record<string, any> | null | undefined} node
 */
export function normalizeIssue(node) {
  if (!node) {
    return null;
  }
  return {
    number: node.number,
    state: node.state,
    title: node.title || '',
    body: node.body || '',
    labels: (node.labels?.nodes || []).map((label) => ({ name: label?.name })),
    comments: normalizeComments(node.comments),
    linkedPrs: normalizePullRequests(node.closedByPullRequestsReferences),
  };
}

/**
 * @param {{ nodes?: Array<Record<string, any>> } | null | undefined} connection
 */
export function normalizeGoIssues(connection) {
  const nodes = connection?.nodes;
  if (!Array.isArray(nodes)) {
    return [];
  }
  return nodes
    .filter((node) => typeof node?.number === 'number')
    .map((node) => ({
      number: node.number,
      title: node.title || '',
      body: node.body || '',
      createdAt: node.createdAt,
      labels: (node.labels?.nodes || []).map((label) => ({ name: label?.name })),
    }));
}

/**
 * Issues still carrying the claimed label, in the shape reconcile reads:
 * label names flattened to strings.
 *
 * @param {{ nodes?: Array<Record<string, any>> } | null | undefined} connection
 * @returns {import('./reconcile.js').ReconcileIssue[]}
 */
export function normalizeClaimedIssues(connection) {
  return (connection?.nodes || [])
    .filter((node) => typeof node?.number === 'number')
    .map((node) => ({
      number: node.number,
      title: node.title || '',
      labels: (node.labels?.nodes || []).map((label) => label?.name).filter(Boolean),
    }));
}

/**
 * Split one GraphQL response into per-slot views, the `go` queue and the
 * claimed issues reconcile adopts.
 *
 * @param {Record<string, any> | null | undefined} payload
 * @param {Array<{ issue: number, issueAlias: string, prsAlias: string }>} aliases
 */
export function normalizeTickData(payload, aliases) {
  const repository = payload?.data?.repository ?? payload?.repository ?? null;
  /** @type {Map<number, { issue: ReturnType<typeof normalizeIssue>, branchPrs: Array<Record<string, any>>, linkedPrs: Array<Record<string, any>> }>} */
  const byIssue = new Map();
  for (const alias of aliases) {
    const issue = normalizeIssue(repository?.[alias.issueAlias]);
    byIssue.set(alias.issue, {
      issue,
      branchPrs: normalizePullRequests(repository?.[alias.prsAlias]),
      linkedPrs: issue?.linkedPrs ?? [],
    });
  }
  return {
    byIssue,
    goIssues: normalizeGoIssues(repository?.go),
    claimedIssues: normalizeClaimedIssues(repository?.claimed),
  };
}

/** @type {Map<string, { owner: string, name: string }>} */
const slugCache = new Map();

/**
 * `owner/name` for a checkout. Constant for the life of a daemon, so the
 * lookup happens once.
 *
 * @param {string} root
 */
export function repoOwnerAndName(root) {
  const cached = slugCache.get(root);
  if (cached) {
    return cached;
  }
  const slug = repoSlug(root);
  const [owner, name] = slug.split('/');
  if (!owner || !name) {
    throw new Error(`Could not read owner/name from "${slug}"`);
  }
  const parsed = { owner, name };
  slugCache.set(root, parsed);
  return parsed;
}

/**
 * Run one planned query. A field-level GraphQL error (a deleted or moved
 * issue) answers with valid `data` plus `errors`, and `gh` still exits 1.
 * Without `keepStdoutOnFailure` the whole tick would stop reading GitHub for
 * as long as that one slot exists.
 *
 * @param {string} root
 * @param {string} owner
 * @param {string} name
 * @param {{ query: string, variables: Record<string, string | number>, aliases: Array<{ issue: number, issueAlias: string, prsAlias: string }> }} plan
 */
function executeTickQuery(root, owner, name, plan) {
  const args = [
    'api',
    'graphql',
    '-f',
    `query=${plan.query}`,
    '-f',
    `owner=${owner}`,
    '-f',
    `name=${name}`,
  ];
  for (const [key, value] of Object.entries(plan.variables)) {
    // -F types the value; -f keeps a branch that looks numeric a string.
    args.push(typeof value === 'number' ? '-F' : '-f', `${key}=${value}`);
  }
  const body = gh(args, { cwd: root, keepStdoutOnFailure: true });
  const payload = body ? JSON.parse(body) : null;
  if (!payload?.data?.repository) {
    throw new Error(payload?.errors?.[0]?.message || 'GitHub returned no repository data');
  }
  return payload;
}

/**
 * Fold batch responses into one tick read. A follow-up batch omits the
 * queues, and `normalizeTickData` then reports them empty; only a batch that
 * asked for the queues may replace them. Aliases restart at `slot0` in every
 * batch, so slots are keyed by issue number.
 *
 * @param {Array<{ includeQueue: boolean, data: ReturnType<typeof normalizeTickData> }>} parts
 */
export function mergeTickParts(parts) {
  /** @type {Map<number, { issue: ReturnType<typeof normalizeIssue>, branchPrs: Array<Record<string, any>>, linkedPrs: Array<Record<string, any>> }>} */
  const byIssue = new Map();
  let goIssues = /** @type {ReturnType<typeof normalizeGoIssues>} */ ([]);
  let claimedIssues = /** @type {ReturnType<typeof normalizeClaimedIssues>} */ ([]);
  for (const part of parts) {
    for (const [issue, view] of part.data.byIssue) {
      byIssue.set(issue, view);
    }
    if (part.includeQueue) {
      goIssues = part.data.goIssues;
      claimedIssues = part.data.claimedIssues;
    }
  }
  return { byIssue, goIssues, claimedIssues };
}

/**
 * Everything a tick reads from GitHub. One request when the slots fit,
 * otherwise several, merged into the same shape.
 *
 * @param {string} root
 * @param {Array<{ issue: number, branch: string }>} slots
 */
export function fetchTickData(root, slots) {
  const { owner, name } = repoOwnerAndName(root);
  const plans = planTickQueries(slots);
  return mergeTickParts(
    plans.map((plan) => ({
      includeQueue: plan.includeQueue,
      data: normalizeTickData(executeTickQuery(root, owner, name, plan), plan.aliases),
    })),
  );
}

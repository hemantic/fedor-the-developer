/** @typedef {'agent_question'|'series_dependency'|'resume_budget_exhausted'|'quality_exhausted'|'worktree_dirty'|'infra'|'operator'} ParkClass */

export const PARK_CLASSES = /** @type {const} */ ([
  'agent_question',
  'series_dependency',
  'resume_budget_exhausted',
  'quality_exhausted',
  'worktree_dirty',
  'infra',
  'operator',
]);

/**
 * @param {import('./registry.js').Slot} slot
 */
export function isResumeBudgetPark(slot) {
  const park = slot.parkClass;
  return park === 'resume_budget_exhausted' || park === 'quality_exhausted';
}

/**
 * @param {string} prompt
 * @returns {'ci'|'prepush'|'conflict'|null}
 */
export function resumeBucketForPrompt(prompt) {
  if (prompt === 'fix-conflict' || prompt === 'conflict') {
    return 'conflict';
  }
  if (prompt === 'fix-prepush') {
    return 'prepush';
  }
  if (prompt === 'fix-ci' || prompt === 'resume') {
    return 'ci';
  }
  return null;
}

/**
 * @param {string} prompt
 * @returns {ParkClass | null}
 */
export function parkClassForSpentPrompt(prompt) {
  const bucket = resumeBucketForPrompt(prompt);
  if (!bucket) {
    return null;
  }
  if (bucket === 'ci') {
    return 'quality_exhausted';
  }
  return 'resume_budget_exhausted';
}

/**
 * @typedef {Pick<
 *   import('./decide.js').Observations,
 *   'maxResumes' | 'resumesUsed' | 'prepushResumesUsed' | 'conflictResumesUsed' | 'ciLastChanceUsed'
 * >} ResumeBudgetObs
 */

/**
 * @param {string} prompt
 * @param {ResumeBudgetObs} obs
 * @param {string} baseReason
 */
export function formatResumeBudgetParkReason(prompt, obs, baseReason) {
  const bucket = resumeBucketForPrompt(prompt) || 'ci';
  const cap = obs.maxResumes ?? 4;
  const used =
    bucket === 'conflict'
      ? (obs.conflictResumesUsed ?? 0)
      : bucket === 'prepush'
        ? (obs.prepushResumesUsed ?? 0)
        : (obs.resumesUsed ?? 0);
  const lastChance = bucket === 'ci' ? (obs.ciLastChanceUsed ? 'yes' : 'no') : 'n/a';
  return [
    baseReason,
    `Resume budget exhausted (${bucket}: ${used}/${cap}; CI last chance used: ${lastChance}).`,
    'Comment on this issue or `/retry` once to send a single follow-up batch to the agent.',
    'Add `/new batch` on a comment to force another follow-up after the agent finishes.',
  ].join(' ');
}

/**
 * CI budget spent, including the stronger-model last chance. The slot is
 * blocked instead of waiting in needs_input for a comment nudge. One
 * follow-up still requires an explicit `/retry` or `/new batch`.
 *
 * @param {ResumeBudgetObs} obs
 * @param {string} baseReason
 */
export function formatQualityExhaustedBlockedReason(obs, baseReason) {
  const cap = obs.maxResumes ?? 4;
  const used = obs.resumesUsed ?? 0;
  return [
    baseReason,
    `Resume budget exhausted (ci: ${used}/${cap}; CI last chance used: yes).`,
    'Dispatch blocked this slot. Automated CI rework is spent, including the last chance.',
    'Comment `/retry` to send one follow-up (budgets reset).',
    'Add `/new batch` to force another follow-up after that run finishes.',
  ].join(' ');
}

/**
 * Prepush and conflict buckets have no stronger-model last chance; spent
 * budgets block the slot like CI after its last chance.
 *
 * @param {string} prompt
 * @param {ResumeBudgetObs} obs
 * @param {string} baseReason
 */
export function formatResumeBudgetExhaustedBlockedReason(prompt, obs, baseReason) {
  const bucket = resumeBucketForPrompt(prompt) || 'prepush';
  const cap = obs.maxResumes ?? 4;
  const used =
    bucket === 'conflict'
      ? (obs.conflictResumesUsed ?? 0)
      : bucket === 'prepush'
        ? (obs.prepushResumesUsed ?? 0)
        : (obs.resumesUsed ?? 0);
  const bucketLabel = bucket === 'conflict' ? 'conflict' : bucket === 'prepush' ? 'prepush' : 'ci';
  return [
    baseReason,
    `Resume budget exhausted (${bucketLabel}: ${used}/${cap}).`,
    `Dispatch blocked this slot. Automated ${bucketLabel} rework is spent.`,
    'Comment `/retry` to send one follow-up (budgets reset).',
    'Add `/new batch` to force another follow-up after that run finishes.',
  ].join(' ');
}

/**
 * @param {string} [text]
 * @returns {{ dependsOn: number, label: string } | null}
 */
export function detectSeriesDependency(text) {
  const raw = String(text || '');
  const patterns = [
    /\bblocked\s+on\s+#(\d+)\b/i,
    /\bdepends?\s+on\s+#(\d+)\b/i,
    /\bwait(?:ing)?\s+for\s+#(\d+)\b/i,
    /\bafter\s+#(\d+)\s+(?:lands?|merges?)\b/i,
    /\b#(\d+)\s+must\s+(?:land|merge)\s+first\b/i,
  ];
  for (const pattern of patterns) {
    const match = raw.match(pattern);
    if (match?.[1]) {
      const dependsOn = Number(match[1]);
      if (Number.isFinite(dependsOn) && dependsOn > 0) {
        return { dependsOn, label: match[0] };
      }
    }
  }
  return null;
}

/**
 * @param {import('./decide.js').Comment[]} comments
 */
export function operatorRequestedNewBatch(comments) {
  return (comments || []).some((comment) => /^\s*\/new\s+batch\b/i.test(comment.body || ''));
}

/**
 * @param {{
 *   reason?: string,
 *   parkClass?: ParkClass | null,
 *   parkDetail?: string | null,
 *   agentNeedsInput?: boolean,
 *   prompt?: string,
 *   failureClass?: string | null,
 *   worktreeDirty?: boolean,
 *   publishStatus?: string | null,
 * }} ctx
 * @returns {{ parkClass: ParkClass, parkDetail: string | null }}
 */
export function classifyPark(ctx) {
  if (ctx.parkClass) {
    return { parkClass: ctx.parkClass, parkDetail: ctx.parkDetail || null };
  }
  if (ctx.worktreeDirty) {
    return { parkClass: 'worktree_dirty', parkDetail: null };
  }
  const reason = String(ctx.reason || '');
  const series = detectSeriesDependency(reason);
  if (series) {
    return { parkClass: 'series_dependency', parkDetail: String(series.dependsOn) };
  }
  // Outcome and legacy banners say the agent asked a question. That wins over
  // a Quality mention inside the question text so improve does not count it
  // as an anonymous quality park.
  if (ctx.agentNeedsInput || /asked a question/i.test(reason)) {
    return { parkClass: 'agent_question', parkDetail: null };
  }
  const spent = ctx.prompt ? parkClassForSpentPrompt(ctx.prompt) : null;
  if (spent) {
    return { parkClass: spent, parkDetail: resumeBucketForPrompt(ctx.prompt) };
  }
  if (/Quality failed|Quality \/ check failed/i.test(reason)) {
    return { parkClass: 'quality_exhausted', parkDetail: 'ci' };
  }
  if (/prepush still fails|prepush failed/i.test(reason)) {
    return { parkClass: 'resume_budget_exhausted', parkDetail: 'prepush' };
  }
  if (/conflicts with the base branch/i.test(reason)) {
    return { parkClass: 'resume_budget_exhausted', parkDetail: 'conflict' };
  }
  if (/Resume budget|resume budget|time limit/i.test(reason)) {
    return { parkClass: 'resume_budget_exhausted', parkDetail: null };
  }
  if (ctx.failureClass === 'infra' || /infrastructure/i.test(reason)) {
    return { parkClass: 'infra', parkDetail: null };
  }
  if (ctx.publishStatus === 'vendor-infra-failed') {
    return { parkClass: 'infra', parkDetail: 'vendor' };
  }
  if (ctx.publishStatus === 'format-failed') {
    return { parkClass: 'infra', parkDetail: 'format' };
  }
  if (/Pull request was closed|waiting for instructions/i.test(reason)) {
    return { parkClass: 'operator', parkDetail: null };
  }
  if (reason.trim()) {
    return { parkClass: 'agent_question', parkDetail: null };
  }
  return { parkClass: 'operator', parkDetail: null };
}

/**
 * @param {ParkClass | string | undefined} parkClass
 */
export function isQualityOrBudgetParkClass(parkClass) {
  return parkClass === 'quality_exhausted' || parkClass === 'resume_budget_exhausted';
}

/**
 * High when the reason text matches a specific park pattern. Generic
 * fallbacks (`agent_question` / `operator` with no marker) are low so
 * backfill can log them without treating the label as certain.
 *
 * @param {string} reason
 * @param {{ parkClass: ParkClass }} meta
 * @returns {'high'|'low'}
 */
export function parkReasonConfidence(reason, meta) {
  const trimmed = String(reason || '').trim();
  if (!trimmed) {
    return 'low';
  }
  if (meta.parkClass === 'agent_question' && !/asked a question/i.test(trimmed)) {
    return 'low';
  }
  if (
    meta.parkClass === 'operator' &&
    !/Pull request was closed|waiting for instructions/i.test(trimmed)
  ) {
    return 'low';
  }
  return 'high';
}

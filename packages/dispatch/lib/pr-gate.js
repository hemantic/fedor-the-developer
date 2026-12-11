const FAILED = new Set(['FAILURE', 'CANCELLED', 'TIMED_OUT', 'STARTUP_FAILURE']);
const OK = new Set(['SUCCESS', 'NEUTRAL', 'SKIPPED']);

/**
 * GitHub Actions workflow run is still queued or executing (not a terminal verdict).
 *
 * @param {string|null|undefined} status
 */
export function qualityWorkflowInFlight(status) {
  const s = String(status || '').toLowerCase();
  return (
    s === 'queued' || s === 'in_progress' || s === 'pending' || s === 'waiting' || s === 'requested'
  );
}

/**
 * Only Quality workflow checks. Never fall back to Codacy or other apps —
 * an empty Quality pool is `absent`, not green.
 *
 * @param {Array<{ name?: string, status?: string, conclusion?: string | null, workflowName?: string }> | null | undefined} checks
 * @returns {Array<{ name?: string, status?: string, conclusion?: string | null, workflowName?: string }>}
 */
function qualityChecks(checks) {
  if (!Array.isArray(checks)) {
    return [];
  }
  // Strict match only. Codacy and other apps often ship an empty workflowName;
  // treating that as Quality left the gate pending forever on ACTION_REQUIRED.
  return checks.filter((check) => check.workflowName === 'Quality');
}

/**
 * Quality gate for the PR head. A completed Quality job that failed makes
 * the gate failed even when the aggregate `check` job never started (runner
 * stall). Green requires every Quality job to have succeeded — including
 * `check` when it is present, or every leaf job when the workflow no longer
 * publishes a `check` aggregate.
 *
 * @param {Array<{ name?: string, status?: string, conclusion?: string | null, workflowName?: string }> | null | undefined} checks
 * @param {{ runConclusion?: string | null, runStatus?: string | null }} [run]
 * @returns {'absent' | 'pending' | 'failed' | 'green'}
 */
export function qualityGateState(checks, run = {}) {
  if (
    run.runStatus === 'completed' &&
    run.runConclusion &&
    !OK.has(String(run.runConclusion).toUpperCase())
  ) {
    return 'failed';
  }
  if (run.runStatus === 'completed' && OK.has(String(run.runConclusion || '').toUpperCase())) {
    return 'green';
  }

  const pool = qualityChecks(checks);
  if (pool.length === 0) {
    return 'absent';
  }

  // While the workflow run is still queued or executing, a cancelled sibling
  // job (e.g. merge-queue runner preemption) is not a final gate verdict until
  // every Quality job has finished.
  if (
    qualityWorkflowInFlight(run.runStatus) &&
    pool.some((check) => check.status !== 'COMPLETED')
  ) {
    return 'pending';
  }

  // Without a workflow status (GraphQL rollup only), unfinished jobs and
  // cancelled siblings are merge-runner preemption — not a final failure.
  const leavesEarly = pool.filter((check) => check.name !== 'check');
  const gateEarly = pool.find((check) => check.name === 'check');
  const staleCheckOnly =
    gateEarly &&
    leavesEarly.length > 0 &&
    leavesEarly.every((check) => check.status === 'COMPLETED' && OK.has(check.conclusion)) &&
    gateEarly.status !== 'COMPLETED';
  if (!staleCheckOnly && pool.some((check) => check.status !== 'COMPLETED')) {
    const hardFail = pool.some(
      (check) =>
        check.status === 'COMPLETED' &&
        FAILED.has(String(check.conclusion || '').toUpperCase()) &&
        String(check.conclusion || '').toUpperCase() !== 'CANCELLED',
    );
    if (hardFail) {
      return 'failed';
    }
    return 'pending';
  }

  if (pool.some((check) => check.status === 'COMPLETED' && FAILED.has(check.conclusion))) {
    return 'failed';
  }

  const leaves = pool.filter((check) => check.name !== 'check');
  const gate = pool.find((check) => check.name === 'check');
  if (gate) {
    // New 4-job workflow has no aggregate `check`. A leftover queued `check`
    // from an older run on the same PR must not block once every leaf finished.
    if (
      leaves.length > 0 &&
      leaves.every((check) => check.status === 'COMPLETED' && OK.has(check.conclusion)) &&
      gate.status !== 'COMPLETED'
    ) {
      return 'green';
    }
    if (gate.status && gate.status !== 'COMPLETED') {
      return 'pending';
    }
    if (OK.has(gate.conclusion)) {
      return 'green';
    }
    if (FAILED.has(gate.conclusion)) {
      return 'failed';
    }
    return 'pending';
  }

  if (pool.some((check) => check.status && check.status !== 'COMPLETED')) {
    return 'pending';
  }
  if (pool.every((check) => OK.has(check.conclusion))) {
    return 'green';
  }
  return 'pending';
}

/**
 * Names of completed failing Quality jobs, for the resume prompt.
 *
 * @param {Array<{ name?: string, status?: string, conclusion?: string | null, workflowName?: string }> | null | undefined} checks
 * @returns {string[]}
 */
export function failedQualityCheckNames(checks) {
  return qualityChecks(checks)
    .filter((check) => check.status === 'COMPLETED' && FAILED.has(check.conclusion) && check.name)
    .map((check) => check.name);
}

/**
 * What to do with an implement/review slot once the SDK run is idle.
 * `resume` means start another run until the PR's Quality / check is green.
 *
 * @param {{ phase: string, runStatus: string, hasPr: boolean, gate: 'absent' | 'pending' | 'failed' | 'green' }} opts
 * @returns {'wait' | 'resume' | 'review'}
 */
export function implementFollowUp(opts) {
  if (opts.phase !== 'implement' && opts.phase !== 'review') {
    return 'wait';
  }
  if (opts.runStatus === 'running') {
    return 'wait';
  }
  if (!opts.hasPr) {
    return 'resume';
  }
  if (opts.gate === 'green') {
    return 'review';
  }
  if (opts.gate === 'failed') {
    return 'resume';
  }
  return 'wait';
}

/**
 * Whether a new operator comment should be sent to the SDK agent.
 * Review comments are implementation feedback: relay them and return the slot to implement.
 *
 * @param {{ phase: string, runStatus: string, hasAgent: boolean, commentCount: number }} opts
 * @returns {'wait' | 'plan' | 'implement'}
 */
export function operatorCommentAction(opts) {
  if (!opts.commentCount || !opts.hasAgent || opts.runStatus === 'running') {
    return 'wait';
  }
  if (opts.phase === 'plan' || opts.phase === 'awaiting_approve') {
    return 'plan';
  }
  if (opts.phase === 'implement' || opts.phase === 'review') {
    return 'implement';
  }
  return 'wait';
}

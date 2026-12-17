import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import {
  buildFixCiPrompt,
  buildFixConflictPrompt,
  buildFixPrepushPrompt,
  buildImplementPrompt,
  buildInitialPrompt,
  buildOperatorFollowUpPrompt,
  buildPlanRevisionPrompt,
  buildResumePrompt,
  cancelActiveRun,
  clearDeadLaunchPid,
  describeRun,
  readRunMeta,
  spawnAgentRun,
  stopLocalRun,
} from './agent.js';
import {
  agentIdForLaunch,
  ensureChatCatalog,
  recordChatFromMeta,
  writeChatsJson,
} from './chats.js';
import { infraPaused, noteInfraFailure, provisionFailureOutcome } from './backoff.js';
import {
  classifyQualityFailure,
  failureSignature,
  fetchCiFailureExcerpt,
  rerunFailedJobs,
} from './ci-fail.js';
import { finishSlot } from './cleanup.js';
import { cleanupOrphans, shouldRunOrphanCleanup } from './cleanup-orphans.js';
import { resolvePullRequestState } from './pull-request.js';
import { fetchTickData } from './graphql.js';
import {
  DISPATCH_BOT_MARKER,
  agentNeedsInput,
  commentRequestsApproval,
  commentRequestsLand,
  commentRequestsRetry,
  isBotUser,
  isOperatorComment,
} from './comments.js';
import { decide } from './decide.js';
import { noteSlotEvent } from './events.js';
import { classifyPark, formatResumeBudgetExhaustedBlockedReason } from './park-reason.js';
import {
  dependencyIssueOpen,
  followUpCountForIssue,
  seriesWaitIssueBody,
} from './series-dependency.js';
import { commentIssue, ensureDispatchLabelsOnce, ghJson, setIssueLabels } from './gh.js';
import {
  LABEL_BLOCKED,
  LABEL_GO,
  LABEL_LAND,
  LABEL_MQ_DROPPED,
  labelsForPhase,
  labelsToRemoveForPhase,
} from './labels.js';
import { appendDaemonLog, loadQueue, tickMergeQueue } from './land.js';
import { pidAlive } from './lock.js';
import { withLockAt } from './lock.js';
import {
  recordCiClass,
  recordCiWatchdog,
  recordFinishedRun,
  recordLaunch,
  recordPublish,
  recordStageComplete,
} from './metrics.js';
import { notifyOperator } from './notify.js';
import { readOutcome } from './outcome.js';
import {
  ciHoldMs,
  ciWatchdogMs,
  lockPath,
  maxResumes,
  maxSlots,
  strongerModelId,
} from './paths.js';
import { safeWriteFileAtomic } from './safe-fs.js';

/**
 * Record a launch counter without blocking PID bookkeeping.
 *
 * @param {string} root
 * @param {number} issue
 * @param {string} prompt
 */
export function recordLaunchBestEffort(root, issue, prompt) {
  try {
    recordLaunch(root, issue, prompt);
  } catch {
    // metrics are best-effort
  }
}

import { failedQualityCheckNames, qualityGateState } from './pr-gate.js';
import { publishSlot } from './publish.js';
import { remoteIssueBranch } from './carry.js';
import {
  markProvisionRunning,
  provisionJobFromSlot,
  readProvisionResult,
  recordProvisionResult,
  registerProvisioningSlot,
  spawnProvision,
} from './provision.js';
import { applyReconcile, collectReconcileInput, planReconcile } from './reconcile.js';
import {
  activeSlotCount,
  clearRateLimitIfElapsed,
  findSlot,
  loadRegistry,
  noteRateLimit,
  rateLimitPaused,
  saveRegistry,
  upsertSlot,
} from './registry.js';
import { headSha, maybeSpawnReviewer, reviewSpawnEligibility } from './review-run.js';
import { skipsPlan } from './labels.js';
import { issueMergeQueueView, mergeQueueStatusFingerprint } from './merge-queue-status.js';
import {
  formatStatusCommentBody,
  shouldUpsertStatusComment,
  upsertStatusComment,
} from './status-comment.js';
import { slotWaiting } from './status.js';
import {
  isHollowWorktree,
  repairHollowSlotWorktree,
  worktreeHasUncommittedChanges,
  writeSlotJson,
} from './worktree.js';
import { qualityWorkflowInFlight } from './pr-gate.js';

/**
 * @typedef {object} TickSummary
 * @property {number[]} cleaned
 * @property {number[]} updated
 * @property {number[]} claimed
 * @property {number[]} deferred
 * @property {number[]} blocked
 * @property {number[]} needsInput
 * @property {Record<string, any>} [mergeQueue]
 * @property {Record<string, any>} [gc]
 * @property {string} [mainGuardPaused]
 * @property {Array<{ issue?: number, step: string, error: string }>} errors
 */

/**
 * @typedef {object} SlotContext
 * @property {string} title
 * @property {string} body
 * @property {string} relay
 * @property {boolean} hasPr
 * @property {string[]} failedChecks
 * @property {string|number} [qualityRunId]
 * @property {string[]} labels
 * @property {Array<{ id: number, body: string }>} freshIssue
 * @property {Array<{ id: number, body: string }>} freshReview
 * @property {Array<{ id: number, body: string }>} freshPrDiscussion
 * @property {Array<{ id: number, body: string }>} freshPrReviews
 * @property {string|null} [prUrl]
 */

/**
 * @param {string} root
 * @param {{ waitMs?: number }} [opts]
 */
export async function tick(root, opts = {}) {
  return withLockAt(lockPath(root), () => tickUnlocked(root), { waitMs: opts.waitMs ?? 20_000 });
}

/**
 * @param {string} root
 */
async function tickUnlocked(root) {
  ensureDispatchLabelsOnce(root);
  const registry = loadRegistry(root);
  const summary = {
    cleaned: [],
    updated: [],
    claimed: [],
    deferred: [],
    blocked: [],
    needsInput: [],
    errors: [],
  };

  registry.infra = clearRateLimitIfElapsed(registry.infra);
  if (rateLimitPaused(registry.infra)) {
    summary.errors.push({
      step: 'fetch',
      error:
        `rate-limited until ${registry.infra.rateLimitedUntil}: ${registry.infra.rateLimitReason || ''}`.trim(),
    });
    summary.rateLimited = true;
    if (registry.slots[0]) {
      noteSlotEvent(root, registry.slots[0], 'rate_limit', {
        until: registry.infra.rateLimitedUntil,
        reason: registry.infra.rateLimitReason,
      });
    }
    saveRegistry(registry, root);
    return summary;
  }

  // Every slot's issue, its pull requests, the `go` queue and the claimed
  // issues reconcile adopts. The read is split so each GraphQL request stays
  // under GitHub's node cap. Reconcile only ever adds slots, so the ones read
  // here are still there when they are serviced below.
  let data;
  try {
    data = fetchTickData(
      root,
      registry.slots.map((slot) => ({ issue: slot.issue, branch: slot.branch })),
    );
    registry.infra = {
      ...registry.infra,
      rateLimitedUntil: null,
      rateLimitReason: null,
    };
  } catch (err) {
    const limited = noteRateLimit(registry.infra, err.message);
    if (limited.rateLimitedUntil) {
      registry.infra = limited;
      summary.rateLimited = true;
      if (registry.slots[0]) {
        noteSlotEvent(root, registry.slots[0], 'rate_limit', {
          until: limited.rateLimitedUntil,
          reason: limited.rateLimitReason,
        });
      }
    }
    summary.errors.push({ step: 'fetch', error: err.message });
    saveRegistry(registry, root);
    return summary;
  }

  try {
    const actions = planReconcile(collectReconcileInput(root, registry, data.claimedIssues));
    applyReconcile(root, registry, actions);
  } catch (err) {
    summary.errors.push({ step: 'reconcile', error: err.message });
  }

  for (const slot of [...registry.slots]) {
    try {
      if (!data.byIssue.has(slot.issue)) {
        // Adopted by the reconcile above, so this read predates it. The next
        // tick asks for it; nothing is wrong yet.
        continue;
      }
      const view = data.byIssue.get(slot.issue);
      if (!view?.issue) {
        // Still fold in a finished provision job: the issue read is what failed.
        consumeProvisionResult(root, registry, slot);
        summary.errors.push({ issue: slot.issue, step: 'service', error: 'issue not readable' });
        continue;
      }
      const changed = await serviceSlot(
        root,
        registry,
        slot,
        summary,
        /** @type {Parameters<typeof serviceSlot>[4]} */ (/** @type {unknown} */ (view)),
      );
      if (changed) {
        summary.updated.push(slot.issue);
      }
    } catch (err) {
      summary.errors.push({ issue: slot.issue, step: 'service', error: err.message });
    }
    saveRegistry(registry, root);
  }

  const guardBefore = loadQueue(root).mainGuard?.pausedClaiming;
  let mergeQueue;
  try {
    mergeQueue = await tickMergeQueue(root, registry);
    summary.mergeQueue = mergeQueue;
    observeMergeQueueEvents(root, registry, mergeQueue, guardBefore);
  } catch (err) {
    summary.errors.push({ step: 'merge-queue', error: err.message });
  }

  if (!mergeQueue?.mainGuard?.pausedClaiming) {
    claimGoIssues(root, registry, summary, data.goIssues);
  } else {
    // A main-guard pause is not a tick failure. Recording it as `errors`
    // made every paused tick look like `tick_errors` and spawned heal.
    summary.mainGuardPaused = mergeQueue.mainGuard.reason || 'main guard paused claiming';
  }

  const taken = new Set(registry.slots.map((slot) => slot.issue));
  summary.goRemaining = Array.isArray(data.goIssues)
    ? data.goIssues.filter((issue) => !taken.has(issue.number)).length
    : 0;
  summary.claimable = summary.goRemaining;

  if (shouldRunOrphanCleanup(root)) {
    try {
      summary.gc = cleanupOrphans(root);
    } catch (err) {
      summary.errors.push({ step: 'gc', error: err.message });
    }
  }

  saveRegistry(registry, root);
  return summary;
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {import('./registry.js').Slot} slot
 * @param {TickSummary} summary
 * @param {{ issue: Record<string, any>, branchPrs: import('./pull-request.js').PullRequestView[], linkedPrs: import('./pull-request.js').PullRequestView[] }} view
 */
async function serviceSlot(root, registry, slot, summary, view) {
  const previousPhase = slot.phase;
  consumeProvisionResult(root, registry, slot);

  const issueView = view.issue;
  const labels = (issueView?.labels || []).map((label) => label.name);
  const pull = resolvePullRequestState(view.branchPrs, view.linkedPrs);
  const issueComments = issueView?.comments || [];
  const reviewComments = pull.open?.reviewComments || [];
  const prDiscussionComments = pull.open?.comments || [];
  const prReviews = pull.open?.reviews || [];

  let worktreeExists = Boolean(slot.worktree && fs.existsSync(slot.worktree));
  if (worktreeExists && isHollowWorktree(slot.worktree)) {
    const repaired = repairHollowSlotWorktree(root, slot);
    if (repaired.repaired) {
      worktreeExists = fs.existsSync(slot.worktree);
    }
  }
  /** @type {{ status: import('./decide.js').Observations['runStatus'], timedOut: boolean, infra: boolean, launchInFlight: boolean, error?: string }} */
  let run = { status: 'unknown', timedOut: false, infra: false, launchInFlight: false, error: '' };
  /** @type {Record<string, any> | null} */
  let runMeta = null;
  ensureChatCatalog(slot);
  if (worktreeExists) {
    runMeta = readRunMeta(slot.worktree);
    clearDeadLaunchPid(slot, runMeta);
    if (runMeta?.runId) {
      if (runMeta.agentId) {
        recordChatFromMeta(slot, {
          agentId: runMeta.agentId,
          kind: runMeta.prompt || runMeta.stage || null,
          model: runMeta.model || null,
          createdAt: runMeta.startedAt || undefined,
        });
        writeChatsJson(slot.worktree, slot);
      }
      slot.runId = runMeta.runId;
      if (runMeta.status !== 'running') {
        slot.launch = undefined;
      }
    }
    run = await describeRun({
      worktree: slot.worktree,
      agentId: slot.agentId,
      runId: slot.runId,
      launchPid: slot.launch?.pid,
    });
    if (run.status === 'running' && !run.launchInFlight && runMeta?.runId) {
      slot.launch = undefined;
      registry.infra = { consecutiveStartFailures: 0, pausedUntil: null };
    }
  }

  if (run.infra && run.error && slot.infraSignature !== `${slot.runId || ''}:${run.error}`) {
    registry.infra = noteInfraFailure(registry.infra);
    slot.infraSignature = `${slot.runId || ''}:${run.error}`;
  }

  const freshIssue = issueComments.filter((comment) => comment.id > (slot.lastCommentId ?? 0));
  const freshReview = reviewComments.filter(
    (comment) => comment.id > (slot.lastReviewCommentId ?? 0),
  );
  const freshPrDiscussion = prDiscussionComments.filter(
    (comment) => comment.id > (slot.lastPrDiscussionCommentId ?? 0),
  );
  const freshPrReviews = prReviews.filter((review) => review.id > (slot.lastPrReviewId ?? 0));
  const operator = [...freshIssue, ...freshReview, ...freshPrDiscussion, ...freshPrReviews]
    .filter((comment) => {
      if (isBotUser(comment.user)) {
        return false;
      }
      return isOperatorComment(comment.body || '', comment.user);
    })
    .map((comment) => ({
      id: comment.id,
      body: comment.body || '',
      user: comment.user?.login,
      approve: commentRequestsApproval(comment.body),
      retry: commentRequestsRetry(comment.body),
      land: commentRequestsLand(comment.body),
    }));

  const qualityRun = pull.open?.qualityRun || {};
  const gate = pull.open
    ? qualityGateState(pull.open.statusCheckRollup, {
        runStatus: qualityRun.status,
        runConclusion: qualityRun.conclusion,
      })
    : 'absent';
  slot.lastGate = gate;
  if (qualityRun?.status) {
    slot.qualityRunStatus = qualityRun.status;
  } else if (gate !== 'pending') {
    slot.qualityRunStatus = undefined;
  }
  if (qualityRun?.id) {
    slot.qualityRunId = qualityRun.id;
  }
  maybeRecordFinishedRunMetrics(root, slot, runMeta);
  const runStatus = qualityRun?.status || slot.qualityRunStatus;
  if (gate === 'pending' && qualityWorkflowInFlight(runStatus)) {
    const nowIso = new Date().toISOString();
    slot.ciPendingSince = nowIso;
    if (slot.phase === 'awaiting_ci') {
      slot.awaitingCiSince = nowIso;
    }
  } else if (gate === 'pending') {
    if (!slot.ciPendingSince) {
      slot.ciPendingSince = new Date().toISOString();
    }
  } else {
    slot.ciPendingSince = undefined;
    slot.qualityRunStatus = undefined;
  }
  if (slot.phase === 'awaiting_ci') {
    if (!slot.awaitingCiSince) {
      slot.awaitingCiSince = new Date().toISOString();
    }
  } else if (slot.phase !== 'publishing') {
    slot.awaitingCiSince = undefined;
  }
  const ciHoldExpired = Boolean(
    slot.ciPendingSince && Date.now() - Date.parse(slot.ciPendingSince) >= ciHoldMs(),
  );
  const ciWatchdogExpired = Boolean(
    slot.phase === 'awaiting_ci' &&
    gate === 'absent' &&
    slot.awaitingCiSince &&
    Date.now() - Date.parse(slot.awaitingCiSince) >= ciWatchdogMs(),
  );

  const failedChecks = failedQualityCheckNames(pull.open?.statusCheckRollup);
  const failure = observeFailureClass(root, slot, gate, pull.open?.statusCheckRollup, qualityRun);
  const outcome =
    worktreeExists && run.status !== 'running' && !run.launchInFlight
      ? readOutcome(slot.worktree)
      : null;
  if (run.status === 'finished' && !run.launchInFlight) {
    slot.nudgeBatchPending = false;
  }
  const sig = failureSignature(failure.failedChecks.length ? failure.failedChecks : failedChecks);
  const sameFailureSignature = Boolean(
    sig && slot.lastFailureSignature && slot.lastFailureSignature === sig,
  );

  /** @type {import('./decide.js').Observations} */
  const observations = {
    runStatus: run.status,
    runTimedOut: Boolean(run.timedOut),
    launchInFlight: Boolean(run.launchInFlight),
    atCapacity: activeSlotCount(registry) >= maxSlots(),
    operatorComments: operator,
    approved: labels.includes('approved') || operator.some((comment) => comment.approve),
    retryRequested: labels.includes(LABEL_GO) || operator.some((comment) => comment.retry),
    landRequested: labels.includes(LABEL_LAND) || operator.some((comment) => comment.land),
    pullRequest: pull.state,
    issueClosed: issueView?.state === 'CLOSED',
    hasPr: Boolean(pull.open),
    gate,
    conflicting: pull.open?.mergeable === 'CONFLICTING',
    worktreeExists,
    provisionStatus: slot.provision?.status || 'idle',
    provisionAlive: Boolean(slot.provision?.pid && pidAlive(slot.provision.pid)),
    provisionAttempts: slot.provision?.attempts || 0,
    provisionBlocked: Boolean(slot.provision?.blocked),
    provisionInfra: Boolean(slot.provision?.status === 'error' && slot.provision?.infra),
    provisionError: slot.provision?.error || '',
    provisionReady:
      !slot.provision?.nextAttemptAt || Date.parse(slot.provision.nextAttemptAt) <= Date.now(),
    agentNeedsInput: freshIssue.some((comment) => agentNeedsInput(comment.body || '')),
    agentNeedsInputBodies: freshIssue
      .filter((comment) => agentNeedsInput(comment.body || ''))
      .map((comment) => comment.body || ''),
    resumesUsed: slot.resumesUsed || 0,
    prepushResumesUsed: slot.prepushResumesUsed || 0,
    conflictResumesUsed: slot.conflictResumesUsed || 0,
    maxResumes: maxResumes(),
    ciLastChanceUsed: Boolean(slot.ciLastChanceUsed),
    infraRunError: Boolean(run.infra && run.status === 'error'),
    infraPaused: infraPaused(registry.infra),
    prClosedWithoutMerge: Boolean(pull.prClosedWithoutMerge),
    worktreeDirty: worktreeExists && worktreeHasUncommittedChanges(slot.worktree),
    ciHoldExpired,
    outcome,
    failureClass: failure.class,
    failedChecks: failure.failedChecks.length ? failure.failedChecks : failedChecks,
    sameFailureSignature,
    ciWatchdogExpired,
    hasCommitsToPublish: worktreeExists && branchHasUnpushedCommits(slot.worktree),
    infraRerunUsed: Boolean(slot.infraRerunUsed),
    inheritedNotified: Boolean(slot.inheritedNotified),
    followUpCount: followUpCountForIssue(root, slot.issue),
    seriesDependencyResolved: seriesDependencySatisfied(root, slot),
  };

  const decision = decide(slot, observations);
  if (
    (decision.phase === 'needs_input' || decision.phase === 'awaiting_series') &&
    previousPhase !== decision.phase
  ) {
    summary.needsInput.push(slot.issue);
  }
  if (decision.phase === 'blocked' && previousPhase !== 'blocked') {
    summary.blocked.push(slot.issue);
  }

  const context = {
    title: issueView?.title || '',
    body: issueView?.body || issueView?.title || '',
    relay: operator
      .filter((comment) => !comment.approve)
      .map((comment) => `@${comment.user ?? 'user'}:\n${comment.body}`)
      .join('\n\n'),
    hasPr: observations.hasPr,
    failedChecks: observations.failedChecks || failedChecks,
    qualityRunId: qualityRun.id || slot.qualityRunId,
    labels,
    freshIssue,
    freshReview,
    freshPrDiscussion,
    freshPrReviews,
    prUrl: pull.open?.number ? `PR #${pull.open.number}` : null,
  };

  await applyDecision(root, registry, slot, decision, observations, context, previousPhase);

  if (slot.worktree && worktreeExists) {
    const phaseChangedForReview = decision.phase !== previousPhase;
    if (decision.phase !== 'review' && previousPhase === 'review') {
      slot.reviewGreenSha = undefined;
    }
    if (decision.phase === 'review' && observations.gate === 'green') {
      const currentHead = headSha(slot.worktree);
      const elig = reviewSpawnEligibility({
        phase: decision.phase,
        gate: observations.gate,
        phaseChanged: phaseChangedForReview,
        worktreeHead: currentHead,
        reviewGreenSha: slot.reviewGreenSha,
      });
      if (elig.entering && elig.greenSha) {
        slot.reviewGreenSha = elig.greenSha;
      }
      if (elig.eligible && elig.greenSha) {
        try {
          const review = maybeSpawnReviewer({
            worktree: slot.worktree,
            issue: slot.issue,
            title: context.title,
            body: context.body,
            head: elig.greenSha,
          });
          if (review.started) {
            noteSlotEvent(root, slot, 'review_spawn', {
              pid: review.pid ?? null,
              model: review.model || null,
              runner: 'codex',
            });
          } else if (
            review.skipped &&
            review.skipped !== 'already-done' &&
            review.skipped !== 'no-head' &&
            review.skipped !== 'scope-empty'
          ) {
            noteSlotEvent(root, slot, 'review_skip', {
              reason: review.skipped,
              error: review.error || null,
              model: review.model || null,
            });
          }
        } catch (err) {
          noteSlotEvent(root, slot, 'review_skip', {
            reason: 'spawn-failed',
            error: err?.message || String(err),
          });
        }
      }
    }
  }

  if (findSlot(registry, slot.issue)) {
    if (decision.phase === 'review' && !observations.conflicting) {
      slot.conflictResumesUsed = 0;
    }
  }

  if (!findSlot(registry, slot.issue)) {
    return previousPhase !== 'cleanup';
  }

  const phaseChanged = decision.phase !== previousPhase;
  const unparkedFalseNeedsInput =
    previousPhase === 'needs_input' &&
    (decision.phase === 'review' || decision.phase === 'publishing');
  if (unparkedFalseNeedsInput) {
    const park = slot.parkClass || 'none';
    const reason = String(slot.needsInputReason || '')
      .replace(/\s+/g, ' ')
      .slice(0, 160);
    appendDaemonLog(
      root,
      `unpark #${slot.issue}: false needs_input on green Quality (park=${park}, reason=${reason || 'empty'})`,
    );
  }
  if (
    decision.phase !== 'needs_input' &&
    decision.phase !== 'blocked' &&
    decision.phase !== 'awaiting_series'
  ) {
    slot.needsInputReason = undefined;
    slot.parkClass = undefined;
    slot.parkDetail = undefined;
    slot.seriesDependsOn = undefined;
    slot.parkClassAtPark = undefined;
  }
  if (phaseChanged) {
    /** @type {Record<string, unknown>} */
    const phasePayload = { from: previousPhase, to: decision.phase };
    if (
      (decision.phase === 'needs_input' ||
        decision.phase === 'awaiting_series' ||
        decision.phase === 'blocked') &&
      slot.parkClass
    ) {
      phasePayload.park_class = slot.parkClass;
      phasePayload.park_detail = slot.parkDetail || null;
      phasePayload.reason = slot.needsInputReason || null;
    }
    noteSlotEvent(root, slot, 'phase', phasePayload);
    recordStageComplete(root, {
      issue: slot.issue,
      from: previousPhase,
      to: decision.phase,
      claimedAt: slot.claimedAt || null,
      worktree: slot.worktree || null,
    });
    if (decision.phase === 'landing') {
      noteSlotEvent(root, slot, 'land_enqueue', { from: previousPhase });
    }
  }
  if (failure.class && failure.class !== (slot.lastFailureClass || null)) {
    noteSlotEvent(root, slot, 'ci_class', {
      class: failure.class,
      checks: failure.failedChecks,
    });
    slot.lastFailureClass = failure.class;
    recordCiClass(root, failure.class);
  }
  const parked =
    (decision.phase === 'needs_input' || decision.phase === 'awaiting_series') &&
    (previousPhase !== decision.phase ||
      decision.actions.some((a) => a.type === 'comment' && a.kind === 'needs-input'));
  if (parked) {
    const meta = classifyPark({
      reason: slot.needsInputReason,
      parkClass: slot.parkClass,
      parkDetail: slot.parkDetail,
    });
    slot.parkClass = slot.parkClass || meta.parkClass;
    slot.parkDetail = slot.parkDetail ?? meta.parkDetail;
    slot.parkClassAtPark = slot.parkClass;
    if (decision.phase === 'awaiting_series' && slot.parkDetail && !slot.seriesDependsOn) {
      const dep = Number(slot.parkDetail);
      if (Number.isFinite(dep) && dep > 0) {
        slot.seriesDependsOn = dep;
      }
    }
    if (previousPhase !== decision.phase) {
      const label =
        decision.phase === 'awaiting_series'
          ? `Dispatch awaiting series on #${slot.issue}`
          : `Dispatch needs input on #${slot.issue}`;
      notifyOperator(root, `${label}: ${slot.needsInputReason || decision.phase}`);
    }
    noteSlotEvent(root, slot, 'needs_input', {
      reason: slot.needsInputReason || null,
      park_class: slot.parkClass,
      park_detail: slot.parkDetail || null,
    });
  }
  if (decision.phase === 'blocked' && previousPhase !== 'blocked') {
    const blockedNotice =
      slot.parkClass === 'quality_exhausted'
        ? `Dispatch blocked #${slot.issue} (quality_exhausted): ${slot.needsInputReason || 'CI budget spent'}`
        : slot.parkClass === 'resume_budget_exhausted'
          ? `Dispatch blocked #${slot.issue} (resume_budget_exhausted): ${slot.needsInputReason || 'Resume budget spent'}`
          : `Dispatch blocked #${slot.issue}`;
    notifyOperator(root, blockedNotice);
    noteSlotEvent(root, slot, 'blocked', {
      reason: slot.needsInputReason || null,
      park_class: slot.parkClass || null,
      park_detail: slot.parkDetail || null,
    });
  }
  const mergeQueue = loadQueue(root);
  const mergeQueueView = issueMergeQueueView({
    issue: slot.issue,
    slot,
    queue: mergeQueue,
    landRequested: observations.landRequested,
  });
  const mqFingerprint = mergeQueueStatusFingerprint(mergeQueueView);
  const mergeQueueChanged = mqFingerprint !== (slot.mergeQueueStatusKey || '');
  if (mergeQueueChanged) {
    slot.mergeQueueStatusKey = mqFingerprint;
  }
  if (shouldUpsertStatusComment(slot, { phaseChanged, mergeQueueChanged })) {
    try {
      const body = formatStatusCommentBody(slot, {
        waiting: slotWaiting(slot, run, mergeQueueView),
        prUrl: context.prUrl,
        failureClass: slot.lastFailureClass || failure.class,
        root,
        mergeQueueView,
      });
      upsertStatusComment(slot.issue, body, root, slot);
    } catch (err) {
      summary.errors.push({ issue: slot.issue, step: 'status-comment', error: err.message });
    }
  }

  syncPhaseLabels(root, slot, labels);
  syncMergeQueueLabels(root, slot, labels);
  if (worktreeExists || (slot.worktree && fs.existsSync(slot.worktree))) {
    writeSlotJson(slot.worktree, publicSlot(slot));
  }
  upsertSlot(registry, slot);
  return phaseChanged || decision.actions.length > 0;
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {import('./registry.js').Slot} slot
 */
function consumeProvisionResult(root, registry, slot) {
  let result = readProvisionResult(root, slot.issue);
  if (
    !result &&
    slot.provision?.status === 'running' &&
    slot.provision.pid &&
    !pidAlive(slot.provision.pid)
  ) {
    result = {
      ok: false,
      infra: false,
      error: 'provision process exited',
      stepsDone: slot.provision.steps || {},
    };
  }
  if (!result) {
    return;
  }
  recordProvisionResult(registry, slot, result);
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {import('./registry.js').Slot} slot
 * @param {import('./decide.js').Decision} decision
 * @param {import('./decide.js').Observations} observations
 * @param {SlotContext} context
 * @param {string} previousPhase
 */
async function applyDecision(root, registry, slot, decision, observations, context, previousPhase) {
  if (decision.actions.some((action) => action.type === 'cleanup')) {
    const markReady = decision.actions.some(
      (action) => action.type === 'cleanup' && action.markReady,
    );
    finishSlot(root, registry, slot, { markReady });
    return;
  }
  if (decision.actions.some((action) => action.type === 'drop')) {
    finishSlot(root, registry, slot, { markReady: false });
    return;
  }

  slot.phase = decision.phase;
  if (decision.phase === 'awaiting_ci' && !slot.awaitingCiSince) {
    slot.awaitingCiSince = new Date().toISOString();
  }
  if (slot.owner === 'chat' && observations.operatorComments.length) {
    appendInbox(
      slot.worktree,
      observations.operatorComments.map((comment) => ({
        id: comment.id,
        user: comment.user,
        body: comment.body,
        at: new Date().toISOString(),
      })),
    );
  }

  for (const action of decision.actions) {
    if (action.type === 'reset-resumes') {
      slot.resumesUsed = 0;
      slot.prepushResumesUsed = 0;
      slot.conflictResumesUsed = 0;
      slot.ciLastChanceUsed = false;
    } else if (action.type === 'spend-resume') {
      if (action.bucket === 'conflict') {
        slot.conflictResumesUsed = (slot.conflictResumesUsed || 0) + 1;
      } else if (action.bucket === 'prepush') {
        slot.prepushResumesUsed = (slot.prepushResumesUsed || 0) + 1;
      } else {
        slot.resumesUsed = (slot.resumesUsed || 0) + 1;
        if (observations.failedChecks?.length) {
          slot.lastFailureSignature = failureSignature(observations.failedChecks);
        }
      }
    } else if (action.type === 'mark-ci-last-chance') {
      slot.ciLastChanceUsed = true;
    } else if (action.type === 'mark-nudge-batch') {
      slot.nudgeBatchPending = true;
    } else if (action.type === 'cancel') {
      if (slot.worktree) {
        stopLocalRun(slot.worktree);
      }
      if (slot.agentId) {
        await cancelActiveRun({
          agentId: slot.agentId,
          runId: slot.runId,
          worktree: slot.worktree,
        });
      }
    } else if (action.type === 'comment') {
      commentIssue(slot.issue, operatorNotice(action, slot, context), root);
      if (action.kind === 'needs-input' || action.kind === 'blocked') {
        slot.needsInputReason = action.reason || '';
        const meta = classifyPark({
          reason: action.reason,
          parkClass: action.parkClass,
          parkDetail: action.parkDetail,
        });
        slot.parkClass = action.parkClass || meta.parkClass;
        slot.parkDetail = action.parkDetail ?? meta.parkDetail ?? undefined;
        slot.parkClassAtPark = slot.parkClass;
        if (action.parkClass === 'series_dependency' && action.parkDetail) {
          const dep = Number(action.parkDetail);
          if (Number.isFinite(dep) && dep > 0) {
            slot.seriesDependsOn = dep;
          }
        }
      }
      if (action.kind === 'inherited') {
        slot.inheritedNotified = true;
      }
    } else if (action.type === 'retry-provision') {
      if (previousPhase === 'blocked') {
        slot.provision = {
          ...(slot.provision || {}),
          attempts: 0,
          blocked: false,
          steps: slot.provision?.steps || {},
        };
      }
      const pid = spawnProvision(
        provisionJobFromSlot(slot, {
          root,
          title: context.title,
          body: context.body,
          startAgent: !action.infra,
        }),
      );
      markProvisionRunning(slot, pid);
    } else if (action.type === 'publish') {
      await applyPublish(root, slot, context, previousPhase);
    } else if (action.type === 'rerun-ci') {
      const runId = context.qualityRunId || slot.qualityRunId;
      if (runId) {
        try {
          rerunFailedJobs(root, runId);
          slot.infraRerunUsed = true;
        } catch (err) {
          commentIssue(
            slot.issue,
            [
              DISPATCH_BOT_MARKER,
              `Dispatch could not rerun Quality run ${runId}: ${err.message}`,
            ].join('\n'),
            root,
          );
        }
      }
    } else if (action.type === 'watchdog-ci') {
      applyCiWatchdog(root, slot);
    } else if (action.type === 'launch') {
      slot.ciPendingSince = undefined;
      if (action.prompt === 'fix-ci' && context.qualityRunId) {
        try {
          fetchCiFailureExcerpt(root, context.qualityRunId, { worktree: slot.worktree });
        } catch {
          // prompt still points at .dispatch/ci-failure.md when present
        }
      }
      const prompt = promptFor(action, slot, context);
      const launched = spawnAgentRun({
        worktree: slot.worktree,
        prompt,
        agentId: agentIdForLaunch(slot, action.prompt),
        model: action.strongerModel ? strongerModelId() : undefined,
        promptKind: action.prompt,
        stage: slot.phase,
        issue: slot.issue,
      });
      // PID bookkeeping must succeed even when metrics storage fails.
      slot.launch = { pid: launched.pid, startedAt: new Date().toISOString() };
      recordLaunchBestEffort(root, slot.issue, action.prompt || 'unknown');
      slot.infraSignature = undefined;
    } else if (action.type === 'release-to-sdk') {
      slot.ciPendingSince = undefined;
      slot.owner = 'sdk';
      slot.autoAgent = true;
      if (slot.phase !== 'plan') {
        slot.phase = 'implement';
      }
      const prompt = promptFor(action, slot, context);
      const launched = spawnAgentRun({
        worktree: slot.worktree,
        prompt,
        agentId: agentIdForLaunch(slot, action.prompt || 'release'),
        model: action.strongerModel ? strongerModelId() : undefined,
        promptKind: action.prompt,
        stage: slot.phase,
        issue: slot.issue,
      });
      slot.launch = { pid: launched.pid, startedAt: new Date().toISOString() };
      recordLaunchBestEffort(root, slot.issue, action.prompt || 'unknown');
      slot.infraSignature = undefined;
    } else if (action.type === 'advance-comments') {
      advanceCommentCursors(slot, context);
    }
  }
}

/**
 * @param {import('./decide.js').Action} action
 * @param {import('./registry.js').Slot} slot
 * @param {SlotContext} context
 */
function promptFor(action, slot, context) {
  const common = {
    issue: slot.issue,
    title: context.title,
    worktree: slot.worktree,
    body: context.body,
  };
  switch (action.prompt) {
    case 'implement':
      return buildImplementPrompt(common);
    case 'plan':
      return buildInitialPrompt({ ...common, fast: false });
    case 'plan-revision':
      return buildPlanRevisionPrompt(context.relay || '(no comment text)', slot.issue);
    case 'follow-up':
      return buildOperatorFollowUpPrompt({
        issue: slot.issue,
        title: context.title,
        relay: context.relay,
      });
    case 'conflict':
    case 'fix-conflict':
      return buildFixConflictPrompt({
        issue: slot.issue,
        title: context.title,
        body: context.body,
      });
    case 'fix-ci':
      return buildFixCiPrompt({
        issue: slot.issue,
        title: context.title,
        body: context.body,
        failedChecks: context.failedChecks,
      });
    case 'fix-prepush':
      return buildFixPrepushPrompt({
        issue: slot.issue,
        title: context.title,
        body: context.body,
      });
    case 'resume':
    default:
      return buildResumePrompt({
        issue: slot.issue,
        title: context.title,
        hasPr: context.hasPr,
        failedChecks: context.failedChecks,
      });
  }
}

/**
 * @param {import('./decide.js').Action} action
 * @param {import('./registry.js').Slot} slot
 * @param {SlotContext} context
 */
function operatorNotice(action, slot, context) {
  if (action.kind === 'blocked' && action.parkClass === 'quality_exhausted') {
    const checks = context.failedChecks?.length
      ? `Failing checks: ${context.failedChecks.join(', ')}.`
      : '';
    return [
      DISPATCH_BOT_MARKER,
      `Dispatch blocked #${slot.issue}: the CI resume budget is spent, including the last chance.`,
      '',
      action.reason || 'Quality could not be fixed automatically.',
      checks,
    ]
      .filter(Boolean)
      .join('\n');
  }
  if (action.kind === 'blocked' && action.parkClass === 'resume_budget_exhausted') {
    const bucket = action.parkDetail || 'prepush';
    const checks = context.failedChecks?.length
      ? `Failing checks: ${context.failedChecks.join(', ')}.`
      : '';
    return [
      DISPATCH_BOT_MARKER,
      `Dispatch blocked #${slot.issue}: the ${bucket} resume budget is spent.`,
      '',
      action.reason || 'Local checks could not be fixed automatically.',
      checks,
    ]
      .filter(Boolean)
      .join('\n');
  }
  if (action.kind === 'blocked') {
    return [
      DISPATCH_BOT_MARKER,
      `Dispatch blocked #${slot.issue} after repeated failures preparing the worktree.`,
      '',
      'Last error:',
      '',
      '```',
      action.reason || 'unknown',
      '```',
      '',
      'Comment `/retry` or add the `go` label to try again. This slot is not using an active worker.',
    ].join('\n');
  }
  if (action.parkClass === 'series_dependency' && action.parkDetail) {
    return seriesWaitIssueBody(Number(action.parkDetail), action.reason);
  }
  if (action.kind === 'inherited') {
    return [
      DISPATCH_BOT_MARKER,
      `Dispatch is waiting on origin/main for #${slot.issue}.`,
      '',
      action.reason || 'Quality failures match the base branch.',
      '',
      'No resume was spent. The slot stays in awaiting_ci until main is green or the failure becomes own.',
    ].join('\n');
  }
  if (action.parkClass === 'resume_budget_exhausted' || action.parkClass === 'quality_exhausted') {
    const bucket = action.parkDetail || 'ci';
    const cap = maxResumes();
    const used =
      bucket === 'conflict' || bucket === 'fix-conflict'
        ? slot.conflictResumesUsed || 0
        : bucket === 'prepush' || bucket === 'fix-prepush'
          ? slot.prepushResumesUsed || 0
          : slot.resumesUsed || 0;
    const checks = context.failedChecks?.length
      ? `Failing checks: ${context.failedChecks.join(', ')}.`
      : '';
    return [
      DISPATCH_BOT_MARKER,
      `Dispatch paused #${slot.issue} after the ${bucket} resume budget was spent.`,
      '',
      action.reason || 'The agent could not finish.',
      checks,
      `Spent bucket: ${bucket} (${used}/${cap}).`,
      `CI last chance used: ${slot.ciLastChanceUsed ? 'yes' : 'no'}.`,
      '',
      'Comment once or `/retry` to send a single follow-up batch to the agent (budgets reset).',
      'Add `/new batch` on a comment to force another follow-up after the agent finishes.',
    ]
      .filter(Boolean)
      .join('\n');
  }
  const checks = context.failedChecks?.length
    ? `Failing checks: ${context.failedChecks.join(', ')}.`
    : '';
  return [
    DISPATCH_BOT_MARKER,
    `Dispatch paused #${slot.issue} and is waiting for you.`,
    '',
    action.reason || 'The agent could not finish.',
    checks,
    `CI resume budget: ${slot.resumesUsed || 0}/${maxResumes()}` +
      (slot.ciLastChanceUsed ? ' (last chance used)' : '') +
      `.`,
    `Prepush resume budget: ${slot.prepushResumesUsed || 0}/${maxResumes()}.`,
    '',
    'Comment on this issue to continue. The comment is sent to the agent and the retry budgets reset.',
    'Add `/new batch` to force another follow-up batch after the agent finishes.',
  ]
    .filter(Boolean)
    .join('\n');
}

/**
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 * @param {string[]} labels
 */
function syncPhaseLabels(root, slot, labels) {
  if (slot.phase === 'cleanup') {
    return;
  }
  const desired = labelsForPhase(slot.phase);
  const remove = labelsToRemoveForPhase(slot.phase).filter((label) => labels.includes(label));
  const add = desired.filter((label) => !labels.includes(label));
  if (!add.length && !remove.length) {
    return;
  }
  setIssueLabels(slot.issue, add, remove, root);
}

/**
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 * @param {string[]} labels
 */
function syncMergeQueueLabels(root, slot, labels) {
  if (slot.phase === 'cleanup') {
    return;
  }
  const want = Boolean(slot.mergeQueueDrop);
  const has = labels.includes(LABEL_MQ_DROPPED);
  if (want === has) {
    return;
  }
  setIssueLabels(slot.issue, want ? [LABEL_MQ_DROPPED] : [], want ? [] : [LABEL_MQ_DROPPED], root);
}

function advanceCommentCursors(slot, context) {
  const issueMax = context.freshIssue.reduce(
    (max, comment) => Math.max(max, comment.id),
    slot.lastCommentId ?? 0,
  );
  const reviewMax = context.freshReview.reduce(
    (max, comment) => Math.max(max, comment.id),
    slot.lastReviewCommentId ?? 0,
  );
  const prDiscussionMax = (context.freshPrDiscussion || []).reduce(
    (max, comment) => Math.max(max, comment.id),
    slot.lastPrDiscussionCommentId ?? 0,
  );
  const prReviewMax = (context.freshPrReviews || []).reduce(
    (max, review) => Math.max(max, review.id),
    slot.lastPrReviewId ?? 0,
  );
  slot.lastCommentId = issueMax;
  slot.lastReviewCommentId = reviewMax;
  slot.lastPrDiscussionCommentId = prDiscussionMax;
  slot.lastPrReviewId = prReviewMax;
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {TickSummary} summary
 * @param {Array<Record<string, any>>} open
 */
function claimGoIssues(root, registry, summary, open) {
  if (!Array.isArray(open)) {
    return;
  }
  const taken = new Set(registry.slots.map((slot) => slot.issue));
  const pending = open
    .filter((issue) => !taken.has(issue.number))
    .sort((a, b) => String(a.createdAt).localeCompare(String(b.createdAt)));

  for (const issue of pending) {
    if (activeSlotCount(registry) >= maxSlots()) {
      summary.deferred.push(issue.number);
      break;
    }
    if (infraPaused(registry.infra)) {
      summary.deferred.push(issue.number);
      continue;
    }
    const key = String(issue.number);
    const state = registry.claims[key];
    const labels = (issue.labels || []).map((label) => label.name);
    if (state?.blocked && !labels.includes(LABEL_GO)) {
      summary.deferred.push(issue.number);
      continue;
    }
    if (state?.blocked && labels.includes(LABEL_GO)) {
      delete registry.claims[key];
    } else if (state?.nextAttemptAt && Date.parse(state.nextAttemptAt) > Date.now()) {
      summary.deferred.push(issue.number);
      continue;
    }
    try {
      const carriedBranch = remoteIssueBranch(root, issue.number);
      const slot = registerProvisioningSlot(registry, {
        root,
        issue: issue.number,
        title: issue.title,
        branch: carriedBranch || undefined,
        fast: skipsPlan(labels),
        autoAgent: true,
      });
      const pid = spawnProvision(
        provisionJobFromSlot(slot, {
          root,
          title: issue.title,
          body: issue.body || issue.title,
          startAgent: true,
        }),
      );
      markProvisionRunning(slot, pid);
      summary.claimed.push(issue.number);
      noteSlotEvent(root, slot, 'claimed', { title: issue.title });
    } catch (err) {
      const existing = findSlot(registry, issue.number);
      if (existing) {
        existing.provision = {
          ...(existing.provision || {}),
          status: 'error',
          error: err.message,
          infra: false,
          pid: null,
        };
        const outcome = provisionFailureOutcome(existing.provision.attempts || 0);
        existing.provision.attempts = outcome.failures;
        existing.provision.blocked = outcome.blocked;
        if (outcome.blocked) {
          existing.phase = 'blocked';
          summary.blocked.push(issue.number);
        }
      } else {
        const outcome = provisionFailureOutcome(state?.failures || 0);
        registry.claims[key] = {
          failures: outcome.failures,
          blocked: outcome.blocked,
          nextAttemptAt: outcome.delayMs
            ? new Date(Date.now() + outcome.delayMs).toISOString()
            : null,
          error: err.message,
        };
        if (outcome.blocked) {
          try {
            setIssueLabels(issue.number, [LABEL_BLOCKED], [LABEL_GO], root);
            commentIssue(
              issue.number,
              [
                DISPATCH_BOT_MARKER,
                `Dispatch blocked #${issue.number} after repeated failures starting the slot.`,
                '',
                err.message,
                '',
                'Add the `go` label to try again.',
              ].join('\n'),
              root,
            );
          } catch (labelErr) {
            summary.errors.push({ issue: issue.number, step: 'block', error: labelErr.message });
          }
          summary.blocked.push(issue.number);
        }
      }
      summary.errors.push({ issue: issue.number, step: 'claim', error: err.message });
    }
  }
}

function publicSlot(slot) {
  return {
    issue: slot.issue,
    branch: slot.branch,
    appUrl: slot.appUrl,
    owner: slot.owner,
    phase: slot.phase,
    fast: slot.fast,
    agentId: slot.agentId,
    primaryAgentId: slot.primaryAgentId,
    runId: slot.runId,
    port: slot.port,
    vitePort: slot.vitePort,
  };
}

/**
 * Record finished SDK runs once into metrics/runs.jsonl.
 *
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 * @param {Record<string, any> | null} meta
 */
function maybeRecordFinishedRunMetrics(root, slot, meta) {
  if (!meta || meta.metricsRecorded) {
    return;
  }
  if (!['finished', 'error', 'cancelled'].includes(meta.status)) {
    return;
  }
  try {
    recordFinishedRun(root, {
      issue: Number(meta.issue) || slot.issue,
      stage: meta.stage || slot.phase,
      prompt: meta.prompt || undefined,
      model: meta.model || undefined,
      startedAt: meta.startedAt,
      finishedAt: meta.finishedAt || new Date().toISOString(),
      status: meta.status,
      usage: meta.usage || null,
    });
    const next = { ...meta, metricsRecorded: true };
    const file = path.join(slot.worktree, '.dispatch', 'run-meta.json');
    safeWriteFileAtomic(root, file, `${JSON.stringify(next, null, 2)}\n`, 'approved');
  } catch {
    // metrics must not break the tick
  }
}

/**
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 */
function seriesDependencySatisfied(root, slot) {
  if (slot.phase !== 'awaiting_series') {
    return false;
  }
  const dep = slot.seriesDependsOn || Number(slot.parkDetail);
  if (!Number.isFinite(dep) || dep <= 0) {
    return false;
  }
  return !dependencyIssueOpen(root, dep);
}

function appendInbox(worktree, comments) {
  if (!worktree || !fs.existsSync(worktree)) {
    return;
  }
  const file = path.join(worktree, '.dispatch', 'inbox.md');
  fs.mkdirSync(path.dirname(file), { recursive: true });
  const lines = comments.map((comment) =>
    [`## comment ${comment.id} @${comment.user} (${comment.at})`, '', comment.body, ''].join('\n'),
  );
  fs.appendFileSync(file, `${lines.join('\n')}\n`);
}

/**
 * Publish can park needs_input without a decide phase transition.
 *
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 * @param {string} [previousPhase]
 */
function recordNeedsInputParkFromPublish(root, slot, previousPhase) {
  const meta = classifyPark({
    reason: slot.needsInputReason,
    parkClass: slot.parkClass,
    parkDetail: slot.parkDetail,
  });
  slot.parkClass = slot.parkClass || meta.parkClass;
  slot.parkDetail = slot.parkDetail ?? meta.parkDetail;
  slot.parkClassAtPark = slot.parkClass;
  if (previousPhase && previousPhase !== 'needs_input' && previousPhase !== 'awaiting_series') {
    noteSlotEvent(root, slot, 'phase', {
      from: previousPhase,
      to: 'needs_input',
      park_class: slot.parkClass,
      park_detail: slot.parkDetail || null,
      reason: slot.needsInputReason || null,
    });
  }
  noteSlotEvent(root, slot, 'needs_input', {
    reason: slot.needsInputReason || null,
    park_class: slot.parkClass,
    park_detail: slot.parkDetail || null,
  });
  notifyOperator(
    root,
    `Dispatch needs input on #${slot.issue}: ${slot.needsInputReason || 'publish'}`,
  );
}

/**
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 * @param {string} [previousPhase]
 */
function recordBlockedParkFromPublish(root, slot, previousPhase) {
  const meta = classifyPark({
    reason: slot.needsInputReason,
    parkClass: slot.parkClass,
    parkDetail: slot.parkDetail,
  });
  slot.parkClass = slot.parkClass || meta.parkClass;
  slot.parkDetail = slot.parkDetail ?? meta.parkDetail;
  slot.parkClassAtPark = slot.parkClass;
  if (previousPhase && previousPhase !== 'blocked') {
    noteSlotEvent(root, slot, 'phase', {
      from: previousPhase,
      to: 'blocked',
      park_class: slot.parkClass,
      park_detail: slot.parkDetail || null,
      reason: slot.needsInputReason || null,
    });
  }
  noteSlotEvent(root, slot, 'blocked', {
    reason: slot.needsInputReason || null,
    park_class: slot.parkClass,
    park_detail: slot.parkDetail || null,
  });
  notifyOperator(
    root,
    `Dispatch blocked #${slot.issue} (${slot.parkClass || 'blocked'}): ${slot.needsInputReason || 'publish'}`,
  );
}

/**
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 * @param {SlotContext} context
 * @param {string} [previousPhase]
 */
async function applyPublish(root, slot, context, previousPhase) {
  noteSlotEvent(root, slot, 'publish_start', {});
  const result = publishSlot({
    worktree: slot.worktree,
    issue: slot.issue,
    title: context.title,
    root,
  });
  if (result.status === 'ok') {
    noteSlotEvent(root, slot, 'publish_ok', { status: result.status });
    recordPublish(root, 'ok');
    slot.phase = 'awaiting_ci';
    slot.awaitingCiSince = new Date().toISOString();
    slot.ciPendingSince = new Date().toISOString();
    slot.infraRerunUsed = false;
    slot.inheritedNotified = false;
    return;
  }
  noteSlotEvent(root, slot, 'publish_fail', {
    status: result.status,
    error: result.error || null,
  });
  recordPublish(root, result.status || 'unknown');
  // Formatters are machine-side (pre-commit + publish make format). A format
  // tool crash is not something the SDK agent should burn resumes on.
  if (result.status === 'vendor-infra-failed') {
    slot.phase = 'needs_input';
    slot.needsInputReason = result.error || 'worktree composer vendor unusable';
    slot.parkClass = 'infra';
    slot.parkDetail = 'vendor';
    commentIssue(
      slot.issue,
      [
        DISPATCH_BOT_MARKER,
        `Dispatch could not publish #${slot.issue}: worktree Composer vendor/ is unusable.`,
        '',
        result.vendorRepaired
          ? 'Publish already ran `make setup-worktree` once to realign vendor/ with composer.lock; the tree is still broken.'
          : 'Publish checks vendor/autoload.php and vendor/bin/rector before format. The tree does not match composer.lock or cannot load.',
        'Run `make setup-worktree` in the issue worktree (or fix Composer on this machine), then comment to publish again.',
        'Uncommitted agent work in the worktree is unchanged.',
        '',
        result.error || result.status,
      ].join('\n'),
      root,
    );
    recordNeedsInputParkFromPublish(root, slot, previousPhase);
    return;
  }
  if (result.status === 'format-failed') {
    slot.phase = 'needs_input';
    const timedOut = Boolean(result.timedOut);
    slot.needsInputReason = timedOut
      ? 'make format timed out'
      : result.error || 'make format failed';
    slot.parkClass = 'infra';
    slot.parkDetail = 'format';
    commentIssue(
      slot.issue,
      timedOut
        ? [
            DISPATCH_BOT_MARKER,
            `Dispatch could not publish #${slot.issue}: make format timed out and was killed.`,
            '',
            'The formatter did not finish. That is not a style diff to apply by hand.',
            'Comment on this issue to publish again.',
          ].join('\n')
        : [
            DISPATCH_BOT_MARKER,
            `Dispatch could not publish #${slot.issue}: formatters failed.`,
            '',
            'Pint/Prettier run via git pre-commit; Rector via the dispatcher publish path.',
            'Agents should not run `make format`. Fix the tooling or tree, then comment to continue.',
            '',
            result.error || result.status,
          ].join('\n'),
      root,
    );
    recordNeedsInputParkFromPublish(root, slot, previousPhase);
    return;
  }
  if (result.status === 'prepush-failed') {
    const cap = maxResumes();
    slot.prepushResumesUsed = (slot.prepushResumesUsed || 0) + 1;
    if (slot.prepushResumesUsed >= cap) {
      const baseReason = result.error || 'prepush failed';
      slot.phase = 'blocked';
      slot.needsInputReason = formatResumeBudgetExhaustedBlockedReason(
        'fix-prepush',
        {
          maxResumes: cap,
          prepushResumesUsed: slot.prepushResumesUsed,
          conflictResumesUsed: slot.conflictResumesUsed || 0,
          resumesUsed: slot.resumesUsed || 0,
        },
        baseReason,
      );
      slot.parkClass = 'resume_budget_exhausted';
      slot.parkDetail = 'prepush';
      commentIssue(
        slot.issue,
        [
          DISPATCH_BOT_MARKER,
          `Dispatch blocked #${slot.issue}: the prepush resume budget is spent.`,
          '',
          slot.needsInputReason,
          result.prepushLog ? `\`\`\`\n${String(result.prepushLog).slice(0, 2000)}\n\`\`\`` : '',
        ]
          .filter(Boolean)
          .join('\n'),
        root,
      );
      recordBlockedParkFromPublish(root, slot, previousPhase);
      return;
    }
    slot.phase = 'implement';
    const prompt = buildFixPrepushPrompt({
      issue: slot.issue,
      title: context.title,
      body: context.body,
    });
    const launched = spawnAgentRun({
      worktree: slot.worktree,
      prompt,
      agentId: agentIdForLaunch(slot, 'fix-prepush'),
      promptKind: 'fix-prepush',
      stage: slot.phase,
      issue: slot.issue,
    });
    slot.launch = { pid: launched.pid, startedAt: new Date().toISOString() };
    recordLaunchBestEffort(root, slot.issue, 'fix-prepush');
    return;
  }
  slot.phase = 'needs_input';
  slot.parkClass = 'operator';
  slot.parkDetail = result.status || 'publish';
  commentIssue(
    slot.issue,
    [
      DISPATCH_BOT_MARKER,
      `Dispatch could not publish #${slot.issue}.`,
      '',
      result.error || result.status,
    ].join('\n'),
    root,
  );
  recordNeedsInputParkFromPublish(root, slot, previousPhase);
}

/**
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 */
function applyCiWatchdog(root, slot) {
  recordCiWatchdog(root);
  const push = spawnSync('git', ['push', 'origin', 'HEAD'], {
    cwd: slot.worktree,
    encoding: 'utf8',
    timeout: 120_000,
  });
  if (push.status === 0) {
    slot.awaitingCiSince = new Date().toISOString();
    return;
  }
  commentIssue(
    slot.issue,
    [
      DISPATCH_BOT_MARKER,
      `Dispatch watchdog: no Quality run for #${slot.issue} after ${Math.round(ciWatchdogMs() / 60000)} minutes.`,
      '',
      (push.stderr || push.stdout || 're-push failed').trim(),
    ].join('\n'),
    root,
  );
}

/**
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 * @param {'absent'|'pending'|'failed'|'green'} gate
 * @param {Array<Record<string, any>> | null | undefined} checks
 * @param {{ id?: string|number, status?: string, conclusion?: string }} qualityRun
 */
function observeFailureClass(root, slot, gate, checks, qualityRun) {
  if (gate !== 'failed') {
    return { class: null, failedChecks: [] };
  }
  const jobs = (Array.isArray(checks) ? checks : [])
    .filter((check) => !check.workflowName || check.workflowName === 'Quality')
    .map((check) => ({
      name: check.name,
      status: check.status,
      conclusion: check.conclusion,
    }));
  let baseRunJobs = [];
  try {
    const listed = ghJson(
      [
        'run',
        'list',
        '--branch',
        'main',
        '--workflow',
        'Quality',
        '--limit',
        '1',
        '--json',
        'databaseId,conclusion,status',
      ],
      { cwd: root },
    );
    const baseId = Array.isArray(listed) ? listed[0]?.databaseId : listed?.databaseId;
    if (baseId) {
      const view = ghJson(['run', 'view', String(baseId), '--json', 'jobs'], { cwd: root });
      baseRunJobs = (view?.jobs || []).map((job) => ({
        name: job.name,
        conclusion: job.conclusion,
        status: job.status,
      }));
    }
  } catch {
    baseRunJobs = [];
  }
  if (qualityRun?.id) {
    slot.qualityRunId = qualityRun.id;
  }
  return classifyQualityFailure({
    run: { status: qualityRun?.status, conclusion: qualityRun?.conclusion },
    jobs,
    baseRunJobs,
  });
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {Record<string, any> | undefined} mergeQueue
 * @param {boolean | undefined} guardBefore
 */
function observeMergeQueueEvents(root, registry, mergeQueue, guardBefore) {
  if (!mergeQueue) {
    return;
  }
  if (mergeQueue.mainGuard?.pausedClaiming && !guardBefore) {
    notifyOperator(
      root,
      `Dispatch paused claiming: ${mergeQueue.mainGuard.reason || 'main guard'}`,
    );
    if (registry.slots[0]) {
      noteSlotEvent(root, registry.slots[0], 'main_guard', {
        paused: true,
        reason: mergeQueue.mainGuard.reason,
        expectedSha: mergeQueue.mainGuard.expectedSha,
      });
    }
  }
  for (const issue of mergeQueue.landed || []) {
    const slot = findSlot(registry, issue) || { issue, worktree: null };
    noteSlotEvent(root, slot, 'land_result', { status: 'done', ok: true });
  }
  for (const issue of mergeQueue.failed || []) {
    const slot = findSlot(registry, issue) || { issue, worktree: null };
    noteSlotEvent(root, slot, 'land_result', { status: 'failed', ok: false });
  }
  for (const issue of mergeQueue.conflicts || []) {
    const slot = findSlot(registry, issue) || { issue, worktree: null };
    noteSlotEvent(root, slot, 'land_result', { status: 'conflict', ok: false });
  }
  if ((mergeQueue.landed || []).length) {
    notifyOperator(
      root,
      `Dispatch landed #${(mergeQueue.landed || []).join(', #')} via merge queue`,
    );
  }
  if (mergeQueue.releaseRequested) {
    notifyOperator(
      root,
      `Dispatch requested Release for ${String(mergeQueue.releaseRequested).slice(0, 7)}`,
    );
  }
  if (mergeQueue.started) {
    for (const issue of mergeQueue.active?.issues || []) {
      const slot = findSlot(registry, issue) || { issue, worktree: null };
      noteSlotEvent(root, slot, 'land_enqueue', { batch: true });
    }
  }
}

/**
 * @param {string} worktree
 */
function branchHasUnpushedCommits(worktree) {
  const result = spawnSync('git', ['rev-list', '--count', '@{u}..HEAD'], {
    cwd: worktree,
    encoding: 'utf8',
  });
  if (result.status !== 0) {
    // No upstream yet — treat local commits beyond empty as publishable.
    const local = spawnSync('git', ['rev-list', '--count', 'HEAD'], {
      cwd: worktree,
      encoding: 'utf8',
    });
    return Number.parseInt((local.stdout || '').trim(), 10) > 0;
  }
  return Number.parseInt((result.stdout || '').trim(), 10) > 0;
}

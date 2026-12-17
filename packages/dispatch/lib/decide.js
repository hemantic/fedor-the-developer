import { isStaleCiNeedsInput } from './metrics-snapshot.js';
import {
  detectSeriesDependency,
  formatQualityExhaustedBlockedReason,
  formatResumeBudgetExhaustedBlockedReason,
  isResumeBudgetPark,
  operatorRequestedNewBatch,
  parkClassForSpentPrompt,
  resumeBucketForPrompt,
} from './park-reason.js';
import { followUpNudgeGuardActive } from './series-dependency.js';

/**
 * Pure slot transition. `tick` gathers observations and performs the actions.
 *
 * @typedef {object} Comment
 * @property {number} id
 * @property {string} body
 * @property {string} [user]
 * @property {boolean} [approve]
 * @property {boolean} [retry]
 * @property {boolean} [land]
 *
 * @typedef {object} OutcomeObs
 * @property {'done'|'needs_input'|'no_change'|'blocked'} status
 * @property {string} [summary]
 * @property {string} [question]
 * @property {string} [at]
 *
 * @typedef {object} Observations
 * @property {'running'|'finished'|'error'|'cancelled'|'unknown'} runStatus
 * @property {boolean} runTimedOut
 * @property {boolean} launchInFlight
 * @property {boolean} atCapacity
 * @property {Comment[]} operatorComments
 * @property {boolean} approved
 * @property {boolean} retryRequested
 * @property {boolean} landRequested
 * @property {'merged'|'none'|'unknown'} pullRequest
 * @property {boolean} issueClosed
 * @property {boolean} hasPr
 * @property {'absent'|'pending'|'failed'|'green'} gate
 * @property {boolean} conflicting
 * @property {boolean} worktreeExists
 * @property {'queued'|'running'|'ok'|'error'|'idle'} provisionStatus
 * @property {boolean} provisionAlive
 * @property {number} provisionAttempts
 * @property {boolean} provisionBlocked
 * @property {boolean} provisionInfra
 * @property {string} provisionError
 * @property {boolean} provisionReady
 * @property {boolean} agentNeedsInput
 * @property {string[]} [agentNeedsInputBodies]
 * @property {number} resumesUsed
 * @property {number} [prepushResumesUsed]
 * @property {number} [conflictResumesUsed]
 * @property {number} maxResumes
 * @property {boolean} [ciLastChanceUsed]
 * @property {boolean} infraRunError
 * @property {boolean} infraPaused
 * @property {boolean} prClosedWithoutMerge
 * @property {boolean} worktreeDirty
 * @property {boolean} ciHoldExpired
 * @property {OutcomeObs | null} [outcome]
 * @property {'infra'|'inherited'|'own'|null} [failureClass]
 * @property {string[]} [failedChecks]
 * @property {boolean} [sameFailureSignature]
 * @property {boolean} [ciWatchdogExpired]
 * @property {boolean} [hasCommitsToPublish]
 * @property {boolean} [infraRerunUsed]
 * @property {boolean} [inheritedNotified]
 * @property {boolean} [seriesDependencyResolved]
 * @property {number} [followUpCount]
 *
 * @typedef {object} Action
 * @property {'cleanup'|'drop'|'launch'|'cancel'|'comment'|'advance-comments'|'hold-comments'|'reset-resumes'|'spend-resume'|'mark-ci-last-chance'|'mark-nudge-batch'|'retry-provision'|'release-to-sdk'|'publish'|'rerun-ci'|'watchdog-ci'} type
 * @property {boolean} [markReady]
 * @property {'implement'|'resume'|'follow-up'|'plan'|'plan-revision'|'conflict'|'fix-ci'|'fix-conflict'|'fix-prepush'} [prompt]
 * @property {boolean} [infra]
 * @property {'ci'|'prepush'|'conflict'} [bucket]
 * @property {boolean} [strongerModel]
 * @property {'needs-input'|'blocked'|'inherited'} [kind]
 * @property {string} [reason]
 * @property {import('./park-reason.js').ParkClass} [parkClass]
 * @property {string} [parkDetail]
 *
 * @typedef {object} Decision
 * @property {import('./registry.js').Slot['phase']} phase
 * @property {Action[]} actions
 */

/**
 * Move a stale CI / resume-budget park back to review when Quality is green.
 * Agent questions and base-branch conflicts stay parked.
 *
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 */
export function shouldUnparkFalseNeedsInput(slot, obs) {
  if (slot.phase !== 'needs_input') {
    return false;
  }
  if (obs.conflicting || obs.gate === 'failed' || obs.gate === 'pending') {
    return false;
  }
  if (obs.gate !== 'green' && slot.lastGate !== 'green') {
    return false;
  }
  if (
    slot.parkClass === 'operator' &&
    slot.parkDetail === 'push-failed' &&
    !obs.conflicting
  ) {
    return true;
  }
  return isStaleCiNeedsInput(slot);
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @returns {Decision}
 */
function decisionAfterFalseNeedsInputUnpark(slot, obs) {
  if (
    slot.parkClass === 'operator' &&
    slot.parkDetail === 'push-failed' &&
    (obs.worktreeDirty || obs.hasCommitsToPublish)
  ) {
    return { phase: 'publishing', actions: [{ type: 'publish' }] };
  }
  return { phase: 'review', actions: [] };
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @returns {Decision}
 */
export function decide(slot, obs) {
  if (obs.pullRequest === 'merged') {
    return { phase: 'cleanup', actions: [{ type: 'cleanup', markReady: true }] };
  }
  if (obs.issueClosed && obs.pullRequest === 'none') {
    return { phase: 'cleanup', actions: [{ type: 'cleanup', markReady: false }] };
  }
  if (slot.phase === 'cleanup') {
    if (!obs.worktreeExists) {
      return { phase: 'cleanup', actions: [{ type: 'drop' }] };
    }
    // A merged pull request returned above, so a slot still in cleanup here
    // has nothing to mark ready.
    return { phase: 'cleanup', actions: [{ type: 'cleanup', markReady: false }] };
  }

  if (obs.prClosedWithoutMerge) {
    if (slot.phase === 'needs_input') {
      return { phase: 'needs_input', actions: [] };
    }
    return {
      phase: 'needs_input',
      actions: [
        { type: 'cancel' },
        {
          type: 'comment',
          kind: 'needs-input',
          reason: 'Pull request was closed without merge; waiting for instructions.',
          parkClass: 'operator',
        },
      ],
    };
  }

  if (slot.phase === 'provisioning') {
    return decideProvisioning(slot, obs);
  }
  if (slot.phase === 'blocked') {
    if (isResumeBudgetPark(slot)) {
      if (obs.gate === 'green') {
        return { phase: 'review', actions: [] };
      }
      // A registry/login failure must not stay parked as spent code budget.
      if (obs.failureClass === 'infra') {
        return decideFailedGate(slot, obs);
      }
      return decideQualityExhaustedBlocked(obs);
    }
    if (obs.retryRequested && obs.provisionReady) {
      return {
        phase: 'provisioning',
        actions: [{ type: 'retry-provision' }, { type: 'advance-comments' }],
      };
    }
    return { phase: 'blocked', actions: [] };
  }

  if (
    obs.agentNeedsInput &&
    slot.phase !== 'needs_input' &&
    obs.runStatus !== 'running' &&
    !obs.launchInFlight
  ) {
    for (const body of obs.agentNeedsInputBodies || []) {
      const series = detectSeriesDependency(body);
      if (series) {
        const outcome = obs.outcome;
        const reason =
          outcome?.status === 'blocked'
            ? `Waiting on #${series.dependsOn} before continuing: ${outcome.summary || 'series dependency.'}`
            : outcome?.question ||
              outcome?.summary ||
              agentNeedsInputCommentReason(body) ||
              'Series dependency.';
        return parkForSeriesDependency(series, reason);
      }
    }
    return {
      phase: 'needs_input',
      actions: [
        {
          type: 'comment',
          kind: 'needs-input',
          reason: 'The agent asked a question.',
          parkClass: 'agent_question',
        },
        { type: 'advance-comments' },
      ],
    };
  }

  const relay = relayComments(slot.phase, obs.operatorComments);

  if (slot.phase === 'awaiting_series') {
    return decideAwaitingSeries(slot, obs, relay);
  }

  if (slot.phase === 'needs_input') {
    if (shouldUnparkFalseNeedsInput(slot, obs)) {
      return decisionAfterFalseNeedsInputUnpark(slot, obs);
    }
    if (
      isStaleCiNeedsInput(slot) &&
      obs.gate === 'green' &&
      obs.conflicting &&
      obs.runStatus !== 'running' &&
      !obs.launchInFlight
    ) {
      return resumeOrAsk(
        slot,
        obs,
        'fix-conflict',
        'The pull request conflicts with the base branch.',
      );
    }
    const legacyBudgetBlock = terminalBudgetBlockFromNeedsInput(slot, obs);
    if (legacyBudgetBlock) {
      return legacyBudgetBlock;
    }
    if (relay.length && obs.runStatus !== 'running' && !obs.launchInFlight) {
      if (slot.owner === 'chat') {
        return {
          phase: phaseFromPullRequestGate(obs),
          actions: [{ type: 'advance-comments' }],
        };
      }
      if (obs.retryRequested && isResumeBudgetPark(slot)) {
        return operatorFollowUpDecision('implement', relay);
      }
      if (shouldHoldOperatorNudge(slot, obs, relay)) {
        return { phase: 'needs_input', actions: [{ type: 'hold-comments' }] };
      }
      if (obs.atCapacity) {
        return { phase: 'needs_input', actions: [{ type: 'hold-comments' }] };
      }
      return operatorFollowUpDecision('implement', relay);
    }
    return { phase: 'needs_input', actions: [] };
  }

  if (slot.phase === 'landing') {
    return decideLanding(obs, relay);
  }
  if (slot.phase === 'publishing') {
    return { phase: 'publishing', actions: [{ type: 'publish' }] };
  }
  if (slot.phase === 'plan') {
    return decidePlan(slot, obs, relay);
  }
  if (slot.phase === 'awaiting_approve') {
    return decideApproval(obs, relay, slot);
  }
  if (slot.phase === 'implement' || slot.phase === 'review' || slot.phase === 'awaiting_ci') {
    if (slot.owner === 'chat') {
      return decideChatImplement(slot, obs, relay);
    }
    if (slot.phase === 'awaiting_ci') {
      return decideAwaitingCi(slot, obs, relay);
    }
    return decideImplement(slot, obs, relay);
  }

  return { phase: slot.phase, actions: [] };
}

/**
 * Merge-queue landing does not occupy capacity. The queue owns progress.
 *
 * @param {Observations} obs
 * @param {Comment[]} relay
 * @returns {Decision}
 */
function decideLanding(obs, relay) {
  if (relay.length) {
    // Operator comments during landing are held until land finishes or fails
    // back to implement/review; advance cursors so we do not re-fire /land.
    return { phase: 'landing', actions: [{ type: 'advance-comments' }] };
  }
  return { phase: 'landing', actions: [] };
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @returns {Decision}
 */
function decideProvisioning(slot, obs) {
  if (obs.provisionStatus === 'running' && obs.provisionAlive) {
    return { phase: 'provisioning', actions: [] };
  }
  if (obs.provisionStatus === 'ok') {
    return { phase: slot.fast ? 'implement' : 'plan', actions: [] };
  }
  if (obs.provisionStatus === 'error') {
    if (obs.provisionInfra) {
      if (obs.infraPaused || !obs.provisionReady) {
        return { phase: 'provisioning', actions: [] };
      }
      return { phase: 'provisioning', actions: [{ type: 'retry-provision', infra: true }] };
    }
    if (obs.provisionBlocked) {
      return {
        phase: 'blocked',
        actions: [
          { type: 'comment', kind: 'blocked', reason: obs.provisionError || 'provision failed' },
        ],
      };
    }
    if (!obs.provisionReady) {
      return { phase: 'provisioning', actions: [] };
    }
    return { phase: 'provisioning', actions: [{ type: 'retry-provision' }] };
  }
  if (obs.provisionReady && !obs.infraPaused) {
    return { phase: 'provisioning', actions: [{ type: 'retry-provision' }] };
  }
  return { phase: 'provisioning', actions: [] };
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @param {Comment[]} relay
 * @returns {Decision}
 */
function decidePlan(slot, obs, relay) {
  if (slot.owner === 'chat') {
    if (relay.length) {
      return { phase: slot.phase, actions: [{ type: 'advance-comments' }] };
    }
    return { phase: slot.phase, actions: [] };
  }
  if (obs.launchInFlight || obs.runStatus === 'running') {
    if (obs.runTimedOut) {
      return {
        phase: 'plan',
        actions: [{ type: 'cancel' }, { type: 'launch', prompt: 'plan', infra: true }],
      };
    }
    return { phase: 'plan', actions: [] };
  }
  if (obs.infraRunError) {
    if (obs.infraPaused) {
      return { phase: 'plan', actions: [] };
    }
    return { phase: 'plan', actions: [{ type: 'launch', prompt: 'plan', infra: true }] };
  }
  if (relay.length) {
    return {
      phase: 'plan',
      actions: [{ type: 'launch', prompt: 'plan-revision' }, { type: 'advance-comments' }],
    };
  }
  if (obs.runStatus === 'finished' || obs.runStatus === 'cancelled' || obs.runStatus === 'error') {
    return { phase: 'awaiting_approve', actions: [] };
  }
  return { phase: 'plan', actions: [] };
}

/**
 * @param {Observations} obs
 * @param {Comment[]} relay
 * @returns {Decision}
 */
function decideApproval(obs, relay, slot) {
  if (slot.owner === 'chat') {
    if (relay.length) {
      return { phase: slot.phase, actions: [{ type: 'advance-comments' }] };
    }
    return { phase: slot.phase, actions: [] };
  }
  if (obs.runStatus === 'running' || obs.launchInFlight) {
    return { phase: 'awaiting_approve', actions: [] };
  }
  if (obs.approved) {
    if (obs.atCapacity) {
      return { phase: 'awaiting_approve', actions: [{ type: 'hold-comments' }] };
    }
    return {
      phase: 'implement',
      actions: [
        { type: 'reset-resumes' },
        { type: 'launch', prompt: 'implement' },
        { type: 'advance-comments' },
      ],
    };
  }
  if (relay.length) {
    if (obs.atCapacity) {
      return { phase: 'awaiting_approve', actions: [{ type: 'hold-comments' }] };
    }
    return {
      phase: 'plan',
      actions: [{ type: 'launch', prompt: 'plan-revision' }, { type: 'advance-comments' }],
    };
  }
  return { phase: 'awaiting_approve', actions: [] };
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @param {Comment[]} relay
 * @returns {Decision}
 */
function decideImplement(slot, obs, relay) {
  if (slot.autoAgent === false) {
    if (obs.hasPr && obs.gate === 'green') {
      if (obs.landRequested) {
        return { phase: 'landing', actions: [{ type: 'advance-comments' }] };
      }
      return { phase: 'review', actions: [] };
    }
    if (obs.operatorComments.length) {
      return { phase: slot.phase, actions: [{ type: 'advance-comments' }] };
    }
    return { phase: slot.phase, actions: [] };
  }

  if ((obs.runStatus === 'running' || obs.launchInFlight) && obs.runTimedOut) {
    return resumeOrAsk(slot, obs, 'resume', 'The SDK run exceeded its time limit.');
  }
  if (obs.runStatus === 'running' || obs.launchInFlight) {
    // Pending CI must not cancel a live agent — just wait.
    return { phase: slot.phase, actions: [] };
  }
  if (obs.infraRunError) {
    if (obs.infraPaused) {
      return { phase: slot.phase, actions: [] };
    }
    return { phase: 'implement', actions: [{ type: 'launch', prompt: 'resume', infra: true }] };
  }
  if (relay.length) {
    if (shouldHoldOperatorNudge(slot, obs, relay)) {
      return { phase: slot.phase, actions: [{ type: 'hold-comments' }] };
    }
    if (slot.phase === 'review' && obs.atCapacity) {
      return { phase: 'review', actions: [{ type: 'hold-comments' }] };
    }
    return operatorFollowUpDecision('implement', relay);
  }

  if (runIdle(obs) && slot.phase === 'implement') {
    const fromOutcome = decideFromOutcome(slot, obs);
    if (fromOutcome) {
      return fromOutcome;
    }
  }

  // Park pending CI once the agent is idle (no cancel).
  if (obs.hasPr && obs.gate === 'pending' && (obs.ciHoldExpired || runIdle(obs))) {
    return { phase: 'awaiting_ci', actions: [] };
  }

  if (obs.conflicting) {
    if (slot.phase === 'review' && obs.atCapacity) {
      return { phase: 'review', actions: [] };
    }
    return resumeOrAsk(
      slot,
      obs,
      'fix-conflict',
      'The pull request conflicts with the base branch.',
    );
  }
  if (!obs.hasPr) {
    if (obs.worktreeDirty || obs.hasCommitsToPublish || obs.outcome?.status === 'done') {
      return { phase: 'publishing', actions: [{ type: 'publish' }] };
    }
    return resumeOrAsk(slot, obs, 'resume', 'No pull request is open.');
  }
  if (obs.gate === 'green') {
    if (obs.landRequested) {
      return { phase: 'landing', actions: [{ type: 'advance-comments' }] };
    }
    return { phase: 'review', actions: [] };
  }
  if (obs.gate === 'failed') {
    if (slot.phase === 'review' && obs.atCapacity) {
      return { phase: 'review', actions: [] };
    }
    return decideFailedGate(slot, obs);
  }
  return { phase: slot.phase, actions: [] };
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @param {Comment[]} relay
 * @returns {Decision}
 */
function decideAwaitingCi(slot, obs, relay) {
  // Do not cancel a live agent while CI is still pending; wait.
  if ((obs.runStatus === 'running' || obs.launchInFlight) && obs.gate === 'pending') {
    return { phase: 'awaiting_ci', actions: [] };
  }
  if (obs.runStatus === 'running' || obs.launchInFlight) {
    return { phase: 'awaiting_ci', actions: [{ type: 'cancel' }] };
  }
  if (relay.length) {
    if (shouldHoldOperatorNudge(slot, obs, relay)) {
      return { phase: 'awaiting_ci', actions: [{ type: 'hold-comments' }] };
    }
    if (obs.atCapacity) {
      return { phase: 'awaiting_ci', actions: [{ type: 'hold-comments' }] };
    }
    return operatorFollowUpDecision('implement', relay);
  }
  if (obs.conflicting) {
    return resumeOrAsk(
      slot,
      obs,
      'fix-conflict',
      'The pull request conflicts with the base branch.',
    );
  }
  if (!obs.hasPr) {
    return resumeOrAsk(slot, obs, 'resume', 'No pull request is open.');
  }
  if (obs.gate === 'green') {
    if (obs.landRequested) {
      return { phase: 'landing', actions: [{ type: 'advance-comments' }] };
    }
    return { phase: 'review', actions: [] };
  }
  if (obs.gate === 'failed') {
    return decideFailedGate(slot, obs);
  }
  if (obs.ciWatchdogExpired) {
    return { phase: 'awaiting_ci', actions: [{ type: 'watchdog-ci' }] };
  }
  return { phase: 'awaiting_ci', actions: [] };
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @returns {Decision | null}
 */
function decideFromOutcome(slot, obs) {
  const outcome = obs.outcome;
  if (!outcome) {
    if (obs.worktreeDirty || obs.hasCommitsToPublish) {
      return { phase: 'publishing', actions: [{ type: 'publish' }] };
    }
    return null;
  }
  const outcomeText = [outcome.question, outcome.summary].filter(Boolean).join('\n');
  const series = detectSeriesDependency(outcomeText);
  if (outcome.status === 'needs_input') {
    if (series) {
      return parkForSeriesDependency(
        series,
        outcome.question || outcome.summary || 'Series dependency.',
      );
    }
    return {
      phase: 'needs_input',
      actions: [
        {
          type: 'comment',
          kind: 'needs-input',
          reason: outcome.question || outcome.summary || 'The agent asked a question.',
          parkClass: 'agent_question',
        },
      ],
    };
  }
  if (outcome.status === 'blocked') {
    if (series) {
      return parkForSeriesDependency(
        series,
        `Waiting on #${series.dependsOn} before continuing: ${outcome.summary || 'series dependency.'}`,
      );
    }
    return {
      phase: 'needs_input',
      actions: [
        {
          type: 'comment',
          kind: 'needs-input',
          reason: outcome.summary || 'The agent reported blocked.',
          parkClass: 'operator',
        },
      ],
    };
  }
  if (outcome.status === 'no_change') {
    if (!obs.worktreeDirty && !obs.hasCommitsToPublish) {
      return { phase: 'review', actions: [] };
    }
  }
  if (outcome.status === 'done' || outcome.status === 'no_change') {
    return { phase: 'publishing', actions: [{ type: 'publish' }] };
  }
  return null;
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @returns {Decision}
 */
function decideFailedGate(slot, obs) {
  if (obs.failureClass === 'infra') {
    if (obs.infraRerunUsed) {
      return {
        phase: 'needs_input',
        actions: [
          {
            type: 'comment',
            kind: 'needs-input',
            reason: 'Quality failed as infrastructure after one automatic rerun.',
            parkClass: 'infra',
          },
        ],
      };
    }
    return { phase: 'awaiting_ci', actions: [{ type: 'rerun-ci' }] };
  }
  if (obs.failureClass === 'inherited') {
    /** @type {Action[]} */
    const actions = [];
    if (!obs.inheritedNotified) {
      actions.push({
        type: 'comment',
        kind: 'inherited',
        reason: obs.failedChecks?.length
          ? `Waiting on origin/main: ${obs.failedChecks.join(', ')}.`
          : 'Waiting on origin/main Quality failures.',
      });
    }
    return { phase: 'awaiting_ci', actions };
  }
  // own (default)
  return resumeOrAsk(
    slot,
    obs,
    'fix-ci',
    obs.failedChecks?.length
      ? `Quality failed: ${obs.failedChecks.join(', ')}.`
      : 'Quality / check failed.',
  );
}

/**
 * @returns {Decision}
 */
function decideChatImplement(slot, obs, relay) {
  if (relay.length) {
    return { phase: slot.phase, actions: [{ type: 'advance-comments' }] };
  }
  if (obs.conflicting) {
    return chatReleaseOrDirty(
      slot,
      obs,
      'fix-conflict',
      'The pull request conflicts with the base branch.',
    );
  }
  if (obs.gate === 'failed') {
    return chatReleaseOrDirty(slot, obs, 'fix-ci', 'Quality / check failed.');
  }
  if (obs.gate === 'green') {
    if (obs.landRequested) {
      return { phase: 'landing', actions: [{ type: 'advance-comments' }] };
    }
    return { phase: 'review', actions: [] };
  }
  return { phase: 'implement', actions: [] };
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @param {'resume'|'conflict'|'fix-ci'|'fix-conflict'} prompt
 * @param {string} reason
 * @returns {Decision}
 */
function chatReleaseOrDirty(slot, obs, prompt, reason) {
  if (obs.worktreeDirty) {
    return {
      phase: 'needs_input',
      actions: [
        {
          type: 'comment',
          kind: 'needs-input',
          reason:
            'Cannot return this slot to the SDK agent while the worktree has uncommitted changes. Commit or stash, then comment to continue.',
          parkClass: 'worktree_dirty',
        },
      ],
    };
  }
  if (obs.atCapacity) {
    return { phase: slot.phase, actions: [] };
  }
  if (resumeBudgetSpent(obs, prompt)) {
    const parkClass = parkClassForSpentPrompt(prompt);
    const series = detectSeriesDependency(reason);
    if (series) {
      return parkForSeriesDependency(series, reason);
    }
    return resumeBudgetTerminalBlockDecision(
      obs,
      prompt,
      reason,
      parkClass || 'resume_budget_exhausted',
    );
  }
  return {
    phase: 'implement',
    actions: [spendResume(prompt), { type: 'release-to-sdk', prompt }],
  };
}

/**
 * @param {Observations} obs
 */
function phaseFromPullRequestGate(obs) {
  if (obs.gate === 'green') {
    return 'review';
  }
  return 'implement';
}

/**
 * @param {Observations} obs
 */
function runIdle(obs) {
  return (
    obs.runStatus === 'finished' ||
    obs.runStatus === 'cancelled' ||
    obs.runStatus === 'error' ||
    obs.runStatus === 'unknown'
  );
}

/**
 * Terminal block after a resume bucket is spent (CI after last chance, or
 * prepush / conflict).
 *
 * @param {Observations} obs
 * @param {string} prompt
 * @param {string} reason
 * @param {import('./park-reason.js').ParkClass} parkClass
 * @param {{ cancelRun?: boolean }} [options]
 * @returns {Decision}
 */
function resumeBudgetTerminalBlockDecision(obs, prompt, reason, parkClass, options = {}) {
  const bucket = resumeBucketForPrompt(prompt);
  const detail = bucket || prompt;
  const formatted =
    parkClass === 'quality_exhausted' && obs.ciLastChanceUsed
      ? formatQualityExhaustedBlockedReason(obs, reason)
      : formatResumeBudgetExhaustedBlockedReason(prompt, obs, reason);
  /** @type {Action[]} */
  const blocked = [
    {
      type: 'comment',
      kind: 'blocked',
      reason: formatted,
      parkClass,
      parkDetail: detail,
    },
  ];
  if (options.cancelRun) {
    blocked.unshift({ type: 'cancel' });
  }
  return { phase: 'blocked', actions: blocked };
}

/**
 * Reconcile legacy needs_input budget parks to blocked on tick.
 *
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @returns {Decision | null}
 */
function terminalBudgetBlockFromNeedsInput(slot, obs) {
  if (!isResumeBudgetPark(slot)) {
    return null;
  }
  const reason = slot.needsInputReason || 'Resume budget exhausted.';
  if (slot.parkClass === 'quality_exhausted') {
    if (!obs.ciLastChanceUsed || !resumeBudgetSpent(obs, 'fix-ci')) {
      return null;
    }
    return resumeBudgetTerminalBlockDecision(obs, 'fix-ci', reason, 'quality_exhausted');
  }
  if (slot.parkClass === 'resume_budget_exhausted') {
    const detail = slot.parkDetail || '';
    const prompt =
      detail === 'conflict' || detail === 'fix-conflict'
        ? 'fix-conflict'
        : detail === 'prepush' || detail === 'fix-prepush'
          ? 'fix-prepush'
          : (obs.prepushResumesUsed ?? 0) >= (obs.maxResumes ?? 4)
            ? 'fix-prepush'
            : 'fix-conflict';
    if (!resumeBudgetSpent(obs, prompt)) {
      return null;
    }
    return resumeBudgetTerminalBlockDecision(obs, prompt, reason, 'resume_budget_exhausted');
  }
  return null;
}

/**
 * CI, prepush, and base-branch conflicts each have their own resume budget.
 * Prepush flailing must not burn the CI fix budget (and the reverse).
 *
 * @param {Observations} obs
 * @param {string} [prompt]
 */
function resumeBudgetSpent(obs, prompt) {
  const cap = obs.maxResumes ?? 4;
  if (prompt === 'fix-conflict' || prompt === 'conflict') {
    return (obs.conflictResumesUsed ?? 0) >= cap;
  }
  if (prompt === 'fix-prepush') {
    return (obs.prepushResumesUsed ?? 0) >= cap;
  }
  return (obs.resumesUsed ?? 0) >= cap;
}

/**
 * @param {string} [prompt]
 * @returns {Action}
 */
function spendResume(prompt) {
  if (prompt === 'fix-conflict' || prompt === 'conflict') {
    return { type: 'spend-resume', bucket: 'conflict' };
  }
  if (prompt === 'fix-prepush') {
    return { type: 'spend-resume', bucket: 'prepush' };
  }
  return { type: 'spend-resume', bucket: 'ci' };
}

/**
 * Own CI failures spend the CI resume budget. Prepush spends `prepush`.
 * Conflict resolutions spend `conflict`. When the CI budget is spent, one
 * stronger-model last chance runs. After that chance, or when prepush or
 * conflict budgets are spent, the slot moves to `blocked` instead of
 * `needs_input`.
 *
 * @returns {Decision}
 */
function resumeOrAsk(slot, obs, prompt, reason) {
  // `review` does not occupy capacity — waking it into implement would add
  // load, so wait for a free slot. `awaiting_ci` already occupies capacity;
  // moving it to fix-ci reuses the same slot and must not deadlock when the
  // cap is filled with CI waits.
  if (slot.phase === 'review' && obs.atCapacity) {
    return { phase: slot.phase, actions: [] };
  }
  if (obs.infraPaused && prompt !== 'fix-conflict' && prompt !== 'conflict') {
    return { phase: slot.phase, actions: [] };
  }
  if (resumeBudgetSpent(obs, prompt)) {
    const lastChance = !obs.ciLastChanceUsed && (prompt === 'fix-ci' || prompt === 'resume');
    if (lastChance) {
      /** @type {Action[]} */
      const chance = [
        { type: 'mark-ci-last-chance' },
        { type: 'launch', prompt, strongerModel: true },
      ];
      if (obs.runTimedOut || obs.runStatus === 'running') {
        chance.unshift({ type: 'cancel' });
      }
      return { phase: 'implement', actions: chance };
    }
    const parkClass = parkClassForSpentPrompt(prompt);
    const series = detectSeriesDependency(reason);
    if (series) {
      return parkForSeriesDependency(series, reason);
    }
    return resumeBudgetTerminalBlockDecision(
      obs,
      prompt,
      reason,
      parkClass || 'resume_budget_exhausted',
      { cancelRun: obs.runTimedOut || obs.runStatus === 'running' },
    );
  }
  /** @type {Action[]} */
  const actions = [
    spendResume(prompt),
    {
      type: 'launch',
      prompt,
      strongerModel: Boolean(
        obs.sameFailureSignature && (prompt === 'fix-ci' || prompt === 'resume'),
      ),
    },
  ];
  if (obs.runTimedOut || obs.runStatus === 'running') {
    actions.unshift({ type: 'cancel' });
  }
  return { phase: 'implement', actions };
}

/**
 * Approval, land, and, while blocked, `/retry` are control signals.
 *
 * @param {string} phase
 * @param {Comment[]} comments
 */
function relayComments(phase, comments) {
  return (comments || []).filter((comment) => {
    if (comment.approve) {
      return false;
    }
    if (comment.land) {
      return false;
    }
    if ((phase === 'blocked' || phase === 'awaiting_series') && comment.retry) {
      return false;
    }
    if (/^\s*\/new\s+batch\s*$/i.test((comment.body || '').trim())) {
      return false;
    }
    return true;
  });
}

/**
 * One follow-up per operator nudge batch until the SDK run finishes.
 *
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @param {Comment[]} relay
 */
function shouldHoldOperatorNudge(slot, obs, relay) {
  if (!relay.length) {
    return false;
  }
  if (obs.runStatus === 'running' || obs.launchInFlight) {
    return false;
  }
  if (operatorRequestedNewBatch(obs.operatorComments)) {
    return false;
  }
  if (followUpNudgeGuardActive(slot, obs)) {
    const retryInComments = (obs.operatorComments || []).some((comment) => comment.retry);
    if (!retryInComments) {
      return true;
    }
  }
  return Boolean(slot.nudgeBatchPending);
}

/**
 * First substantive line from an agent needs-input comment (marker stripped).
 *
 * @param {string} body
 */
function agentNeedsInputCommentReason(body) {
  const stripped = String(body || '')
    .replace(/<!--[\s\S]*?-->/g, '')
    .trim();
  const line = stripped
    .split('\n')
    .map((row) => row.trim())
    .find(Boolean);
  return line || '';
}

/**
 * @param {{ dependsOn: number }} series
 * @param {string} reason
 * @returns {Decision}
 */
function parkForSeriesDependency(series, reason) {
  return {
    phase: 'awaiting_series',
    actions: [
      {
        type: 'comment',
        kind: 'needs-input',
        reason,
        parkClass: 'series_dependency',
        parkDetail: String(series.dependsOn),
      },
    ],
  };
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {Observations} obs
 * @param {Comment[]} relay
 * @returns {Decision}
 */
function decideAwaitingSeries(slot, obs, relay) {
  if (obs.seriesDependencyResolved) {
    if (obs.atCapacity) {
      return { phase: 'awaiting_series', actions: [] };
    }
    return {
      phase: 'implement',
      actions: [{ type: 'reset-resumes' }, { type: 'launch', prompt: 'resume' }],
    };
  }
  if (relay.length) {
    const retryInComments = (obs.operatorComments || []).some((comment) => comment.retry);
    if (retryInComments || operatorRequestedNewBatch(obs.operatorComments)) {
      if (shouldHoldOperatorNudge(slot, obs, relay)) {
        return { phase: 'awaiting_series', actions: [{ type: 'hold-comments' }] };
      }
      if (obs.atCapacity) {
        return { phase: 'awaiting_series', actions: [{ type: 'hold-comments' }] };
      }
      return operatorFollowUpDecision('implement', relay);
    }
    return { phase: 'awaiting_series', actions: [{ type: 'hold-comments' }] };
  }
  return { phase: 'awaiting_series', actions: [] };
}

/**
 * Spent CI budget, including the last chance, waits here. `/retry` and
 * `/new batch` send one follow-up. A lingering `go` label is not an override:
 * that label is how the slot was claimed, not a fresh operator nudge.
 *
 * @param {Observations} obs
 * @returns {Decision}
 */
function decideQualityExhaustedBlocked(obs) {
  if (obs.runStatus === 'running' || obs.launchInFlight) {
    return { phase: 'blocked', actions: [] };
  }
  const comments = obs.operatorComments || [];
  // Keep `/retry` and a bare `/new batch` in the relay. `relayComments`
  // strips both while the phase is `blocked`, which would drop the only
  // text the follow-up agent should see.
  const override = comments.some((comment) => comment.retry) || operatorRequestedNewBatch(comments);
  if (!override) {
    return { phase: 'blocked', actions: [] };
  }
  if (obs.atCapacity) {
    return { phase: 'blocked', actions: [{ type: 'hold-comments' }] };
  }
  const relay = comments.filter((comment) => !comment.approve && !comment.land);
  return operatorFollowUpDecision('implement', relay);
}

/**
 * @param {import('./registry.js').Slot['phase']} phase
 * @param {Comment[]} relay
 * @returns {Decision}
 */
function operatorFollowUpDecision(phase, relay) {
  if (!relay.length) {
    return { phase, actions: [] };
  }
  return {
    phase,
    actions: [
      { type: 'reset-resumes' },
      { type: 'launch', prompt: 'follow-up' },
      { type: 'mark-nudge-batch' },
      { type: 'advance-comments' },
    ],
  };
}

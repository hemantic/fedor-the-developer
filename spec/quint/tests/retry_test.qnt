// Scenarios of docs/plans/20261223-no-dead-ends.md, section Model.
module retry_test {
  import retry(
    TASKS = Set(1, 2, 3),
    USERS = Set("writer", "reader"),
    ACCESS = Map("writer" -> "Write", "reader" -> "Read"),
    WRITER = "writer",
    KINDS = Set(
      "agentRun",
      "planning",
      "provision",
      "prepush",
      "conflict",
      "checkFailed",
      "ciInfra",
      "ciMissing",
      "ciUnresolved",
    ),
    LIMIT = 2,
    FIRST_PAUSE = 1,
    MAX_PAUSE = 4,
    INSTANCE_LIMIT = 2,
    MAX_TIME = 16,
    MAX_RUNS = 8,
    WORKFLOW = "ci",
    CHECKS = Set("test"),
    USES_LABELS = true,
    DAY = 4,
    SERVICE_PID = 7,
    COUNT_PAST_LIMIT = false,
    PAUSE_PAST_MAX = false,
    KINDS_SHARE_COUNT = false,
    WAITING_COUNTS_ACTIVE = false,
    PERSON_WITHOUT_REASON = false,
    HARNESS_USES_COUNT = false,
    AGENT_RESET_CLEARS = false,
    DIAGNOSIS_ANY_RUN = false,
    BASE_BROKEN_BY_NAME = false,
    CANCEL_COUNTS_INFRA = false,
    OLD_HEAD_COUNTS_GREEN = false,
    NO_CHANGE_RERUNS = false,
    FAILED_PLAN_AWAITS = false,
    CHAT_RETURNS_ON_CI = false,
    PERSON_WAIT_TIMES_OUT = false,
    DAMAGED_READS_EMPTY = false,
    LOCK_IGNORES_START = false,
  ).* from "../retry"

  run claimed1 = init.then(claim(1)).then(start(1))

  /// ND-S1: CI off: growing pauses, blocked, others claimed.
  run ndS1Test =
    claimed1
      .then(failKind(1, "ciMissing", "a"))
      .expect(isRetry(s, 1) and nextOf(s, 1, "ciMissing") == 1 and allInvariants)
      .then(advance)
      .then(retryDue(1, "ciMissing"))
      .then(failKind(1, "ciMissing", "a"))
      .expect(isPerson(s, 1) and waitOf(s, 1).reason == "blocked" and blockedReached)
      .then(claim(2))
      .then(start(2))
      .expect(s.claimed.contains(2) and isRunning(s, 2) and allInvariants)

  /// ND-S2: no pause longer than a day (scaled MAX_PAUSE).
  run ndS2Test =
    init
      .then(harnessDown)
      .then(harnessUp)
      .then(harnessDown)
      .then(harnessUp)
      .then(harnessDown)
      .then(harnessUp)
      .then(harnessDown)
      .expect(pauseBounded and s.harnessPause.until - s.now <= MAX_PAUSE)

  /// ND-S3: settings of one kind do not affect others.
  run ndS3Test =
    claimed1
      .then(failKind(1, "agentRun", "a"))
      .expect(countOf(s, 1, "agentRun") == 1 and countOf(s, 1, "planning") == 0 and kindsIndependent)

  /// ND-S4: after retry the task runs; the same failure continues the count.
  run ndS4Test =
    claimed1
      .then(failKind(1, "agentRun", "a"))
      .then(advance)
      .then(retryDue(1, "agentRun"))
      .then(failKind(1, "agentRun", "a"))
      .expect(isPerson(s, 1) and countOf(s, 1, "agentRun") == 2)
      .then(agentRetry(1))
      .expect(isRunning(s, 1) and countOf(s, 1, "agentRun") == 0)
      .then(failKind(1, "agentRun", "a"))
      .expect(countOf(s, 1, "agentRun") == 2 and isPerson(s, 1) and agentResetDoesNotLoop)

  /// ND-S5: a person wait is not closed and has no time limit.
  run ndS5Test =
    claimed1
      .then(outcome(1, "needs_input"))
      .then(advance)
      .then(advance)
      .then(advance)
      .then(advance)
      .expect(isPerson(s, 1) and not(s.closed.contains(1)) and personWaitHasNoTimeout)

  /// ND-S6: broken base: waiting tasks do not stop claiming; all continue after repair.
  run ndS6Test =
    init
      .then(placeRun(0, 0, "ci", "failure", CHECKS, "", ""))
      .then(claim(1))
      .then(start(1))
      .then(placeRun(1, 0, "ci", "failure", CHECKS, "", ""))
      .then(observeCi(1))
      .then(applyDiagnosis(1))
      .expect(waitOf(s, 1).kind == "baseBroken" and waitingIsNotActive)
      .then(claim(2))
      .then(start(2))
      .then(placeRun(1, 0, "ci", "failure", CHECKS, "", ""))
      .then(observeCi(2))
      .then(applyDiagnosis(2))
      .expect(waitOf(s, 2).kind == "baseBroken" and canClaim(s, 3))
      .then(placeRun(0, 0, "ci", "success", Set(), "", ""))
      .then(baseRepaired(CHECKS))
      .expect(waitOf(s, 1).kind == "waitingCi" and waitOf(s, 2).kind == "waitingCi" and allInvariants)

  /// ND-S7: candidate, base, and infra failures are told apart.
  run ndS7candidateTest =
    claimed1
      .then(placeRun(0, 0, "ci", "success", Set(), "", ""))
      .then(placeRun(1, 0, "ci", "failure", CHECKS, "", ""))
      .then(observeCi(1))
      .expect(diagOf(s, 1) == "candidate" and allInvariants)

  run ndS7baseTest =
    claimed1
      .then(placeRun(0, 0, "ci", "failure", CHECKS, "", ""))
      .then(placeRun(1, 0, "ci", "failure", CHECKS, "", ""))
      .then(observeCi(1))
      .expect(diagOf(s, 1) == "baseBroken" and baseBrokenNeedsEvidence)

  run ndS7infraTest =
    claimed1
      .then(placeRun(1, 0, "ci", "failure", CHECKS, "infra", ""))
      .then(observeCi(1))
      .expect(diagOf(s, 1) == "infra" and allInvariants)

  /// ND-S8: cancellation, unreachable GitHub, or a stale run decide nothing.
  run ndS8cancelTest =
    claimed1
      .then(placeRun(1, 0, "ci", "cancelled", Set(), "", ""))
      .then(observeCi(1))
      .expect(diagOf(s, 1) != "infra" and cancelIsNotInfra)

  run ndS8unknownTest =
    claimed1
      .then(setUnreachable)
      .then(observeCi(1))
      .expect(diagOf(s, 1) == "unknown" and not(canApplyDiagnosis(s, 1)) and evidenceIsExact)

  run ndS8staleTest =
    claimed1
      .then(placeRun(1, 0, "ci", "success", Set(), "", ""))
      .then(observeCi(1))
      .then(checksGreen(1))
      .then(newHead(1))
      .then(observeCi(1))
      .expect(diagOf(s, 1) == "missing" and evidenceIsExact and newHeadNeedsNewChecks)

  /// ND-S9: a new head does not reuse old green checks.
  run ndS9Test =
    claimed1
      .then(placeRun(1, 0, "ci", "success", Set(), "", ""))
      .then(observeCi(1))
      .then(checksGreen(1))
      .then(newHead(1))
      .expect(s.greenSha.get(1) < 0 and newHeadNeedsNewChecks)

  /// ND-S10: no_change: one comment, no second run.
  run ndS10Test =
    claimed1
      .then(outcome(1, "no_change"))
      .expect(isPerson(s, 1) and not(s.session.contains(1)) and noChangeAsksOnce)
      .expect(not(canStart(s, 1)))

  /// ND-S11: a failed planning run never waits for approval.
  run ndS11Test =
    init
      .then(claim(1))
      .then(startPlanning(1))
      .then(outcome(1, "plan_fail"))
      .expect(not(s.awaitingApproval.contains(1)) and failedPlanNeverAwaitsApproval)
      .then(failKind(1, "planning", "a"))
      .expect(isRetry(s, 1) and allInvariants)

  /// ND-S12: a chat keeps its task after a CI failure and a conflict.
  run ndS12Test =
    claimed1
      .then(handoff(1))
      .then(chatConflict(1))
      .expect(isChat(s, 1) and not(s.session.contains(1)) and chatKeepsItsTask)
      .expect(not(canFail(s, 1, "checkFailed", "a")) and not(canStart(s, 1)))

  /// ND-S13: publishing of one task does not hold the others.
  run ndS13Test =
    claimed1
      .then(publishStart(1))
      .then(claim(2))
      .then(start(2))
      .then(tick)
      .expect(s.publishing.contains(1) and isRunning(s, 2) and s.otherStepsWhilePublishing > 0)

  /// ND-S14: after a reboot the service starts without removing the lock by hand.
  run ndS14Test =
    init
      .then(crashWithLock)
      .then(reboot)
      .expect(not(lockConsideredHeld(s)) and reusedPidIsNotALock)
      .then(serviceStart)
      .expect(s.up and s.lock.start == s.proc.start and allInvariants)

  /// ND-S15: a damaged queue file is not replaced by an empty one.
  run ndS15Test =
    claimed1
      .then(publishStart(1))
      .then(damageQueue)
      .then(readQueue)
      .expect(s.queueFile == "asideAndStopped" and s.landingStopped and damagedQueueIsNotEmpty)
      .then(claim(2))
      .then(start(2))
      .expect(isRunning(s, 2) and allInvariants)

  /// ND-W2: a blocked task runs again after personRetry and ends.
  run ndW2Test =
    claimed1
      .then(failKind(1, "agentRun", "a"))
      .then(advance)
      .then(retryDue(1, "agentRun"))
      .then(failKind(1, "agentRun", "a"))
      .expect(blockedReached)
      .then(personRetry("writer", 1))
      .then(outcome(1, "done"))
      .expect(recoveredAfterRetry and allInvariants)

  /// personRetry without write access is refused.
  run readerCannotRetryTest =
    claimed1
      .then(failKind(1, "agentRun", "a"))
      .then(advance)
      .then(retryDue(1, "agentRun"))
      .then(failKind(1, "agentRun", "a"))
      .expect(not(canPersonRetry(s, "reader", 1)))
}

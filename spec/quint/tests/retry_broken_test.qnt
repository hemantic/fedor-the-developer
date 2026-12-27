// Broken variants of the no-dead-ends model. Each test reaches a state that
// violates one invariant.
module retry_broken_test {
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
    COUNT_PAST_LIMIT = true,
    PAUSE_PAST_MAX = true,
    KINDS_SHARE_COUNT = true,
    WAITING_COUNTS_ACTIVE = true,
    PERSON_WITHOUT_REASON = true,
    HARNESS_USES_COUNT = true,
    AGENT_RESET_CLEARS = true,
    DIAGNOSIS_ANY_RUN = true,
    BASE_BROKEN_BY_NAME = true,
    CANCEL_COUNTS_INFRA = true,
    OLD_HEAD_COUNTS_GREEN = true,
    NO_CHANGE_RERUNS = true,
    FAILED_PLAN_AWAITS = true,
    CHAT_RETURNS_ON_CI = true,
    PERSON_WAIT_TIMES_OUT = true,
    DAMAGED_READS_EMPTY = true,
    LOCK_IGNORES_START = true,
  ).* from "../retry"

  run claimed1 = init.then(claim(1)).then(start(1))

  /// ND-I1 breaks when the count may grow past the limit.
  run countPastLimitTest =
    claimed1
      .then(failKind(1, "agentRun", "a"))
      .then(advance)
      .then(retryDue(1, "agentRun"))
      .then(failKind(1, "agentRun", "a"))
      .then(advance)
      .then(advance)
      .then(retryDue(1, "agentRun"))
      .then(failKind(1, "agentRun", "a"))
      .expect(not(retriesBounded))

  /// ND-I2 breaks when a pause may exceed the longest pause.
  run pausePastMaxTest =
    init
      .then(harnessDown)
      .then(harnessUp)
      .then(harnessDown)
      .then(harnessUp)
      .then(harnessDown)
      .then(harnessUp)
      .then(harnessDown)
      .expect(not(pauseBounded))

  /// ND-I3 breaks when a failure of one kind changes every count.
  run kindsShareCountTest =
    claimed1
      .then(failKind(1, "agentRun", "a"))
      .expect(not(kindsIndependent))

  /// ND-I4 breaks when a waiting task still occupies a place.
  run waitingCountsActiveTest =
    claimed1
      .then(failKind(1, "agentRun", "a"))
      .expect(not(waitingIsNotActive))

  /// ND-I5 breaks when a person wait has no visible reason.
  run personWithoutReasonTest =
    claimed1
      .then(outcome(1, "needs_input"))
      .expect(not(everyWaitHasAReason))

  /// ND-I6 breaks when a harness outage increments a task count.
  run harnessUsesCountTest =
    claimed1
      .then(harnessDown)
      .expect(not(harnessOutageIsFree))

  /// ND-I7 breaks when an agent reset forgets the earlier count, so the
  /// same fingerprint can run past the limit.
  run agentResetClearsTest =
    claimed1
      .then(failKind(1, "agentRun", "a"))
      .then(advance)
      .then(retryDue(1, "agentRun"))
      .then(failKind(1, "agentRun", "a"))
      .then(agentRetry(1))
      .then(failKind(1, "agentRun", "a"))
      .then(advance)
      .then(retryDue(1, "agentRun"))
      .then(failKind(1, "agentRun", "a"))
      .then(advance)
      .then(advance)
      .then(retryDue(1, "agentRun"))
      .then(failKind(1, "agentRun", "a"))
      .expect(not(agentResetDoesNotLoop))

  /// ND-I8 breaks when diagnosis may use a run of another sha.
  run diagnosisAnyRunTest =
    claimed1
      .then(placeRun(1, 0, "ci", "success", Set(), "", ""))
      .then(newHead(1))
      .then(observeCi(1))
      .expect(not(evidenceIsExact))

  /// ND-I9 breaks when a matching check name is enough for baseBroken.
  run baseBrokenByNameTest =
    claimed1
      .then(placeRun(0, 0, "ci", "failure", Set("lint"), "", ""))
      .then(placeRun(1, 0, "ci", "failure", CHECKS, "", ""))
      .then(observeCi(1))
      .expect(diagOf(s, 1) == "baseBroken" and not(baseBrokenNeedsEvidence))

  /// ND-I10 breaks when a cancellation without evidence counts as infra.
  run cancelCountsInfraTest =
    claimed1
      .then(placeRun(1, 0, "ci", "cancelled", Set(), "", ""))
      .then(observeCi(1))
      .expect(not(cancelIsNotInfra))

  /// ND-I11 breaks when a new head keeps the old green sha.
  run oldHeadCountsGreenTest =
    claimed1
      .then(placeRun(1, 0, "ci", "success", Set(), "", ""))
      .then(observeCi(1))
      .then(checksGreen(1))
      .then(newHead(1))
      .expect(not(newHeadNeedsNewChecks))

  /// ND-I12 breaks when no_change starts another run.
  run noChangeRerunsTest =
    claimed1
      .then(outcome(1, "no_change"))
      .expect(not(noChangeAsksOnce))

  /// ND-I13 breaks when a failed planning run waits for approval.
  run failedPlanAwaitsTest =
    init
      .then(claim(1))
      .then(startPlanning(1))
      .then(outcome(1, "plan_fail"))
      .expect(not(failedPlanNeverAwaitsApproval))

  /// ND-I14 breaks when a chat-held task is given back after a conflict.
  run chatReturnsOnCiTest =
    claimed1
      .then(handoff(1))
      .then(chatConflict(1))
      .expect(not(chatKeepsItsTask))

  /// ND-I15 breaks when a person wait times out.
  run personWaitTimesOutTest =
    claimed1
      .then(outcome(1, "needs_input"))
      .then(advance)
      .then(advance)
      .then(advance)
      .then(advance)
      .expect(not(personWaitHasNoTimeout))

  /// ND-I16 breaks when a damaged queue is read as empty.
  run damagedReadsEmptyTest =
    init
      .then(damageQueue)
      .then(readQueue)
      .expect(not(damagedQueueIsNotEmpty))

  /// ND-I17 breaks when a reused pid still counts as the lock holder.
  run lockIgnoresStartTest =
    init
      .then(crashWithLock)
      .then(reboot)
      .expect(not(reusedPidIsNotALock))
}

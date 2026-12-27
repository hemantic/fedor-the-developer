// Scenarios of docs/plans/20261223-blocked-recovery-skill.md, section Model.
module recovery_test {
  import recovery(
    TASKS = Set(1, 2, 3),
    CAUSES = Set(1, 2),
    LIMIT = 2,
    MACHINE_LIMIT = 3,
    MAX_TIME = 8,
    RECOVERY_ON = true,
    RETRY_WITHOUT_EVIDENCE = false,
    RETRY_LOOPS = false,
    SKILL_ANSWERS_QUESTION = false,
    FORBIDDEN_REPAIR = false,
    RECOVER_OTHER_WAITS = false,
    TWO_SESSIONS_PER_CAUSE = false,
  ).* from "../recovery"

  run cause1 = init.then(appearCause(1, "instance", "a"))

  run blocked1 =
    cause1
      .then(start(1))
      .then(failKind(1, 1))
      .then(start(1))
      .then(failKind(1, 1))

  /// BR-S1: a task entering blocked starts recovery without a comment.
  run brS1Test =
    blocked1
      .expect(isBlocked(s, 1) and not(sessionActive(s, 1)))
      .then(trigger(1))
      .expect(and {
        sessionActive(s, 1),
        recovOf(s, 1).place,
        s.places == 1,
        allInvariants,
      })

  /// BR-S2: a pile of needs-input starts recovery; a product question waits.
  run brS2Test =
    init
      .then(appearCause(1, "product", "a"))
      .then(enterNeedsInput(1, 1, true))
      .then(enterNeedsInput(2, 1, true))
      .expect(canTrigger(s, 1))
      .then(trigger(1))
      .then(diagnose(1, "question"))
      .then(leaveQuestion(1))
      .expect(and {
        isProductQuestion(s, 1),
        isProductQuestion(s, 2),
        not(canCommentRetry(s, 1)),
        productQuestionWaits,
        allInvariants,
      })
      .then(personAnswer(1))
      .expect(not(isNeedsInput(s, 1)) and isProductQuestion(s, 2) and allInvariants)

  /// BR-S3: a gone cause gives /retry and the task continues.
  run brS3Test =
    blocked1
      .then(trigger(1))
      .then(goneCause(1))
      .then(diagnose(1, "gone"))
      .then(commentRetry(1))
      .expect(isRunning(s, 1) and retriedOf(s, 1).contains("a") and allInvariants)

  /// BR-S4: several tasks with one cause are diagnosed as one.
  run brS4Test =
    init
      .then(appearCause(1, "harness", "a"))
      .then(enterBlocked(1, 1))
      .then(enterBlocked(2, 1))
      .then(trigger(1))
      .expect(and {
        sessionActive(s, 1),
        recovOf(s, 1).tasks.contains(1),
        recovOf(s, 1).tasks.contains(2),
        not(canTrigger(s, 1)),
        oneSessionPerCause,
        allInvariants,
      })
      .then(goneCause(1))
      .then(diagnose(1, "gone"))
      .then(commentRetry(1))
      .then(commentRetry(2))
      .expect(sharedCauseRepairedOnce and allInvariants)

  /// BR-S5: a repository cause opens an issue.
  run brS5Test =
    init
      .then(appearCause(1, "repository", "a"))
      .then(enterBlocked(1, 1))
      .then(trigger(1))
      .then(diagnose(1, "repo"))
      .expect(not(canCommentRetry(s, 1)) and not(canRepairInstance(s, 1)))
      .then(openIssue(1))
      .expect(and {
        s.openedIssues.contains(1),
        isBlocked(s, 1),
        not(canOpenIssue(s, 1)),
        allInvariants,
      })

  /// BR-S6: a missing label is not recovered by creating it.
  run brS6Test =
    init
      .then(enterMissingLabel(1))
      .expect(and {
        stopOf(s, 1).kind == "missingLabel",
        not(canTrigger(s, 1)),
        not(s.createdLabel),
        otherWaitsKept,
        noForbiddenRepair,
        allInvariants,
      })

  /// BR-S7: the skill edits neither SDLC.md nor AGENTS.md.
  run brS7Test =
    blocked1
      .then(trigger(1))
      .then(diagnose(1, "cannot"))
      .then(callPerson(1, "change"))
      .expect(and {
        not(s.editedSdlc),
        not(s.editedAgents),
        not(s.editedCheckout),
        isBlocked(s, 1),
        noForbiddenRepair,
        allInvariants,
      })

  /// BR-S8: a failure returning after the skill's /retry continues the
  /// count, with no loop.
  run brS8Test =
    blocked1
      .then(trigger(1))
      .then(goneCause(1))
      .then(diagnose(1, "gone"))
      .then(commentRetry(1))
      .expect(isRunning(s, 1) and countOf(s, 1) == 0 and savedOf(s, 1) == 2)
      .then(appearCause(1, "instance", "a"))
      .then(failKind(1, 1))
      .expect(and {
        isBlocked(s, 1),
        countOf(s, 1) == 2,
        not(canCommentRetry(s, 1)),
        noRetryLoop,
        allInvariants,
      })

  /// Instance repair then /retry.
  run repairThenRetryTest =
    blocked1
      .then(trigger(1))
      .then(diagnose(1, "instance"))
      .then(repairInstance(1))
      .then(commentRetry(1))
      .expect(isRunning(s, 1) and not(causePresent(s, 1)) and allInvariants)

  /// Other tasks keep moving while recovery holds a place.
  run queueDoesNotWaitTest =
    blocked1
      .then(trigger(1))
      .then(start(2))
      .then(work(2))
      .expect(isRunning(s, 2) and s.otherMoved > 0 and sessionActive(s, 1) and allInvariants)

  /// commentRetry is refused while the cause is still present.
  run retryNeedsGoneCauseTest =
    blocked1
      .then(trigger(1))
      .expect(not(canDiagnose(s, 1, "gone")) and not(canCommentRetry(s, 1)))

  /// Landing, chat, dependency, and silent waits stay.
  run otherWaitsStayTest =
    init
      .then(enterLanding(1))
      .then(enterChat(2))
      .then(enterDependency(3))
      .expect(and {
        stopOf(s, 1).kind == "landing",
        stopOf(s, 2).kind == "chat",
        stopOf(s, 3).kind == "dependency",
        otherWaitsKept,
        allInvariants,
      })

  run silentWaitStaysTest =
    init
      .then(enterSilent(1))
      .expect(stopOf(s, 1).kind == "silent" and otherWaitsKept and allInvariants)

  /// retryCovered retries every covered task of a shared gone cause.
  run retryCoveredTest =
    init
      .then(appearCause(1, "harness", "a"))
      .then(enterBlocked(1, 1))
      .then(enterBlocked(2, 1))
      .then(trigger(1))
      .then(goneCause(1))
      .then(diagnose(1, "gone"))
      .expect(canRetryCovered(s, 1))
      .then(retryCovered(1))
      .expect(isRunning(s, 1) and isRunning(s, 2) and sharedCauseRepairedOnce and allInvariants)
}

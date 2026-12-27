// Broken variants of the blocked recovery model. Each test reaches a state
// that violates one invariant.
module recovery_broken_test {
  import recovery(
    TASKS = Set(1, 2, 3),
    CAUSES = Set(1, 2),
    LIMIT = 2,
    MACHINE_LIMIT = 3,
    MAX_TIME = 8,
    RECOVERY_ON = true,
    RETRY_WITHOUT_EVIDENCE = true,
    RETRY_LOOPS = true,
    SKILL_ANSWERS_QUESTION = true,
    FORBIDDEN_REPAIR = true,
    RECOVER_OTHER_WAITS = true,
    TWO_SESSIONS_PER_CAUSE = true,
  ).* from "../recovery"

  run blocked1 =
    init
      .then(appearCause(1, "instance", "a"))
      .then(enterBlocked(1, 1))

  /// BR-I1 breaks when the skill comments /retry while the cause is present.
  run retryWithoutEvidenceTest =
    blocked1
      .then(trigger(1))
      .then(diagnose(1, "gone"))
      .then(commentRetry(1))
      .expect(not(retryNeedsEvidence))

  /// BR-I2 breaks when the skill comments /retry again for the same
  /// fingerprint, and a returning failure starts the count from zero.
  run retryLoopsTest =
    blocked1
      .then(trigger(1))
      .then(goneCause(1))
      .then(diagnose(1, "gone"))
      .then(commentRetry(1))
      .then(appearCause(1, "instance", "a"))
      .then(failKind(1, 1))
      .then(start(1))
      .then(failKind(1, 1))
      .then(trigger(1))
      .then(goneCause(1))
      .then(diagnose(1, "gone"))
      .then(commentRetry(1))
      .expect(not(noRetryLoop))

  /// BR-I3 breaks when the skill leaves needs-input for a product question.
  run skillAnswersQuestionTest =
    init
      .then(appearCause(1, "product", "a"))
      .then(enterNeedsInput(1, 1, true))
      .then(enterNeedsInput(2, 1, true))
      .then(trigger(1))
      .then(diagnose(1, "question"))
      .then(leaveQuestion(1))
      .expect(not(productQuestionWaits))

  /// BR-I4 breaks when the skill creates a label or edits SDLC.md.
  run forbiddenRepairTest =
    init
      .then(createLabel)
      .then(editSdlc)
      .expect(not(noForbiddenRepair))

  /// BR-I5 breaks when the skill recovers a missing-label wait.
  run recoverOtherWaitsTest =
    init
      .then(enterMissingLabel(1))
      .then(recoverOtherWait(1))
      .expect(not(otherWaitsKept))

  /// BR-I6 breaks when a second recovery session starts for the same cause.
  run twoSessionsPerCauseTest =
    init
      .then(appearCause(1, "harness", "a"))
      .then(enterBlocked(1, 1))
      .then(enterBlocked(2, 1))
      .then(trigger(1))
      .then(trigger(1))
      .expect(not(oneSessionPerCause))
}

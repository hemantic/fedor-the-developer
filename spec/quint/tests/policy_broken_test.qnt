// Broken variants of the policy model. Each test reaches a state that
// violates an invariant, which shows the invariant is not vacuous.
module policy_broken_test {
  import policy(
    TASKS = Set(1, 2),
    CONFIGURED = Set("go", "claimed"),
    WRITERS = Set("writer"),
    USERS = Set("writer", "triage"),
    MAX_EDITS = 3,
    MAX_TIME = 8,
    RETRY_RESELECTS = true,
    FIRST_KEEPS_OLD = true,
    ACTIVATE_UNVALIDATED = true,
    LATE_RESULT_WINS = true,
    DROP_REFERENCED = true,
    SKIP_REVALIDATE = true,
    LAUNCH_BEFORE_SAVE = true,
    IGNORE_MISSING_LABEL = true,
    AUTH_WITHOUT_CHOICE = true,
  ).* from "../policy"

  run started =
    init.then(claim(1)).then(enterPhase(1, Plan)).then(launch(1))

  /// SL-I1 breaks when a retry reselects the active version.
  run retryReselectsTest =
    started
      .then(edit)
      .then(validate(1, Valid))
      .then(activate(1))
      .then(retry(1))
      .expect(not(phaseKeepsVersion))

  /// SL-I2 breaks when the first phase keeps an older version.
  run firstKeepsOldTest =
    init
      .then(edit)
      .then(validate(1, Valid))
      .then(activate(1))
      .then(claim(1))
      .then(enterPhase(1, Plan))
      .expect(not(newWorkGetsActive))

  /// SL-I3 breaks when a pending or mismatched revision becomes active.
  run activateUnvalidatedTest =
    init
      .then(edit)
      .then(activate(1))
      .expect(not(onlyValidPairsActive))

  /// SL-I4 breaks when a late result activates an earlier revision.
  run lateResultWinsTest =
    init
      .then(edit)
      .then(edit)
      .then(validate(2, Valid))
      .then(activate(2))
      .then(validate(1, Valid))
      .then(activate(1))
      .expect(not(lateResultCannotActivate))

  /// SL-I5 breaks when a snapshot still saved on a task is dropped.
  run dropReferencedTest =
    started
      .then(edit)
      .then(validate(1, Valid))
      .then(activate(1))
      .then(release(0))
      .expect(not(referencedSnapshotKept))

  /// SL-I6 breaks when entry skips revalidation of incompatible work.
  run skipRevalidateTest =
    started
      .then(finishPhase(1))
      .then(edit)
      .then(validate(1, Valid))
      .then(activate(1))
      .then(markIncompatible(1))
      .then(enterPhase(1, Implement))
      .expect(taskOf(s, 1).phase == Implement and not(boundaryRevalidates))

  /// SL-I7 breaks when a session starts before the phase version is saved.
  run launchBeforeSaveTest =
    init
      .then(claim(1))
      .then(launch(1))
      .expect(not(policySavedBeforeLaunch))

  /// SL-I8 breaks when claiming continues while a configured label is missing.
  run ignoreMissingLabelTest =
    init
      .then(labelDeleted("go"))
      .then(heartbeat)
      .then(claim(1))
      .expect(not(missingLabelHalts))

  /// SL-I9 breaks when a setup rerun records the authorization.
  run authWithoutChoiceTest =
    init
      .then(setupRerun)
      .expect(not(authorizationOnlyByChoice))
}

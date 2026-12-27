// Scenarios of docs/plans/20261222-settings-layers-and-setup.md, section Model.
module policy_test {
  import policy(
    TASKS = Set(1, 2),
    CONFIGURED = Set("go", "claimed"),
    WRITERS = Set("writer"),
    USERS = Set("writer", "triage"),
    MAX_EDITS = 3,
    MAX_TIME = 8,
    RETRY_RESELECTS = false,
    FIRST_KEEPS_OLD = false,
    ACTIVATE_UNVALIDATED = false,
    LATE_RESULT_WINS = false,
    DROP_REFERENCED = false,
    SKIP_REVALIDATE = false,
    LAUNCH_BEFORE_SAVE = false,
    IGNORE_MISSING_LABEL = false,
    AUTH_WITHOUT_CHOICE = false,
  ).* from "../policy"

  run started =
    init.then(claim(1)).then(enterPhase(1, Plan)).then(launch(1))

  /// SL-S1, SL-I9: only an explicit minimal choice records the authorization.
  run authorizationOnlyByChoiceTest =
    init
      .then(setupRerun)
      .expect(s.authorization == Absent and not(canSetupMinimal(s, "triage")))
      .then(labelDeleted("go"))
      .then(heartbeat)
      .then(observeMissingLabels)
      .expect(s.authorization == Absent)
      .then(setupMinimal("writer"))
      .expect(s.authorization == Recorded and allInvariants)
      .then(setupRerun)
      .expect(not(canSetupMinimal(s, "writer")) and s.authorization == Recorded and s.authLog.length() == 1)
      .then(consumeAuthorization)
      .expect(s.authorization == Consumed and not(canSetupMinimal(s, "writer")) and allInvariants)

  /// SL-S2, SL-I8, SL-L1: deleting a label stops the service; restoring it
  /// resumes and loses nothing. A failed request alone does not halt.
  run missingLabelHaltsTest =
    started
      .then(githubDown)
      .then(heartbeat)
      .expect(not(s.halted) and s.labels == Unknown)
      .then(githubUpAgain)
      .then(heartbeat)
      .then(labelDeleted("go"))
      .then(heartbeat)
      .expect(and {
        s.halted,
        not(canClaim(s, 2)),
        not(canEnterPhase(s, 1, Implement)),
        canSaveClosed(s, 1) == false,
        allInvariants,
      })
      .then(closeIssue(1))
      .then(saveClosed(1))
      .expect(taskOf(s, 1).savedClosed and taskOf(s, 1).version == 0)
      .then(labelRestored("go"))
      .then(heartbeat)
      .expect(and {
        not(s.halted),
        canClaim(s, 2),
        taskOf(s, 1).version == 0,
        allInvariants,
      })
      .then(claim(2))
      .then(enterPhase(2, Plan))
      .expect(taskOf(s, 2).phase == Plan and allInvariants)

  /// SL-S3, SL-I3: a contradicting SDLC.md keeps the last matched pair.
  run mismatchKeepsActiveTest =
    init
      .then(edit)
      .then(validate(1, Mismatch({ sentence: "sentence", setting: "setting" })))
      .expect(and {
        not(canActivate(s, 1)),
        s.active == 0,
        valOf(s, 1) == Mismatch({ sentence: "sentence", setting: "setting" }),
        allInvariants,
      })
      .then(edit)
      .then(validate(2, Invalid))
      .expect(not(canActivate(s, 2)) and s.active == 0 and allInvariants)

  /// SL-S4, SL-I1, SL-I2, SL-W1: a change during a phase: new units get it,
  /// a retry keeps the saved one after restart, the next phase checks the new one.
  run phaseKeepsVersionTest =
    started
      .then(edit)
      .then(validate(1, Valid))
      .then(activate(1))
      .expect(s.active == 1 and taskOf(s, 1).version == 0)
      .then(retry(1))
      .then(crash)
      .then(restart)
      .then(launch(1))
      .expect(taskOf(s, 1).version == 0 and allInvariants)
      .then(claim(2))
      .then(enterPhase(2, Plan))
      .then(launch(2))
      .expect(taskOf(s, 2).version == 1)
      .then(finishPhase(1))
      .expect(twoVersionsRunTogether and allInvariants)
      .then(enterPhase(1, Implement))
      .expect(and {
        taskOf(s, 1).phase == Implement,
        taskOf(s, 1).version == 1,
        taskOf(s, 1).evidence == 1,
        allInvariants,
      })

  /// SL-S5, SL-I4: two edits during validation: a late result for the first
  /// does not win.
  run lateResultCannotActivateTest =
    init
      .then(edit)
      .then(edit)
      .then(validate(2, Valid))
      .then(activate(2))
      .then(validate(1, Valid))
      .expect(and {
        not(canActivate(s, 1)),
        s.active == 2,
        allInvariants,
      })

  /// SL-I5: a referenced snapshot stays; an unused one can be released.
  run referencedSnapshotKeptTest =
    started
      .then(edit)
      .then(validate(1, Valid))
      .then(activate(1))
      .expect(not(canRelease(s, 0)) and s.snapshots.contains(0))
      .then(finishPhase(1))
      .then(enterPhase(1, Implement))
      .then(release(0))
      .expect(not(s.snapshots.contains(0)) and allInvariants)

  /// SL-I6: incompatible work stays with a reason and does not enter.
  run boundaryRevalidatesTest =
    started
      .then(finishPhase(1))
      .then(edit)
      .then(validate(1, Valid))
      .then(activate(1))
      .then(markIncompatible(1))
      .then(enterPhase(1, Implement))
      .expect(and {
        taskOf(s, 1).phase == Plan,
        taskOf(s, 1).blocked,
        taskOf(s, 1).reason == "incompatible",
        allInvariants,
      })
      .then(clearIncompatible(1))
      .then(enterPhase(1, Implement))
      .expect(taskOf(s, 1).phase == Implement and taskOf(s, 1).version == 1 and allInvariants)

  /// SL-I7: a session starts only after the phase version is saved.
  run policySavedBeforeLaunchTest =
    init
      .then(claim(1))
      .expect(not(canLaunch(s, 1)) and not(taskOf(s, 1).saved))
      .then(enterPhase(1, Plan))
      .expect(taskOf(s, 1).saved and canLaunch(s, 1))
      .then(launch(1))
      .expect(allInvariants)

  /// SL-I1: a transfer keeps the version saved at entry.
  run transferKeepsVersionTest =
    started
      .then(edit)
      .then(validate(1, Valid))
      .then(activate(1))
      .then(transfer(1))
      .expect(taskOf(s, 1).version == 0 and allInvariants)
}

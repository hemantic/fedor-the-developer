// Broken variants of the dispatcher composition. Each test reaches a state
// that violates an X invariant.
module dispatcher_broken_test {
  import dispatcher(
    TWO_WRITERS = true,
    DROP_WORK = true,
    LAND_UNFINISHED = true,
    RESELECT_POLICY = true,
    WRITE_DURING_BARRIER = true,
  ).* from "../dispatcher"

  run started =
    init
      .then(claimTask("a", 1))
      .then(announceTask("a", 1))
      .then(provisionTask("a", 1))

  run inPlan =
    started
      .then(enterPlan("a", 1))
      .then(launchPlan(1))

  run withWork =
    started
      .then(safetyAccess)
      .then(writerGo(1))
      .then(applyGo(1))
      .then(startAttempt(1))
      .then(agentCommit(1))

  /// X-I1 breaks when more than one instance may write for a task.
  run twoWritersTest =
    started
      .expect(not(singleWriterPerTask))

  /// X-I1 breaks when a write is recorded while the barrier is up.
  run writeDuringBarrierTest =
    started
      .then(duAdvance)
      .then(duAdvance)
      .then(duCheck)
      .then(duPrepare)
      .then(duRaiseBarrier)
      .then(registerWrite("a", 1))
      .expect(not(singleWriterPerTask))

  /// X-I2 breaks when a transfer drops the worktree that holds produced work.
  run dropWorkOnTransferTest =
    withWork
      .then(requestTransfer(1, "b"))
      .then(checkpointTransfer(1))
      .then(commitTransfer(1))
      .expect(not(noWorkLost))

  /// X-I2 breaks when a version switch drops the worktree that holds produced work.
  run dropWorkOnSwitchTest =
    withWork
      .then(duAdvance)
      .then(duAdvance)
      .then(duCheck)
      .then(duPrepare)
      .then(duRaiseBarrier)
      .then(duMigrate)
      .then(duSwitch)
      .expect(not(noWorkLost))

  /// X-I3 breaks when a sha that was never marked finished reaches the base.
  run landUnfinishedTest =
    init
      .then(publishDraft(1, 2))
      .then(landUnfinished(1))
      .expect(not(unfinishedNeverLands))

  /// X-I4 breaks when a transfer reselects the active policy version.
  run reselectOnTransferTest =
    inPlan
      .then(policyEdit)
      .then(policyValidate)
      .then(policyActivate)
      .then(requestTransfer(1, "b"))
      .then(checkpointTransfer(1))
      .then(commitTransfer(1))
      .expect(not(phasePolicyStable))

  /// X-I4 breaks when a version switch reselects the active policy version.
  run reselectOnSwitchTest =
    inPlan
      .then(policyEdit)
      .then(policyValidate)
      .then(policyActivate)
      .then(duAdvance)
      .then(duAdvance)
      .then(duCheck)
      .then(duPrepare)
      .then(duRaiseBarrier)
      .then(duMigrate)
      .then(duSwitch)
      .expect(not(phasePolicyStable))
}

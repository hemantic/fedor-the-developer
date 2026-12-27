// Scenarios of docs/plans/20261224-formal-model.md, cross-stage properties.
module dispatcher_test {
  import dispatcher(
    TWO_WRITERS = false,
    DROP_WORK = false,
    LAND_UNFINISHED = false,
    RESELECT_POLICY = false,
    WRITE_DURING_BARRIER = false,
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

  run transferred =
    inPlan
      .then(requestTransfer(1, "b"))
      .then(checkpointTransfer(1))
      .then(commitTransfer(1))
      .then(adoptTask("b", 1))

  run delayPasses =
    init.then(duAdvance).then(duAdvance)

  run switched =
    inPlan
      .then(duAdvance)
      .then(duAdvance)
      .then(duCheck)
      .then(duPrepare)
      .then(duRaiseBarrier)
      .then(duMigrate)
      .then(duSwitch)

  run landed =
    init
      .then(claimTask("a", 1))
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1))
      .then(promotePr(1))
      .then(enterLanding(1))
      .then(requestLand(1))
      .then(admitLand(1))
      .then(buildBatch)
      .then(batchCiGreen)
      .then(pushCandidate)

  /// Init holds every X invariant.
  run initHoldsTest =
    init.expect(allInvariants)

  /// X-S1, X-I1: after a claim only the owner may write.
  run singleWriterTest =
    started
      .then(registerWrite("a", 1))
      .expect(and {
        writersOf(1).size() == 1,
        writersOf(1).contains("a"),
        not(mayWrite("b", 1)),
        singleWriterPerTask,
        allInvariants,
      })

  /// X-S2, X-I1: a transfer moves the write right with the generation.
  run writerMovesOnTransferTest =
    transferred
      .then(registerWrite("b", 1))
      .expect(and {
        currentWriter(1) == "b",
        currentGen(1) == 1,
        not(mayWrite("a", 1)),
        singleWriterPerTask,
        allInvariants,
      })

  /// X-S3, X-I1, DU-I2: a raised barrier stops dispatcher writes.
  run barrierStopsWritesTest =
    started
      .then(duAdvance)
      .then(duAdvance)
      .then(duCheck)
      .then(duPrepare)
      .then(duRaiseBarrier)
      .expect(and {
        barrierUp,
        writersOf(1).size() == 0,
        not(mayWrite("a", 1)),
        singleWriterPerTask,
        allInvariants,
      })

  /// X-S4, X-I2, X-W1: a transfer keeps produced work.
  run transferKeepsWorkTest =
    withWork
      .then(enterPlan("a", 1))
      .then(requestTransfer(1, "b"))
      .then(checkpointTransfer(1))
      .then(commitTransfer(1))
      .expect(and {
        transferKeepsWork,
        noWorkLost,
        allInvariants,
      })

  /// X-S5, X-I2, X-W2: a version switch keeps produced work.
  run switchKeepsWorkTest =
    withWork
      .then(enterPlan("a", 1))
      .then(duAdvance)
      .then(duAdvance)
      .then(duCheck)
      .then(duPrepare)
      .then(duRaiseBarrier)
      .then(duMigrate)
      .then(duSwitch)
      .expect(and {
        switchKeepsWork,
        noWorkLost,
        allInvariants,
      })

  /// X-S6, X-I3: a draft sha does not land.
  run unfinishedStaysDraftTest =
    init
      .then(claimTask("a", 1))
      .then(publishDraft(1, 2))
      .expect(and {
        finishedSha(1) != 2,
        unfinishedNeverLands,
        allInvariants,
      })

  /// X-S7, X-I3, X-W3: a finished sha lands through the dispatcher.
  run finishedShaLandsTest =
    landed
      .expect(and {
        finishedShaLands,
        unfinishedNeverLands,
        allInvariants,
      })

  /// X-S8, X-I4: a transfer keeps the phase and the saved policy version.
  run transferKeepsPhasePolicyTest =
    inPlan
      .then(policyEdit)
      .then(policyValidate)
      .then(policyActivate)
      .then(requestTransfer(1, "b"))
      .then(checkpointTransfer(1))
      .then(commitTransfer(1))
      .expect(and {
        policyOf(1) == 0,
        phasePolicyStable,
        allInvariants,
      })

  /// X-S9, X-I4: a version switch keeps the phase and the saved policy version.
  run switchKeepsPhasePolicyTest =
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
      .expect(and {
        policyOf(1) == 0,
        phasePolicyStable,
        allInvariants,
      })

  /// Choosing, retry, recovery, and machine actions run in the composition.
  run otherModulesStepTest =
    started
      .then(choosingGo(1))
      .then(choosingPick)
      .then(startRetry(1))
      .then(retryFail(1))
      .then(recoveryCause)
      .then(recoveryBlock(1))
      .then(recoveryTrigger)
      .then(machinePlace("a"))
      .expect(and {
        waitsForPerson(1),
        allInvariants,
      })
}

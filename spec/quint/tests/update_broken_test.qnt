// Broken variants of the distribution and updates model. Each test reaches
// a state that violates one invariant.
module update_broken_test {
  import update(
    SERVICES = Set("dispatch", "collector"),
    DISPATCH = "dispatch",
    COLLECTOR = "collector",
    TASKS = Set(1, 2),
    SESSION = "x",
    OLD = 1,
    NEW = 2,
    DELAY = 1,
    VERIFY_LIMIT = 2,
    START_LIMIT = 2,
    MAX_TIME = 12,
    LOCAL_FORMAT = 1,
    TWO_MUTATING_VERSIONS = true,
    WRITE_DURING_BARRIER = true,
    TXN_ENDS_SESSION = true,
    CONSUME_TWICE = true,
    ROLLBACK_RESTORES_WORK = true,
    REINSTALL_SKIPPED = true,
    INSTALL_WITHDRAWN = true,
    ENABLE_ON_SWITCH = true,
    RETRY_BEFORE_ENDED = true,
    SWITCH_RESETS_TASK = true,
    WRITE_BLOCKED_SCOPE = true,
    CLAIM_NEWER_FORMAT = true,
    DOWNGRADE_DROPS_PROGRESS = true,
    RECOVERY_REPUBLISHES = true,
  ).* from "../update"

  run delayPasses = init.then(advance).then(advance)

  run switched =
    delayPasses
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(migrate)
      .then(switch)
      .then(beginVerify)

  /// DU-I1 breaks when two versions send dispatcher writes after the switch.
  run twoMutatingVersionsTest =
    switched
      .then(verifyTick("dispatch"))
      .then(verifyTick("collector"))
      .then(commit)
      .then(publish(1))
      .then(ingress(2))
      .expect(not(oneMutatingVersion))

  /// DU-I2 breaks when a write starts while the barrier is up.
  run writeDuringBarrierTest =
    init
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(publish(1))
      .expect(not(barrierHolds))

  /// DU-I3 breaks when a transaction step ends a live session.
  run txnEndsSessionTest =
    init
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .expect(not(sessionsSurvive))

  /// DU-I4 breaks when a durable result is consumed twice.
  run consumeTwiceTest =
    init
      .then(sessionEnds("x"))
      .then(consume(0))
      .then(consume(0))
      .expect(not(resultConsumedOnce))

  /// DU-I5 breaks when rollback restores worktrees and claims.
  run rollbackRestoresWorkTest =
    switched
      .then(localVerifyFail("dispatch"))
      .then(localVerifyFail("dispatch"))
      .then(rollback)
      .then(finishRollback)
      .expect(not(workIsNotRolledBack))

  /// DU-I6 breaks when a skipped version is installed again automatically.
  run reinstallSkippedTest =
    switched
      .then(verifyTick("dispatch"))
      .then(verifyTick("collector"))
      .then(commit)
      .then(manualDowngrade(OLD))
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .expect(not(failedReleaseSkipped))

  /// DU-I7 breaks when a withdrawn release is installed.
  run installWithdrawnTest =
    init
      .then(withdraw(NEW))
      .then(manualCheck)
      .then(prepare)
      .expect(not(withdrawnNotInstalled))

  /// DU-I8 breaks when the switch enables a disabled service.
  run enableOnSwitchTest =
    init
      .then(disableService("collector"))
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(migrate)
      .then(switch)
      .expect(not(serviceStatePreserved))

  /// DU-I9 breaks when a retry starts before the old run is known ended.
  run retryBeforeEndedTest =
    init
      .then(reboot)
      .then(recover)
      .then(retry(1))
      .expect(not(retryAfterRebootWaits))

  /// DU-I10 breaks when the switch resets task attempt, generation, phase,
  /// policy, and pending handover.
  run switchResetsTaskTest =
    init
      .then(beginHandover(1))
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(migrate)
      .then(switch)
      .expect(not(taskStatePreserved))

  /// DU-I11 breaks when a write proceeds for a task in blockedScope.
  run writeBlockedScopeTest =
    init
      .then(ingress(2))
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(settleInFlight)
      .then(migrate)
      .then(switch)
      .then(beginVerify)
      .then(verifyTick("dispatch"))
      .then(verifyTick("collector"))
      .then(commit)
      .then(claim(2))
      .then(publish(2))
      .expect(not(unreconciledStaysPaused))

  /// DU-I12 breaks when an instance claims a ticket after meeting a newer
  /// shared-record format.
  run claimNewerFormatTest =
    init
      .then(newerSharedFormat)
      .then(claim(2))
      .expect(not(newerFormatIsReadOnly))

  /// DU-I13 breaks when a manual downgrade drops results accepted since
  /// activation.
  run downgradeDropsProgressTest =
    switched
      .then(verifyTick("dispatch"))
      .then(verifyTick("collector"))
      .then(commit)
      .then(launch(1))
      .then(sessionEnds("x"))
      .then(consume(0))
      .then(manualDowngrade(OLD))
      .expect(not(downgradeKeepsProgress))

  /// DU-I14 breaks when recovery publishes a result twice.
  run recoveryRepublishesTest =
    init
      .then(sessionEnds("x"))
      .then(crash)
      .then(recover)
      .expect(not(noDuplicateAfterRecovery))
}

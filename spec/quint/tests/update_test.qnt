// Scenarios of docs/plans/20261223-distribution-and-updates.md, section Model.
module update_test {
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
    TWO_MUTATING_VERSIONS = false,
    WRITE_DURING_BARRIER = false,
    TXN_ENDS_SESSION = false,
    CONSUME_TWICE = false,
    ROLLBACK_RESTORES_WORK = false,
    REINSTALL_SKIPPED = false,
    INSTALL_WITHDRAWN = false,
    ENABLE_ON_SWITCH = false,
    RETRY_BEFORE_ENDED = false,
    SWITCH_RESETS_TASK = false,
    WRITE_BLOCKED_SCOPE = false,
    CLAIM_NEWER_FORMAT = false,
    DOWNGRADE_DROPS_PROGRESS = false,
    RECOVERY_REPUBLISHES = false,
  ).* from "../update"

  run delayPasses = init.then(advance).then(advance)

  run prepared =
    delayPasses.then(check).then(prepare)

  run barrierUp =
    prepared.then(raiseBarrier)

  run migrated =
    barrierUp.then(migrate)

  run switched =
    migrated.then(switch).then(beginVerify)

  run verified =
    switched.then(verifyTick("dispatch")).then(verifyTick("collector"))

  run committed =
    verified.then(commit)

  /// DU-S1: a new release arrives after the delay and all services run it.
  run duS1Test =
    init
      .expect(not(canCheck(s, false)))
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(migrate)
      .then(switch)
      .then(beginVerify)
      .then(verifyTick("dispatch"))
      .then(verifyTick("collector"))
      .then(commit)
      .expect(and {
        s.installed.current == NEW,
        svcOf(s, "dispatch").version == NEW,
        svcOf(s, "collector").version == NEW,
        svcOf(s, "dispatch").status == Running,
        svcOf(s, "collector").status == Running,
        not(s.barrier),
        allInvariants,
      })

  /// DU-S2: dispatch and collector switch in one transaction; disabled and
  /// paused stay so; an uncertain collector write makes no duplicate issue.
  run duS2Test =
    init
      .then(ingress(2))
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(settleInFlight)
      .expect(s.blockedScope.contains(2) and s.ingressIssues.contains(2))
      .then(migrate)
      .then(switch)
      .then(beginVerify)
      .then(verifyTick("dispatch"))
      .then(verifyTick("collector"))
      .then(commit)
      .then(reconcile(2))
      .expect(and {
        s.installed.current == NEW,
        not(canIngress(s, 2)),
        s.ingressIssues.contains(2),
        allInvariants,
      })

  run duS2PausedTest =
    init
      .then(pauseService("collector"))
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(migrate)
      .then(switch)
      .then(beginVerify)
      .then(verifyTick("dispatch"))
      .then(commit)
      .expect(svcOf(s, "collector").status == Paused and serviceStatePreserved and allInvariants)

  run duS2DisabledTest =
    init
      .then(disableService("collector"))
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(migrate)
      .then(switch)
      .then(beginVerify)
      .then(verifyTick("dispatch"))
      .then(commit)
      .expect(svcOf(s, "collector").status == Disabled and serviceStatePreserved and allInvariants)

  /// DU-S3, DU-W1: a session running during the update finishes and is published.
  run duS3Test =
    committed
      .expect(sessOf(s, "x").live and sessOf(s, "x").started == OLD)
      .then(sessionEnds("x"))
      .then(consume(0))
      .expect(and {
        upgradeWithLiveSession,
        s.results[0].published,
        s.results[0].consumes == 1,
        allInvariants,
      })

  /// DU-S4: a restart frees no live place and starts no second writer;
  /// after a reboot the run waits.
  run duS4Test =
    init
      .then(crash)
      .then(recover)
      .expect(and {
        sessOf(s, "x").live,
        sessOf(s, "x").placeHeld,
        not(canLaunch(s, 1)),
        sessionsSurvive,
        allInvariants,
      })
      .then(reboot)
      .then(recover)
      .expect(not(canRetry(s, 1)) and not(sessOf(s, "x").endedKnown))
      .then(confirmEnded)
      .then(retry(1))
      .expect(sessOf(s, "x").live and retryAfterRebootWaits and allInvariants)

  /// DU-S5: a release that cannot verify rolls back; a result and a
  /// person's merge during verification are both kept.
  run duS5Test =
    switched
      .then(sessionEnds("x"))
      .then(personMerge(1))
      .then(localVerifyFail("dispatch"))
      .then(localVerifyFail("dispatch"))
      .then(rollback)
      .then(finishRollback)
      .expect(and {
        rollbackCompletes,
        s.results.length() == 1,
        s.results[0].consumes == 0,
        taskOf(s, 1).merged,
        allInvariants,
      })
      .then(consume(0))
      .expect(not(canRetry(s, 1)) and s.results[0].consumes == 1 and noDuplicateAfterRecovery and allInvariants)

  /// DU-S6: a crash before or after activation leaves one mutating version.
  run duS6PreparedTest =
    prepared
      .then(crash)
      .then(recover)
      .expect(oneMutatingVersion and s.installed.current == OLD and allInvariants)

  run duS6BarrierTest =
    barrierUp
      .then(crash)
      .then(recover)
      .expect(s.barrier and oneMutatingVersion and not(canPublish(s, 1)) and allInvariants)

  run duS6SwitchedTest =
    migrated
      .then(switch)
      .then(crash)
      .then(recover)
      .expect(and {
        s.installed.current == NEW,
        svcOf(s, "dispatch").mode == Verify,
        oneMutatingVersion,
        allInvariants,
      })

  run duS6VerifyingTest =
    switched
      .then(verifyTick("dispatch"))
      .then(crash)
      .then(recover)
      .expect(oneMutatingVersion and s.barrier and allInvariants)

  run duS6CommittedTest =
    committed
      .then(crash)
      .then(recover)
      .expect(s.installed.current == NEW and oneMutatingVersion and allInvariants)

  run duS6RollingBackTest =
    switched
      .then(localVerifyFail("dispatch"))
      .then(localVerifyFail("dispatch"))
      .then(rollback)
      .then(crash)
      .then(recover)
      .then(finishRollback)
      .expect(s.installed.current == OLD and oneMutatingVersion and allInvariants)

  /// DU-S7: a manual downgrade keeps progress or is refused.
  run duS7Test =
    committed
      .then(sessionEnds("x"))
      .then(consume(0))
      .then(manualDowngrade(OLD))
      .expect(and {
        s.installed.current == OLD,
        s.results.length() == 1,
        s.results[0].consumes == 1,
        downgradeKeepsProgress,
        allInvariants,
      })

  /// DU-S8: a pending transfer and the phase policy survive; a late
  /// unfinished outcome is consumed once, as a draft.
  run duS8Test =
    init
      .then(beginHandover(1))
      .then(advance)
      .then(advance)
      .then(check)
      .then(prepare)
      .then(raiseBarrier)
      .then(migrate)
      .then(switch)
      .then(beginVerify)
      .then(sessionEndsUnfinished("x"))
      .then(verifyTick("dispatch"))
      .then(verifyTick("collector"))
      .then(commit)
      .expect(and {
        taskOf(s, 1).handover,
        taskOf(s, 1).phase == 2,
        taskOf(s, 1).policy == 1,
        taskOf(s, 1).attempt == 1,
        taskStatePreserved,
        allInvariants,
      })
      .then(consume(0))
      .expect(and {
        s.results[0].consumes == 1,
        s.results[0].draft,
        not(canConsume(s, 0)),
        allInvariants,
      })

  /// DU-S9: a withdrawn release is not installed.
  run duS9Test =
    init
      .then(withdraw(NEW))
      .then(advance)
      .then(advance)
      .expect(not(canCheck(s, false)) and not(canCheck(s, true)) and withdrawnNotInstalled and allInvariants)

  /// DU-S10: with GitHub unreachable, services keep running their version.
  run duS10Test =
    init
      .then(githubDown)
      .expect(and {
        not(canCheck(s, false)),
        not(canCheck(s, true)),
        svcOf(s, "dispatch").up,
        svcOf(s, "collector").up,
        s.installed.current == OLD,
        allInvariants,
      })
      .then(advance)
      .then(advance)
      .expect(s.installed.current == OLD and svcOf(s, "dispatch").version == OLD)

  /// DU-S11: after --back, the left version is not installed again.
  run duS11Test =
    committed
      .then(manualDowngrade(OLD))
      .expect(s.installed.skipped.contains(NEW) and s.installed.current == OLD)
      .then(advance)
      .then(advance)
      .expect(not(canCheck(s, false)) and failedReleaseSkipped and allInvariants)

  /// DU-S12: two machines with different versions do not damage claims.
  /// Modeled as meeting a newer shared-record format on this machine.
  run duS12Test =
    init
      .then(newerSharedFormat)
      .expect(and {
        not(canClaim(s, 2)),
        s.formatWrites == 0,
        newerFormatIsReadOnly,
        allInvariants,
      })

  /// Manual update still works when automatic updates are off.
  run autoupdateOffManualStillWorksTest =
    init
      .then(autoupdate(false))
      .then(advance)
      .then(advance)
      .expect(not(canCheck(s, false)))
      .then(manualCheck)
      .then(prepare)
      .expect(txnOpen(s) and allInvariants)

  /// Outside outage is not a verification failure.
  run outageIsNotVerifyFailureTest =
    switched
      .then(githubDown)
      .then(verifyTick("dispatch"))
      .then(verifyTick("collector"))
      .expect(txnOf(s).ticks == 0 and allVerified(s) and not(canRollback(s)))
      .then(githubUpAgain)
      .then(commit)
      .expect(s.installed.current == NEW and allInvariants)

  /// DU-W2: a release that cannot verify is rolled back and work continues.
  run rollbackCompletesTest =
    switched
      .then(localVerifyFail("dispatch"))
      .then(localVerifyFail("dispatch"))
      .then(rollback)
      .then(finishRollback)
      .then(publish(1))
      .expect(rollbackCompletes and allInvariants)
}

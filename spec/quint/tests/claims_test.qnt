// Scenarios of docs/plans/20261223-owned-claims.md, section Model.
// "a" is general; "b" and "c" both take tickets labeled "ui".
module claims_test {
  import claims(
    INSTANCES = Set("a", "b", "c"),
    GENERAL = "a",
    TAKES = Map("a" -> Set(), "b" -> Set("ui"), "c" -> Set("ui")),
    TASKS = Set(1, 2, 3),
    LABEL = Map(1 -> "", 2 -> "ui", 3 -> ""),
    USERS = Set("w", "r"),
    ACCESS = Map("w" -> "Write", "r" -> "Triage"),
    LIMIT = 2,
    DAY = 3,
    MAX_TIME = 8,
    MAX_OPS = 6,
    MAX_POLICY = 3,
    SETTLE_BY_OBSERVATION = false,
    NOTICE_WITHOUT_CAS = false,
    LAND_WITHOUT_FULL_RESERVE = false,
    LAND_WITHOUT_ROLE = false,
    COLLECT_WITHOUT_ROLE = false,
    ADOPT_WRONG_OWNER = false,
    PROVISION_BEFORE_COMMIT = false,
    RELEASE_TO_ABSENT = false,
    COMMIT_SKIPS_GEN = false,
    REGISTER_WITHOUT_OWNER = false,
    SILENCE_STEALS = false,
    COMMIT_DROPS_UNPUSHED = false,
    COMMIT_RESELECTS_POLICY = false,
    PROVISION_CHAT_HELD = false,
    CLAIM_UNFIT = false,
    RECLAIM_SAME_ATTEMPT = false,
  ).* from "../claims"

  // b holds ticket 2, announced, with a running session.
  run started = init.then(claim("b", 2)).then(announce("b", 2)).then(provision("b", 2))

  run dayPasses = advance.then(advance).then(advance)

  /// OC-S1: a ticket that fits two instances is claimed once.
  run claimedOnceTest =
    init
      .then(claim("b", 2))
      .expect(not(canClaim(s, "c", 2)) and claimOf(s, 2).owner == "b" and allInvariants)

  /// OC-S2: claiming removes the start label and the comment names the instance.
  run announceTest =
    init
      .then(claim("b", 2))
      .then(announce("b", 2))
      .expect(not(s.ready.contains(2)) and s.announced.contains((2, "b", 1)))

  /// OC-S3: an instance whose registry is empty adopts no other instance's task.
  run emptyRegistryAdoptsNothingTest =
    started
      .expect(and {
        not(canAdopt(s, "c", 2)),
        not(canRegister(s, "c", 2)),
        not(canProvision(s, "c", 2)),
        allInvariants,
      })

  /// OC-S4: a ticket with a specialist's label goes to the specialist; the
  /// general instance takes it only after every specialist was silent a day.
  run routingTest =
    init
      .expect(not(canClaim(s, "a", 2)) and not(canClaim(s, "c", 1)))
      .then(dayPasses)
      .expect(not(canClaim(s, "a", 2)))
      .then(heartbeat("a"))
      .then(claim("a", 2))
      .expect(claimOf(s, 2).owner == "a" and allInvariants)

  /// OC-S5: after a day of silence the task gets one notice and
  /// `needs-input`, and nobody else starts it.
  run silenceTest =
    started
      .then(dayPasses)
      .then(markSilent("a", 2))
      .expect(and {
        not(canMarkSilent(s, "a", 2)),
        not(canMarkSilent(s, "c", 2)),
        not(canClaim(s, "c", 2)),
        s.needsInput.contains(2),
        claimOf(s, 2).owner == "b",
        allInvariants,
      })

  /// OC-S15: a release and a new claim inside one silence period keep the
  /// notice. The silent instance claims only after it wrote its own record.
  run silenceSurvivesReclaimTest =
    started
      .then(dayPasses)
      .then(markSilent("a", 2))
      .then(stopSession("b", 2))
      .then(release("b", 2))
      .then(startSignal(2))
      .expect(not(canClaim(s, "b", 2)))
      .then(heartbeat("c"))
      .then(claim("c", 2))
      .expect(and {
        claimOf(s, 2).attempt == 2,
        claimOf(s, 2).notice == ("b", 0),
        not(canMarkSilent(s, "a", 2)),
        allInvariants,
      })

  /// OC-S5: the returning owner removes the mark and continues.
  run silenceEndsTest =
    started
      .then(dayPasses)
      .then(markSilent("a", 2))
      .then(heartbeat("b"))
      .expect(not(s.needsInput.contains(2)) and canRegister(s, "b", 2))

  /// OC-S6, OC-W1: after a transfer from a silent owner the receiver
  /// continues and publishes; the old owner, back, starts nothing and keeps
  /// its unpushed work on a rescue branch.
  run transferFromSilentOwnerTest =
    started
      .then(work("b", 2))
      .then(crash("b"))
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpointSilent("a", 2))
      .then(commit(2))
      .then(adopt("c", 2))
      .then(provision("c", 2))
      .then(work("c", 2))
      .then(register("c", 2, true))
      .then(apply(0))
      .then(restart("b"))
      .expect(not(canRegister(s, "b", 2)) and not(canProvision(s, "b", 2)))
      .then(staleReturn("b", 2))
      .expect(and {
        claimOf(s, 2).owner == "c",
        claimOf(s, 2).gen == 1,
        s.applied.length() == 1,
        transferCompletes,
        s.rescued.contains(("b", 2)),
        not(s.unpushed.contains(("b", 2))),
        allInvariants,
      })

  /// OC-S6: a reachable owner stops its run at the checkpoint.
  run transferFromReachableOwnerTest =
    started
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(commit(2))
      .then(adopt("c", 2))
      .then(provision("c", 2))
      .expect(not(s.sessions.contains(("b", 2))) and s.sessions.contains(("c", 2)) and allInvariants)

  /// OC-S16: a handover to a silent instance waits until that instance is heard from.
  run silentReceiverWaitsTest =
    started
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(dayPasses)
      .expect(not(canCommit(s, 2)))
      .then(heartbeat("c"))
      .then(commit(2))
      .expect(claimOf(s, 2).owner == "c" and allInvariants)

  /// OC-S7: competing transfers of one generation start one handover.
  run competingTransfersTest =
    started
      .then(requestTransfer("w", 2, "c", 1))
      .expect(not(canRequestTransfer(s, "w", 2, "a", 2)))
      .then(checkpoint(2))
      .then(commit(2))
      .expect(and {
        not(canCommit(s, 2)),
        claimOf(s, 2).owner == "c",
        s.commits.length() == 1,
        allInvariants,
      })

  /// OC-S7: a transfer to an instance without a record is refused.
  run unknownReceiverTest =
    started.expect(not(canRequestTransfer(s, "w", 2, "ghost", 1)))

  /// OC-S8: interruption before the commit resumes the same handover;
  /// interruption after it lets only the receiver continue.
  run interruptedTransferTest =
    started
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(crash("c"))
      .expect(not(canCommit(s, 2)))
      .then(restart("c"))
      .then(commit(2))
      .then(crash("c"))
      .then(restart("c"))
      .then(adopt("c", 2))
      .expect(not(canProvision(s, "b", 2)) and not(canRegister(s, "b", 2)))
      .then(provision("c", 2))
      .expect(s.commits.length() == 1 and allInvariants)

  /// OC-S9: a plain write without an answer from a silent owner keeps the
  /// handover pending, and may still take effect.
  run unsettledWriteKeepsPendingTest =
    started
      .then(register("b", 2, false))
      .then(crash("b"))
      .then(requestTransfer("w", 2, "c", 1))
      .expect(and {
        not(canSettle(s, "a", 0)),
        not(canCheckpointSilent(s, "a", 2)),
        not(canCommit(s, 2)),
      })
      .then(apply(0))
      .expect(claimOf(s, 2).owner == "b" and allInvariants)

  /// OC-S9: a conditional write is settled once the handover changed the
  /// claim, and a silent owner transfers from the last checkpoint.
  run conditionalWriteSettlesTest =
    started
      .then(register("b", 2, true))
      .then(crash("b"))
      .then(requestTransfer("w", 2, "c", 1))
      .expect(not(canApply(s, 0)))
      .then(settle("a", 0))
      .then(checkpointSilent("a", 2))
      .then(commit(2))
      .expect(not(canApply(s, 0)) and claimOf(s, 2).owner == "c" and allInvariants)

  /// OC-S9: an owner that answers its write lets the handover go on.
  run answeredWriteSettlesTest =
    started
      .then(register("b", 2, false))
      .then(apply(0))
      .then(answer(0))
      .then(requestTransfer("w", 2, "c", 1))
      .then(settle("b", 0))
      .then(checkpoint(2))
      .then(commit(2))
      .expect(claimOf(s, 2).owner == "c" and allInvariants)

  /// OC-S11: a transfer keeps the phase and its policy when the SDLC changes.
  run transferKeepsPolicyTest =
    started
      .then(enterPhase("b", 2))
      .then(policyChange)
      .then(requestTransfer("w", 2, "c", 1))
      .then(policyChange)
      .then(checkpoint(2))
      .then(commit(2))
      .expect(and {
        claimOf(s, 2).phase == 1,
        claimOf(s, 2).policy == 1,
        s.policy == 3,
        allInvariants,
      })

  /// OC-I12: the receiver does not start a chat-held task until it is released.
  run chatHeldTest =
    started
      .then(handoff(2))
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(commit(2))
      .then(adopt("c", 2))
      .expect(not(canProvision(s, "c", 2)))
      .then(releaseChat(2))
      .then(provision("c", 2))
      .expect(allInvariants)

  /// OC-I15: a new claim after the task ended takes the next attempt, and
  /// the stale generation of the earlier attempt gives no rights.
  run nextAttemptTest =
    started
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(commit(2))
      .then(adopt("c", 2))
      .then(release("c", 2))
      .then(startSignal(2))
      .then(claim("b", 2))
      .expect(and {
        claimOf(s, 2).attempt == 2,
        claimOf(s, 2).gen == 0,
        s.held.filter(h => h.inst == "b" and h.task == 2).size() == 2,
        allInvariants,
      })

  /// OC-S14: a single general instance claims, works, publishes, and ends.
  run singleInstanceTest =
    init
      .then(claim("a", 1))
      .then(announce("a", 1))
      .then(provision("a", 1))
      .then(work("a", 1))
      .then(register("a", 1, true))
      .then(apply(0))
      .then(answer(0))
      .then(settle("a", 0))
      .then(stopSession("a", 1))
      .then(release("a", 1))
      .expect(claimOf(s, 1).status == Ended and allInvariants)

  // a holds ticket 1, promoted, and marked ready to land.
  run readyA =
    init
      .then(claim("a", 1))
      .then(announce("a", 1))
      .then(provision("a", 1))
      .then(markReadyToLand("a", 1, 1))

  // a holds 1 and b holds 2, both ready to land.
  run twoReady =
    readyA
      .then(claim("b", 2))
      .then(announce("b", 2))
      .then(provision("b", 2))
      .then(markReadyToLand("b", 2, 1))

  /// OC-S10: a member's generation changes before all reservations; no
  /// landing write is sent.
  run generationChangesBeforeReserveTest =
    twoReady
      .then(enqueue("a", 1))
      .then(enqueue("a", 2))
      .then(reserve("a", 1))
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(commit(2))
      .expect(and {
        not(canReserve(s, "a", 2)),
        not(canLandWrite(s, "a")),
        s.landSends.length() == 0,
        allInvariants,
      })
      .then(clearBatch("a"))
      .expect(claimOf(s, 1).ops.size() == 0 and allInvariants)

  /// OC-S12: a writer who is not the owner transfers; a triage user cannot.
  run writerTransfersTriageCannotTest =
    started
      .expect(and {
        not(canRequestTransfer(s, "r", 2, "c", 1)),
        canRequestTransfer(s, "w", 2, "c", 1),
      })
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(commit(2))
      .expect(claimOf(s, 2).owner == "c" and allInvariants)

  /// OC-S13, OC-W2: both instances land through one queue; a failure
  /// returns to its owner. Only the landing holder sends landing writes.
  run oneQueueLandAndFailTest =
    twoReady
      .expect(and {
        not(canEnqueue(s, "b", 1)),
        not(canLandWrite(s, "b")),
        canCollect(s, "a"),
        not(canCollect(s, "b")),
      })
      .then(enqueue("a", 1))
      .then(enqueue("a", 2))
      .then(reserve("a", 1))
      .then(reserve("a", 2))
      .then(landFail("a", 2))
      .expect(and {
        s.returned.contains(2),
        claimOf(s, 2).owner == "b",
        claimOf(s, 2).readySha == 0,
        canRegister(s, "b", 2),
        allInvariants,
      })
      .then(landWrite("a"))
      .expect(and {
        s.landed.contains(1),
        s.landOks.length() == 1,
        allInvariants,
      })

  /// OC-W2: a batch with members of two owners lands.
  run batchLandsTest =
    twoReady
      .then(enqueue("a", 1))
      .then(enqueue("a", 2))
      .then(reserve("a", 1))
      .then(reserve("a", 2))
      .then(landWrite("a"))
      .expect(batchLands and allInvariants)

  /// OC-I13: only the ingress holder runs collectors.
  run oneIngressTest =
    init
      .then(collect("a"))
      .expect(s.collectors.length() == 1 and not(canCollect(s, "b")) and allInvariants)

  /// A draft pull request does not enter the landing queue.
  run draftDoesNotEnqueueTest =
    init
      .then(claim("a", 1))
      .then(announce("a", 1))
      .then(provision("a", 1))
      .then(work("a", 1))
      .expect(s.draft.get(1) and not(canEnqueue(s, "a", 1)))
      .then(markReadyToLand("a", 1, 1))
      .expect(not(s.draft.get(1)) and canEnqueue(s, "a", 1))
}

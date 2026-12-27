// Broken variants of the owned claims model. Each test reaches a state that
// violates an invariant, which shows the invariant is not vacuous.
module claims_broken_test {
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
    SETTLE_BY_OBSERVATION = true,
    NOTICE_WITHOUT_CAS = true,
    LAND_WITHOUT_FULL_RESERVE = true,
    LAND_WITHOUT_ROLE = true,
    COLLECT_WITHOUT_ROLE = true,
    ADOPT_WRONG_OWNER = true,
    PROVISION_BEFORE_COMMIT = true,
    RELEASE_TO_ABSENT = true,
    COMMIT_SKIPS_GEN = true,
    REGISTER_WITHOUT_OWNER = true,
    SILENCE_STEALS = true,
    COMMIT_DROPS_UNPUSHED = true,
    COMMIT_RESELECTS_POLICY = true,
    PROVISION_CHAT_HELD = true,
    CLAIM_UNFIT = true,
    RECLAIM_SAME_ATTEMPT = true,
  ).* from "../claims"

  run started = init.then(claim("b", 2)).then(announce("b", 2)).then(provision("b", 2))

  /// OC-I2 breaks when a write counts as settled because GitHub does not
  /// show it yet: the old owner's late write lands after the commit.
  run settleByObservationTest =
    started
      .then(register("b", 2, false))
      .then(crash("b"))
      .then(requestTransfer("w", 2, "c", 1))
      .then(settle("a", 0))
      .then(checkpointSilent("a", 2))
      .then(commit(2))
      .then(apply(0))
      .expect(not(noStaleWrite))

  /// OC-I16 breaks when the silence notice is posted without the
  /// conditional update on the claim.
  run noticeWithoutCasTest =
    started
      .then(advance)
      .then(advance)
      .then(advance)
      .then(markSilent("a", 2))
      .then(markSilent("a", 2))
      .expect(not(oneSilenceNotice))

  run readyA =
    init
      .then(claim("a", 1))
      .then(announce("a", 1))
      .then(provision("a", 1))
      .then(markReadyToLand("a", 1, 1))

  run twoReady =
    readyA
      .then(claim("b", 2))
      .then(announce("b", 2))
      .then(provision("b", 2))
      .then(markReadyToLand("b", 2, 1))

  /// OC-I9 breaks when a landing write is sent before every member is reserved.
  run landWithoutFullReserveTest =
    twoReady
      .then(enqueue("a", 1))
      .then(enqueue("a", 2))
      .then(reserve("a", 1))
      .then(landWrite("a"))
      .expect(not(batchAllOrNothing))

  /// OC-I10 breaks when an instance that does not hold landing sends a
  /// landing write.
  run landWithoutRoleTest =
    twoReady
      .then(enqueue("b", 1))
      .then(enqueue("b", 2))
      .then(reserve("b", 1))
      .then(reserve("b", 2))
      .then(landWrite("b"))
      .expect(not(oneLander))

  /// OC-I13 breaks when an instance that does not hold ingress runs collectors.
  run collectWithoutRoleTest =
    init.then(collect("b")).expect(not(oneIngress))

  /// OC-I1 breaks when an instance adopts a task whose claim names another owner.
  run adoptWrongOwnerTest =
    started.then(adopt("c", 2)).expect(not(ownerMatchesClaim))

  /// OC-I3 breaks when a session starts for an instance the claim does not name.
  run provisionBeforeCommitTest =
    started
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(commit(2))
      .then(provision("b", 2))
      .expect(not(receiverWaitsForCommit))

  /// OC-I4 breaks when release marks the claim absent.
  run releaseToAbsentTest =
    init
      .then(claim("a", 1))
      .then(announce("a", 1))
      .then(provision("a", 1))
      .then(stopSession("a", 1))
      .then(release("a", 1))
      .expect(not(noUnclaimedInterval))

  /// OC-I5 breaks when a commit raises the generation by more than one.
  run commitSkipsGenTest =
    started
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(commit(2))
      .expect(not(oneCommitPerGeneration))

  /// OC-I6 breaks when an instance registers a write without owning the claim.
  run registerWithoutOwnerTest =
    started.then(register("c", 2, true)).expect(not(labelNeverOwns))

  /// OC-I7 breaks when a silence notice records an owner change that no
  /// requested handover committed.
  run silenceStealsTest =
    started
      .then(advance)
      .then(advance)
      .then(advance)
      .then(markSilent("a", 2))
      .expect(not(silenceNeverTransfers))

  /// OC-I8 breaks when a commit drops the old owner's hold while unpushed
  /// work remains.
  run commitDropsUnpushedTest =
    started
      .then(work("b", 2))
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(commit(2))
      .expect(not(staleOwnerKeepsWork))

  /// OC-I11 breaks when a commit writes the live policy instead of the checkpoint.
  run commitReselectsPolicyTest =
    started
      .then(requestTransfer("w", 2, "c", 1))
      .then(checkpoint(2))
      .then(policyChange)
      .then(commit(2))
      .expect(not(checkpointCarriesPolicy))

  /// OC-I12 breaks when a session starts for a chat-held task.
  run provisionChatHeldTest =
    init
      .then(claim("b", 2))
      .then(announce("b", 2))
      .then(handoff(2))
      .then(provision("b", 2))
      .expect(not(chatHeldNotLaunched))

  /// OC-I14 breaks when a general instance claims a specialist ticket.
  run claimUnfitTest =
    init.then(claim("a", 2)).expect(not(ticketsGoWhereTheyFit))

  /// OC-I15 breaks when a new claim reuses the previous attempt number.
  run reclaimSameAttemptTest =
    init
      .then(claim("a", 1))
      .then(announce("a", 1))
      .then(provision("a", 1))
      .then(stopSession("a", 1))
      .then(release("a", 1))
      .then(startSignal(1))
      .then(claim("a", 1))
      .expect(not(attemptsGrow))
}

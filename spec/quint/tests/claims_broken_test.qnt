// Broken variants of the owned claims model. Each test reaches a state that
// violates an invariant, which shows the invariant is not vacuous.
module claims_broken_test {
  import claims(
    INSTANCES = Set("a", "b", "c"),
    GENERAL = "a",
    TAKES = Map("a" -> Set(), "b" -> Set("ui"), "c" -> Set("ui")),
    TASKS = Set(1, 2, 3),
    LABEL = Map(1 -> "", 2 -> "ui", 3 -> ""),
    LIMIT = 2,
    DAY = 3,
    MAX_TIME = 8,
    MAX_OPS = 6,
    MAX_POLICY = 3,
    SETTLE_BY_OBSERVATION = true,
    NOTICE_WITHOUT_CAS = true,
  ).* from "../claims"

  run started = init.then(claim("b", 2)).then(announce("b", 2)).then(provision("b", 2))

  /// OC-I2 breaks when a write counts as settled because GitHub does not
  /// show it yet: the old owner's late write lands after the commit.
  run settleByObservationTest =
    started
      .then(register("b", 2, false))
      .then(crash("b"))
      .then(requestTransfer(2, "c"))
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
}

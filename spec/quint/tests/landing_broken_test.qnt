module landing_broken_test {
  import landing(
    TASKS = Set(1, 2, 3),
    USERS = Set("writer", "triage"),
    ACCESS = Map("writer" -> "Write", "triage" -> "Triage"),
    WRITER = "writer",
    TRIAGE = "triage",
    BATCH_SIZE = 3,
    MAX_ROUNDS = 2,
    QUEUE_ATTEMPTS = 2,
    CI_LIMIT = 6,
    MAX_TIME = 12,
    MAX_SHA = 80,
    MAX_POLICY = 3,
    CI_ENABLED = true,
    REVIEW_ENABLED = false,
    METHOD = "queue",
    MODE = "command",
    LAND_UNCHECKED = true,
    LAND_DRAFT = true,
    LAND_WITHOUT_CI = true,
    LAND_WITHOUT_REQUEST = true,
    IGNORE_NATIVE_QUEUE = true,
    REVIEWER_WRITES = true,
    LAND_BLOCKING_REVIEW = true,
    REUSE_OLD_EVIDENCE = true,
    SECOND_MERGE = true,
    DONE_WITHOUT_PROOF = true,
    PUSH_FAILING = true,
    BLAME_INTERACTION = true,
    REQUEST_ENDS_ON_COMMIT = true,
    IGNORE_REQUIREMENTS = true,
    PAUSE_ON_PERSON_PUSH = true,
    SKIP_POLICY_REVALIDATE = true,
  ).* from "../landing"

  run ready1 =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(enterLanding(1))
      .then(requestLand("writer", 1))

  /// RL-I1 breaks when a sha lands without green evidence on that sha.
  run landUncheckedTest =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(promote(1))
      .then(enterLanding(1))
      .then(admit(1))
      .then(buildBatch)
      .then(pushCandidate)
      .then(writeAnswer(true))
      .expect(not(landsOnlyCheckedCommit))

  /// RL-I2 breaks when a draft is admitted.
  run landDraftTest =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(enterLanding(1))
      .then(admit(1))
      .expect(not(noDraftLands))

  /// RL-I4 breaks when command mode lands without a request.
  run landWithoutRequestTest =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(enterLanding(1))
      .then(admit(1))
      .then(buildBatch)
      .then(batchCiReport("green"))
      .then(pushCandidate)
      .expect(not(commandModeNeedsRequest))

  /// RL-I6 breaks when a review changes the head.
  run reviewerWritesTest =
    init
      .then(changePolicy(true, true))
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(reviewFinding(1, 2, "clear"))
      .expect(not(reviewerDoesNotWrite))

  /// RL-I8 breaks when a new head reuses old evidence.
  run reuseOldEvidenceTest =
    ready1
      .then(admit(1))
      .then(personPush(1))
      .then(buildBatch)
      .then(batchCiReport("green"))
      .then(pushCandidate)
      .expect(not(newHeadNeedsNewEvidence))

  /// RL-I9 breaks when a second merge is sent while the first is unknown.
  run secondMergeTest =
    ready1
      .then(admit(1))
      .then(buildBatch)
      .then(batchCiReport("green"))
      .then(pushCandidate)
      .then(pushCandidate)
      .expect(not(noSecondMerge))

  /// RL-I10 breaks when done is set without proof of a merge.
  run doneWithoutProofTest =
    init
      .then(observeMerged(1))
      .expect(not(doneNeedsProof))

  /// RL-I11 breaks when a failing candidate is pushed.
  run pushFailingTest =
    ready1
      .then(admit(1))
      .then(buildBatch)
      .then(batchCiReport("red"))
      .then(pushCandidate)
      .expect(not(failingCandidateNotPushed))

  /// RL-I12 breaks when an interaction is blamed on the members or the base.
  run blameInteractionTest =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(enterLanding(1))
      .then(admit(1))
      .then(publishDraft(2, 3))
      .then(markFinished(2, 3))
      .then(ciReport(3, 1, "green"))
      .then(promote(2))
      .then(enterLanding(2))
      .then(admit(2))
      .then(buildBatch)
      .then(batchCiReport("red"))
      .then(splitBatch)
      .then(memberCiReport(1, "green"))
      .then(memberCiReport(2, "green"))
      .then(baseCiReport("green"))
      .then(diagnoseBatch)
      .expect(not(interactionNotBlamed))

  /// RL-I13 breaks when a new commit ends the land request.
  run requestEndsOnCommitTest =
    ready1
      .then(personPush(1))
      .expect(not(requestSurvivesFixes))

  /// RL-I14 breaks when landing ignores missing approvals.
  run ignoreRequirementsTest =
    ready1
      .then(changeRules(false, false, true, true))
      .then(admit(1))
      .then(buildBatch)
      .then(batchCiReport("green"))
      .then(pushCandidate)
      .expect(not(requirementsChecked))

  /// RL-I15 breaks when a person merge pauses claiming.
  run pauseOnPersonPushTest =
    init
      .then(publishDraft(1, 2))
      .then(personMerge(1))
      .expect(not(baseMoveDoesNotPauseClaiming))

  /// RL-I16 breaks when landing skips revalidation at phase entry.
  run skipPolicyRevalidateTest =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(changePolicy(true, true))
      .then(enterLanding(1))
      .then(admit(1))
      .then(buildBatch)
      .then(batchCiReport("green"))
      .then(pushCandidate)
      .expect(not(policyAtEntry))
}

// Broken variant for RL-I7: landing with a blocking review.
module landing_broken_review_test {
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
    REVIEW_ENABLED = true,
    METHOD = "queue",
    MODE = "command",
    LAND_UNCHECKED = true,
    LAND_DRAFT = true,
    LAND_WITHOUT_CI = true,
    LAND_WITHOUT_REQUEST = true,
    IGNORE_NATIVE_QUEUE = true,
    REVIEWER_WRITES = false,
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

  /// RL-I7 breaks when a blocking review still lands.
  run landBlockingReviewTest =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(reviewFinding(1, 2, "blocking"))
      .then(markFinished(1, 2))
      .then(promote(1))
      .then(enterLanding(1))
      .then(admit(1))
      .then(buildBatch)
      .then(batchCiReport("green"))
      .then(pushCandidate)
      .expect(not(blockingReviewBlocks))
}

// Auto-mode scenarios of docs/plans/20261223-review-and-landing.md.
module landing_auto_test {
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
    MODE = "auto",
    LAND_UNCHECKED = false,
    LAND_DRAFT = false,
    LAND_WITHOUT_CI = false,
    LAND_WITHOUT_REQUEST = false,
    IGNORE_NATIVE_QUEUE = false,
    REVIEWER_WRITES = false,
    LAND_BLOCKING_REVIEW = false,
    REUSE_OLD_EVIDENCE = false,
    SECOND_MERGE = false,
    DONE_WITHOUT_PROOF = false,
    PUSH_FAILING = false,
    BLAME_INTERACTION = false,
    REQUEST_ENDS_ON_COMMIT = false,
    IGNORE_REQUIREMENTS = false,
    PAUSE_ON_PERSON_PUSH = false,
    SKIP_POLICY_REVALIDATE = false,
  ).* from "../landing"

  /// RL-S3: a draft never lands in auto mode either.
  run rlS3autoTest =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(setGate(1, true))
      .then(enterLanding(1))
      .expect(prOf(s, 1).draft and not(canAdmit(s, 1)) and noDraftLands)
}

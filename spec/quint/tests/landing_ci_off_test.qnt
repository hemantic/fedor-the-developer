// CI-off scenarios of docs/plans/20261223-review-and-landing.md.
module landing_ci_off_test {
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
    CI_ENABLED = false,
    REVIEW_ENABLED = false,
    METHOD = "queue",
    MODE = "command",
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

  /// RL-S15, RL-I3, RL-L2: CI off: /land merges nothing; a person's merge
  /// completes the task.
  run rlS15Test =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(promote(1))
      .then(enterLanding(1))
      .then(requestLand("writer", 1))
      .expect(not(canAdmit(s, 1)) and noCiNoLanding)
      .then(personMerge(1))
      .then(observeMerged(1))
      .expect(isDone(s, 1) and allInvariants)
}

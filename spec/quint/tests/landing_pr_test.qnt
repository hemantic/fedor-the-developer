// Pull-request method scenarios of docs/plans/20261223-review-and-landing.md.
module landing_pr_test {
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
    METHOD = "pullRequest",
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

  run ready1 =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(enterLanding(1))
      .then(requestLand("writer", 1))
      .then(admit(1))

  /// RL-S17, RL-W2: the PR method works where direct pushes are forbidden.
  run rlS17Test =
    init
      .then(changeRules(false, false, false, false))
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(enterLanding(1))
      .then(requestLand("writer", 1))
      .then(admit(1))
      .then(prMerge(1))
      .then(writeAnswer(true))
      .then(observeMerged(1))
      .expect(landsByPullRequest and isDone(s, 1) and allInvariants)

  /// RL-S7: a lost answer to a PR merge does not send a second merge.
  run rlS7prTest =
    ready1
      .then(prMerge(1))
      .expect(mergeUnknown(s, 1) and not(canPrMerge(s, 1)) and not(canCleanup(s, 1)))
      .then(writeTakesEffect)
      .then(observeMerged(1))
      .expect(isDone(s, 1) and noSecondMerge and allInvariants)

  /// RL-S9 on the PR method: native queue required, no merge write.
  run rlS9prTest =
    ready1
      .then(changeRules(true, false, false, false))
      .expect(not(canPrMerge(s, 1)) and nativeQueueRefused)
}

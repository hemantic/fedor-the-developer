// Liveness of RL on small bounds, checked with
// `quint verify --backend tlc --temporal`. Both tasks start in the line, with
// their checks done, so the step holds only landing. `disturb` limits what
// would repeat without an end.
module landing_live {
  import landing(
    TASKS = Set(1, 2),
    USERS = Set("writer", "triage"),
    ACCESS = Map("writer" -> "Write", "triage" -> "Triage"),
    WRITER = "writer",
    TRIAGE = "triage",
    BATCH_SIZE = 2,
    MAX_ROUNDS = 2,
    QUEUE_ATTEMPTS = 2,
    CI_LIMIT = 1,
    MAX_TIME = 12,
    MAX_SHA = 80,
    MAX_POLICY = 0,
    CI_ENABLED = true,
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


  var left: int

  pure def admittedState(method: str): State = initState
    .with("settings", initState.settings.with("method", method))
    .with("pr", TASKS.mapBy(t => emptyPr.with("head", t + 1).with("draft", false)))
    .with("finished", TASKS.mapBy(t => t + 1))
    .with("ci", TASKS.map(t => t + 1).mapBy(_ => { base: 1, result: "green", policy: 0 }))
    .with("nextSha", 4)
    .with("landRequest", TASKS.mapBy(_ => { inForce: true, writer: WRITER }))
    .with("inLanding", TASKS)
    .with("landingPolicy", TASKS.mapBy(_ => 0))
    .with("revalidated", TASKS.mapBy(_ => true))
    .with("admitted", TASKS)
    .with("queue", initState.queue.with("entries", if (method == "queue")
      List({ task: 1, sha: 2, policy: 0 }, { task: 2, sha: 3, policy: 0 })
    else List()))

  action startWith(tries: int): bool = {
    nondet method = Set("queue", "pullRequest").oneOf()
    all { s' = admittedState(method), left' = tries }
  }

  action liveInit = startWith(2)

  action free = {
    nondet t = TASKS.oneOf()
    any {
      queueForward,
      splitBatch,
      taskForward(t),
      ciTimePasses,
      batchCiReport("green"),
      writeTakesEffect,
      writeAnswer(true),
      crash,
      restart,
      githubDown,
      githubUpAgain,
    }
  }

  action disturb = {
    nondet t = TASKS.oneOf()
    any {
      batchCiReport("red"),
      { nondet result = Set("green", "red").oneOf()
        memberCiReport(t, result) },
      writeAnswer(false),
      personPush(t),
      personMerge(t),
      personPushBase,
      withdrawLand(WRITER, t),
      baseCiReport("red"),
      changeRules(false, false, false, false),
    }
  }

  action liveStep = any {
    all { free, left' = left },
    all { left > 0, disturb, left' = left - 1 },
  }
}

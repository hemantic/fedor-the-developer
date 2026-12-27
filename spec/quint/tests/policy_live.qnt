// Liveness of SL on small bounds, checked with
// `quint verify --backend tlc --temporal`. The step leaves out what only
// writes history, and `disturb` limits what would repeat without an end.
module policy_live {
  import policy(
    TASKS = Set(1),
    CONFIGURED = Set("go"),
    WRITERS = Set("writer"),
    USERS = Set("writer"),
    MAX_EDITS = 2,
    MAX_TIME = 0,
    RETRY_RESELECTS = false,
    FIRST_KEEPS_OLD = false,
    ACTIVATE_UNVALIDATED = false,
    LATE_RESULT_WINS = false,
    DROP_REFERENCED = false,
    SKIP_REVALIDATE = false,
    LAUNCH_BEFORE_SAVE = false,
    IGNORE_MISSING_LABEL = false,
    AUTH_WITHOUT_CHOICE = false,
  ).* from "../policy"

  var left: int

  action liveInit = all { init, left' = 1 }

  action free = any {
    edit,
    { nondet r = 0.to(MAX_EDITS).oneOf()
      nondet result = Set(Valid, Invalid).oneOf()
      validate(r, result) },
    { nondet r = 0.to(MAX_EDITS).oneOf()
      activate(r) },
    { nondet v = 0.to(MAX_EDITS).oneOf()
      release(v) },
    claim(1),
    { nondet p = Set(Plan, Implement, Review, Landing).oneOf()
      enterPhase(1, p) },
    launch(1),
    finishPhase(1),
    saveClosed(1),
    labelDeleted("go"),
    labelRestored("go"),
    readLabels,
    labelReadFails,
    heartbeat,
    crash,
    restart,
    githubDown,
    githubUpAgain,
  }

  action disturb = any { closeIssue(1), retry(1) }

  action liveStep = any {
    all { free, left' = left },
    all { left > 0, disturb, left' = left - 1 },
  }
}

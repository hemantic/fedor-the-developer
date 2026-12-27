// Liveness of ND on small bounds, checked with
// `quint verify --backend tlc --temporal`. `disturb` limits what would repeat
// without an end, and a failure comes only while its pause can still pass.
module retry_live {
  import retry(
    TASKS = Set(1),
    USERS = Set("writer", "reader"),
    ACCESS = Map("writer" -> "Write", "reader" -> "Read"),
    WRITER = "writer",
    KINDS = Set("agentRun", "checkFailed", "ciInfra", "ciMissing", "ciUnresolved"),
    LIMIT = 2,
    FIRST_PAUSE = 1,
    MAX_PAUSE = 1,
    INSTANCE_LIMIT = 1,
    MAX_TIME = 2,
    MAX_RUNS = 3,
    WORKFLOW = "ci",
    CHECKS = Set("test"),
    USES_LABELS = true,
    DAY = 4,
    SERVICE_PID = 7,
    COUNT_PAST_LIMIT = false,
    PAUSE_PAST_MAX = false,
    KINDS_SHARE_COUNT = false,
    WAITING_COUNTS_ACTIVE = false,
    PERSON_WITHOUT_REASON = false,
    HARNESS_USES_COUNT = false,
    AGENT_RESET_CLEARS = false,
    DIAGNOSIS_ANY_RUN = false,
    BASE_BROKEN_BY_NAME = false,
    CANCEL_COUNTS_INFRA = false,
    OLD_HEAD_COUNTS_GREEN = false,
    NO_CHANGE_RERUNS = false,
    FAILED_PLAN_AWAITS = false,
    CHAT_RETURNS_ON_CI = false,
    PERSON_WAIT_TIMES_OUT = false,
    DAMAGED_READS_EMPTY = false,
    LOCK_IGNORES_START = false,
  ).* from "../retry"


  var left: int

  action liveInit = all { init, left' = 3 }

  action free = any {
    claim(1),
    start(1),
    { nondet k = KINDS.oneOf()
      retryDue(1, k) },
    waitCi(1),
    observeNews(1),
    all { s.now < MAX_TIME, actOnDiagnosis(1) },
    baseRepaired(CHECKS),
    publishEnd(1),
    all { s.otherStepsWhilePublishing == 0, tick },
    advance,
    restart,
    harnessUp,
    setReachable,
  }

  action disturb = any {
    { nondet sha = Set(0, 1).oneOf()
      nondet conclusion = Set("success", "failure").oneOf()
      placeRun(sha, 0, WORKFLOW, conclusion, CHECKS, "", "") },
    { nondet o = Set("none", "done", "needs_input").oneOf()
      outcome(1, o) },
    all { s.now < MAX_TIME, failKind(1, "agentRun", "a") },
    newHead(1),
    publishStart(1),
    crash,
    harnessDown,
    setUnreachable,
    handoff(1),
    release(1),
    personRetry(WRITER, 1),
  }

  action liveStep = any {
    all { free, left' = left },
    all { left > 0, disturb, left' = left - 1 },
  }
}

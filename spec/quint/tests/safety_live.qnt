// Liveness of SW on small bounds, checked with
// `quint verify --backend tlc --temporal`. The first attempt may start at
// once. The step leaves out access, comments, and prompts, which SW-L1 does
// not need. `disturb` limits what would repeat without an end.
module safety_live {
  import safety(
    TASKS = Set(1),
    USERS = Set("writer"),
    WRITER = "writer",
    TRIAGE = "triage",
    STRANGER = "stranger",
    MAX_ATTEMPT = 1,
    ACCESS_TTL = 1,
    MAX_TIME = 0,
    MAX_SHA = 3,
    STRANGER_DIRECTS = false,
    PROMPT_LIVE_TEXT = false,
    STRANGER_EDIT_BLOCKS = false,
    DROP_UNPUSHED = false,
    REMOVE_LIVE_WORKTREE = false,
    DELETE_UNMERGED = false,
    UNKNOWN_AS_CLEAN = false,
    READY_UNFINISHED = false,
    OUTCOME_MARKS_READY = false,
    EARLIER_PR_COMPLETES = false,
    REOPEN_WITHOUT_START = false,
    SECOND_PR = false,
    SESSION_AFTER_CLOSE = false,
  ).* from "../safety"

  var left: int

  action liveInit = all {
    s' = initState.with("started", Map(1 -> true)).with("startAt", Map(1 -> 0)),
    left' = 3,
  }

  action free = any {
    claimAttempt(1),
    agentCommit(1),
    gitStatusFails(1),
    { nondet outcome = Set(Done, NoOutcome).oneOf()
      runEnds(1, outcome) },
    finishStop(1),
    finishCommit(1),
    finishPush(1),
    finishRemove(1),
    finishDelete(1),
    finishKeepBranch(1),
    moveAside(1),
    crash,
    restart,
    githubDown,
    githubUpAgain,
  }

  action disturb = any {
    closeIssue("writer", 1),
    reopen("writer", 1),
    publishUnfinished(1),
    markReady(1),
    mergePr(1),
    squashMerge(1),
    commitAfterMerge(1),
    restartSession(1),
  }

  action liveStep = any {
    all { free, left' = left },
    all { left > 0, disturb, left' = left - 1 },
  }
}

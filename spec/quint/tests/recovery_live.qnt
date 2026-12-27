// Liveness of BR on small bounds, checked with
// `quint verify --backend tlc --temporal`. The step leaves out what only
// writes history, `disturb` limits what would repeat without an end, and at
// most two recovery sessions start.
module recovery_live {
  import recovery(
    TASKS = Set(1, 2),
    CAUSES = Set(1, 2),
    LIMIT = 1,
    MACHINE_LIMIT = 1,
    MAX_TIME = 0,
    RECOVERY_ON = true,
    RETRY_WITHOUT_EVIDENCE = false,
    RETRY_LOOPS = false,
    SKILL_ANSWERS_QUESTION = false,
    FORBIDDEN_REPAIR = false,
    RECOVER_OTHER_WAITS = false,
    TWO_SESSIONS_PER_CAUSE = false,
  ).* from "../recovery"

  var left: int

  action liveInit = all { init, left' = 4 }

  action free = any {
    { nondet t = TASKS.oneOf()
      any { start(t), commentRetry(t) } },
    { nondet c = CAUSES.oneOf()
      any {
        all { s.sessionStarts.length() < 2, trigger(c) },
        { nondet result = Set("gone", "instance", "question", "cannot").oneOf()
          diagnose(c, result) },
        repairInstance(c),
        retryCovered(c),
        endRecovery(c),
        sessionEnds(c),
      } },
    crash,
    restart,
    harnessUp,
  }

  action disturb = {
    nondet t = TASKS.oneOf()
    nondet c = CAUSES.oneOf()
    any {
      appearCause(c, "instance", "a"),
      goneCause(c),
      enterBlocked(t, c),
      enterNeedsInput(t, c, false),
      failKind(t, c),
      personRetry(t),
      harnessDown,
    }
  }

  action liveStep = any {
    all { free, left' = left },
    all { left > 0, disturb, left' = left - 1 },
  }
}

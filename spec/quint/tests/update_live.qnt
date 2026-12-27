// Liveness of DU on small bounds, checked with
// `quint verify --backend tlc --temporal`. The step leaves out sessions and
// most writes, which no property here needs. `disturb` limits what would
// repeat without an end.
module update_live {
  import update(
    SERVICES = Set("dispatch", "collector"),
    DISPATCH = "dispatch",
    COLLECTOR = "collector",
    TASKS = Set(1, 2),
    SESSION = "x",
    OLD = 1,
    NEW = 2,
    DELAY = 1,
    VERIFY_LIMIT = 2,
    START_LIMIT = 2,
    MAX_TIME = 2,
    LOCAL_FORMAT = 1,
    TWO_MUTATING_VERSIONS = false,
    WRITE_DURING_BARRIER = false,
    TXN_ENDS_SESSION = false,
    CONSUME_TWICE = false,
    ROLLBACK_RESTORES_WORK = false,
    REINSTALL_SKIPPED = false,
    INSTALL_WITHDRAWN = false,
    ENABLE_ON_SWITCH = false,
    RETRY_BEFORE_ENDED = false,
    SWITCH_RESETS_TASK = false,
    WRITE_BLOCKED_SCOPE = false,
    CLAIM_NEWER_FORMAT = false,
    DOWNGRADE_DROPS_PROGRESS = false,
    RECOVERY_REPUBLISHES = false,
  ).* from "../update"


  var left: int

  action liveInit = all { init, left' = 3 }

  action free = any {
    updateForward,
    crash,
    recover,
    githubDown,
    githubUpAgain,
    advance,
  }

  action disturb = any {
    { nondet n = SERVICES.oneOf()
      any { failStart(n), localVerifyFail(n), pauseService(n) } },
    ingress(1),
    withdraw(NEW),
    manualDowngrade(OLD),
    { nondet on = Set(true, false).oneOf()
      autoupdate(on) },
    { nondet v = Set(0, OLD).oneOf()
      pinTo(v) },
  }

  action liveStep = any {
    all { free, left' = left },
    all { left > 0, disturb, left' = left - 1 },
  }
}

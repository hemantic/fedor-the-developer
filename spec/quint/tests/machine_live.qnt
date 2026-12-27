// Liveness of ML on small bounds, checked with
// `quint verify --backend tlc --temporal`. The step leaves out the GitHub
// budget, chats, and tickets, which no property here needs. `disturb` limits
// what would repeat without an end.
module machine_live {
  import machine(
    INSTANCES = Set("a", "b", "c"),
    TASKS = Set(1),
    ACCOUNTS = Set("acct"),
    ACCOUNT = "acct",
    APIS = Set("rest"),
    KINDS = Set("work"),
    MACHINE_LIMIT = 1,
    INSTANCE_LIMIT = 1,
    BUDGET_MAX = 1,
    RESERVE = 0,
    RESET_AFTER = 1,
    MAX_TIME = 0,
    MAX_LAUNCH = 1,
    MAX_SESSION = 3,
    GRANT_OVER_LIMIT = false,
    IGNORE_INSTANCE_LIMIT = false,
    FREE_ON_CRASH = false,
    NEWEST_WAITER_FIRST = false,
    START_WHILE_DAMAGED = false,
    CLAIM_BELOW_RESERVE = false,
    IGNORE_SHARED_EXHAUSTION = false,
    CHAT_TAKES_PLACE = false,
    KIND_WITHOUT_PLACE = false,
  ).* from "../machine"

  var left: int

  action liveInit = all { init, left' = 2 }

  action free = {
    nondet i = INSTANCES.oneOf()
    nondet sid = 1.to(MAX_SESSION).oneOf()
    any {
      // Every place that is asked for can still become a session.
      all { s.nextPlace + s.waiting.size() <= MAX_SESSION, requestPlace(i, "work", 1, true) },
      startSession(i, 1),
      endSession(sid),
      loseOutcome(sid),
      checkOutcome(sid),
      freePlace(sid),
      takeTurn(i),
      expireWait(i),
      serviceRestart(i),
      wake(i),
      rebuild,
      finishRebuild,
      harnessUpAgain,
    }
  }

  action disturb = {
    nondet i = INSTANCES.oneOf()
    any { serviceCrash(i), goSilent(i), damageFile, harnessDown }
  }

  action liveStep = any {
    all { free, left' = left },
    all { left > 0, disturb, left' = left - 1 },
  }
}

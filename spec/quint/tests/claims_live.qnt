// Liveness of OC on small bounds, checked with
// `quint verify --backend tlc --temporal`. The step leaves out what only
// writes history, and landing: its reservation is one more conditional write.
// `disturb` limits what would repeat without an end.
module claims_live {
  import claims(
    INSTANCES = Set("a", "b"),
    GENERAL = "a",
    TAKES = Map("a" -> Set(), "b" -> Set("ui")),
    TASKS = Set(1),
    LABEL = Map(1 -> "ui"),
    USERS = Set("w"),
    ACCESS = Map("w" -> "Write"),
    LIMIT = 1,
    DAY = 1,
    MAX_TIME = 2,
    MAX_OPS = 1,
    MAX_POLICY = 1,
    SETTLE_BY_OBSERVATION = false,
    NOTICE_WITHOUT_CAS = false,
    LAND_WITHOUT_FULL_RESERVE = false,
    LAND_WITHOUT_ROLE = false,
    COLLECT_WITHOUT_ROLE = false,
    ADOPT_WRONG_OWNER = false,
    PROVISION_BEFORE_COMMIT = false,
    RELEASE_TO_ABSENT = false,
    COMMIT_SKIPS_GEN = false,
    REGISTER_WITHOUT_OWNER = false,
    SILENCE_STEALS = false,
    COMMIT_DROPS_UNPUSHED = false,
    COMMIT_RESELECTS_POLICY = false,
    PROVISION_CHAT_HELD = false,
    CLAIM_UNFIT = false,
    RECLAIM_SAME_ATTEMPT = false,
  ).* from "../claims"

  var left: int

  action liveInit = all { init, left' = 3 }

  // OC-L1 and OC-L3: claims, silence, and transfers without registered writes.
  action claimFree = {
    nondet i = INSTANCES.oneOf()
    any {
      claim(i, 1),
      announce(i, 1),
      adopt(i, 1),
      checkpoint(1),
      checkpointSilent(i, 1),
      commit(1),
      staleReturn(i, 1),
      heartbeat(i),
      markSilent(i, 1),
      advance,
      crash(i),
      restart(i),
    }
  }

  // OC-L2: a claimed task with registered writes and handovers.
  action writeFree = {
    nondet i = INSTANCES.oneOf()
    any {
      claim(i, 1),
      { nondet conditional = Set(true, false).oneOf()
        register(i, 1, conditional) },
      apply(0),
      answer(0),
      settle(i, 0),
      checkpoint(1),
      checkpointSilent(i, 1),
      commit(1),
      staleReturn(i, 1),
      adopt(i, 1),
      heartbeat(i),
      advance,
      crash(i),
      restart(i),
    }
  }

  action transfer = {
    nondet i = INSTANCES.oneOf()
    any { requestTransfer("w", 1, i, left), abort(1) }
  }

  action releaseClaim = {
    nondet i = INSTANCES.oneOf()
    release(i, 1)
  }

  action claimStep = any {
    all { claimFree, left' = left },
    all { left > 0, any { startSignal(1), releaseClaim, transfer }, left' = left - 1 },
  }

  action writeStep = any {
    all { writeFree, left' = left },
    all { left > 0, transfer, left' = left - 1 },
  }
}

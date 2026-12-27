// Machine level: docs/plans/20261223-machine-level.md, section Model.
// Shared terms, failure model, and fairness: docs/plans/20261224-formal-model.md.
//
// Each action is `all { canX(s, ...), s' = ... }`, so tests can check that an
// action is refused with `expect(not(canX(s, ...)))` and go on.
//
// Self-contained. Ports are not modeled: ML-I8 and ML-S5 were removed.
// Liveness ML-L1 and ML-L2 is named here; checking it needs fairness and
// `quint verify --temporal`.
//
// Tests instantiate `machine`. `quint run` uses `machineMain` below, which
// binds the plan bounds with every broken flag off.
module machine {
  const INSTANCES: Set[str]
  const TASKS: Set[int]
  const ACCOUNTS: Set[str]
  const ACCOUNT: str
  const APIS: Set[str]
  const KINDS: Set[str]
  const MACHINE_LIMIT: int
  const INSTANCE_LIMIT: int
  const BUDGET_MAX: int
  const RESERVE: int
  const RESET_AFTER: int
  const MAX_TIME: int
  const MAX_LAUNCH: int
  const MAX_SESSION: int
  // Broken variants that the tests expect to violate an invariant.
  const GRANT_OVER_LIMIT: bool
  const IGNORE_INSTANCE_LIMIT: bool
  const FREE_ON_CRASH: bool
  const NEWEST_WAITER_FIRST: bool
  const START_WHILE_DAMAGED: bool
  const CLAIM_BELOW_RESERVE: bool
  const IGNORE_SHARED_EXHAUSTION: bool
  const CHAT_TAKES_PLACE: bool
  const KIND_WITHOUT_PLACE: bool

  type Place = {
    id: int,
    inst: str,
    launch: int,
    kind: str,
    status: str,
    pid: int,
    start: int,
    session: int,
  }

  type WaitRec = {
    inst: str,
    lastGot: int,
    since: int,
    launch: int,
    kind: str,
    started: bool,
  }

  type SessionRec = {
    id: int,
    inst: str,
    kind: str,
    launch: int,
    state: str,
    chat: bool,
  }

  type BudgetRec = { remaining: int, reset: int }

  type GrantEvent = { countBefore: int, limit: int, inst: str }

  type FreeEvent = { session: int, confirmedEnded: bool, byCrashOrRestart: bool }

  type HandOff = { to: str, oldest: str, waiting: Set[str] }

  type FileEvent = { damaged: bool, started: bool, stopped: bool }

  type ClaimEvent = { inst: str, task: int, remaining: int }

  type GhEvent = { inst: str, api: str, exhausted: bool, now: int, reset: int }

  type KindStart = { kind: str, chat: bool, hasPlace: bool }

  type State = {
    now: int,
    limit: int,
    places: Set[Place],
    waiting: Set[WaitRec],
    fileState: str,
    service: str -> bool,
    silent: str -> bool,
    sessions: Set[SessionRec],
    budget: str -> (str -> BudgetRec),
    ghRemaining: str -> (str -> int),
    exhaustedUntil: str -> (str -> int),
    lastGot: str -> int,
    savedRuns: str -> Set[int],
    claimed: Set[int],
    claimedBy: int -> str,
    started: Set[int],
    ready: Set[int],
    githubUp: bool,
    harnessUp: bool,
    nextPlace: int,
    nextSession: int,
    nextPid: int,
    ranSession: str -> bool,
    // History, for the invariants only.
    grants: List[GrantEvent],
    frees: List[FreeEvent],
    handoffs: List[HandOff],
    fileEvents: List[FileEvent],
    claims: List[ClaimEvent],
    ghLog: List[GhEvent],
    kindStarts: List[KindStart],
    crashFrees: int,
  }

  var s: State

  // ---- Helpers ----

  pure val emptyPlace: Place = {
    id: 0,
    inst: "",
    launch: 0,
    kind: "",
    status: "",
    pid: 0,
    start: 0,
    session: 0,
  }

  pure val emptyWait: WaitRec = {
    inst: "",
    lastGot: 0,
    since: 0,
    launch: 0,
    kind: "",
    started: false,
  }

  pure val emptySession: SessionRec = {
    id: 0,
    inst: "",
    kind: "",
    launch: 0,
    state: "",
    chat: false,
  }

  pure def fileOk(st: State): bool = st.fileState == "ok"

  pure def fileBlocked(st: State): bool =
    st.fileState == "damaged" or st.fileState == "rebuilding"

  pure def isUp(st: State, i: str): bool =
    st.service.keys().contains(i) and st.service.get(i)

  pure def isSilent(st: State, i: str): bool =
    st.silent.keys().contains(i) and st.silent.get(i)

  pure def countedKind(kind: str): bool = KINDS.contains(kind)

  pure def placesOf(st: State, i: str): Set[Place] =
    st.places.filter(p => p.inst == i)

  pure def placeCount(st: State): int = st.places.size()

  pure def instancePlaces(st: State, i: str): int = placesOf(st, i).size()

  pure def lastGotOf(st: State, i: str): int =
    if (st.lastGot.keys().contains(i)) st.lastGot.get(i) else -1

  pure def remainingOf(st: State, a: str, api: str): int =
    if (st.ghRemaining.keys().contains(a) and st.ghRemaining.get(a).keys().contains(api))
      st.ghRemaining.get(a).get(api)
    else 0

  pure def knownOf(st: State, a: str, api: str): int =
    if (st.budget.keys().contains(a) and st.budget.get(a).keys().contains(api))
      st.budget.get(a).get(api).remaining
    else 0

  pure def resetOf(st: State, a: str, api: str): int =
    if (st.budget.keys().contains(a) and st.budget.get(a).keys().contains(api))
      st.budget.get(a).get(api).reset
    else 0

  pure def exhaustedUntilOf(st: State, a: str, api: str): int =
    if (st.exhaustedUntil.keys().contains(a) and st.exhaustedUntil.get(a).keys().contains(api))
      st.exhaustedUntil.get(a).get(api)
    else -1

  pure def isExhausted(st: State, a: str, api: str): bool =
    exhaustedUntilOf(st, a, api) >= 0 and st.now < exhaustedUntilOf(st, a, api)

  pure def belowReserve(st: State): bool =
    APIS.exists(api => knownOf(st, ACCOUNT, api) < RESERVE)

  pure def sessionById(st: State, sid: int): SessionRec =
    st.sessions.filter(x => x.id == sid).fold(emptySession, (acc, x) => x)

  pure def hasSession(st: State, sid: int): bool =
    st.sessions.exists(x => x.id == sid)

  pure def placeBySession(st: State, sid: int): Place =
    st.places.filter(p => p.session == sid).fold(emptyPlace, (acc, p) => p)

  pure def placeByLaunch(st: State, i: str, launch: int): Place =
    st.places.filter(p => p.inst == i and p.launch == launch).fold(emptyPlace, (acc, p) => p)

  pure def hasLaunch(st: State, i: str, launch: int): bool =
    st.places.exists(p => p.inst == i and p.launch == launch)

  pure def waitingOf(st: State, i: str): WaitRec =
    st.waiting.filter(w => w.inst == i).fold(emptyWait, (acc, w) => w)

  pure def isWaiting(st: State, i: str): bool =
    st.waiting.exists(w => w.inst == i)

  pure def instRank(i: str): int =
    if (i == "a") 1 else if (i == "b") 2 else if (i == "c") 3 else 4

  pure def olderWait(a: WaitRec, b: WaitRec): bool =
    a.lastGot < b.lastGot or (a.lastGot == b.lastGot and (
      a.since < b.since or (a.since == b.since and instRank(a.inst) < instRank(b.inst))
    ))

  pure def newerWait(a: WaitRec, b: WaitRec): bool =
    a.lastGot > b.lastGot or (a.lastGot == b.lastGot and (
      a.since > b.since or (a.since == b.since and instRank(a.inst) > instRank(b.inst))
    ))

  pure def chosenWaiter(st: State): WaitRec =
    if (NEWEST_WAITER_FIRST)
      st.waiting.fold(emptyWait, (acc, w) =>
        if (acc.inst == "" or newerWait(w, acc)) w else acc)
    else
      st.waiting.fold(emptyWait, (acc, w) =>
        if (acc.inst == "" or olderWait(w, acc)) w else acc)

  pure def oldestWaiter(st: State): WaitRec =
    st.waiting.fold(emptyWait, (acc, w) =>
      if (acc.inst == "" or olderWait(w, acc)) w else acc)

  pure def savedOf(st: State, i: str): Set[int] =
    if (st.savedRuns.keys().contains(i)) st.savedRuns.get(i) else Set()

  pure def instanceMayAct(st: State, i: str): bool = and {
    INSTANCES.contains(i),
    isUp(st, i),
    not(isSilent(st, i)),
  }

  // A started task of `i` that still has no place and no live session.
  pure def startedNeedsPlace(st: State, i: str): bool =
    st.started.exists(t => and {
      st.claimedBy.get(t) == i,
      not(st.places.exists(p => p.inst == i and p.launch == t)),
      not(st.sessions.exists(x =>
        x.inst == i and not(x.chat) and x.launch == t and x.state != "ended"
      )),
    })

  pure def underInstanceLimit(st: State, i: str): bool =
    IGNORE_INSTANCE_LIMIT or instancePlaces(st, i) < INSTANCE_LIMIT

  pure def roomOnMachine(st: State): bool =
    GRANT_OVER_LIMIT or placeCount(st) < st.limit

  pure def setBudget(st: State, a: str, api: str, rec: BudgetRec): State =
    st.with("budget", st.budget.set(a, st.budget.get(a).set(api, rec)))

  pure def setRemaining(st: State, a: str, api: str, n: int): State =
    st.with("ghRemaining", st.ghRemaining.set(a, st.ghRemaining.get(a).set(api, n)))

  pure def setExhausted(st: State, a: str, api: str, t: int): State =
    st.with("exhaustedUntil", st.exhaustedUntil.set(a, st.exhaustedUntil.get(a).set(api, t)))

  pure def withoutPlace(st: State, p: Place): State =
    st.with("places", st.places.exclude(Set(p)))

  pure def withoutWaiter(st: State, i: str): State =
    st.with("waiting", st.waiting.filter(w => w.inst != i))

  pure def replaceSession(st: State, rec: SessionRec): State =
    st.with("sessions", st.sessions.filter(x => x.id != rec.id).union(Set(rec)))

  pure def minKnown(st: State): int =
    APIS.fold(BUDGET_MAX, (acc, api) =>
      if (knownOf(st, ACCOUNT, api) < acc) knownOf(st, ACCOUNT, api) else acc)

  pure def grantPlace(st: State, i: str, kind: str, launch: int): State = {
    val p = {
      id: st.nextPlace,
      inst: i,
      launch: launch,
      kind: kind,
      status: "reserved",
      pid: 0,
      start: 0,
      session: 0,
    }
    st.with("places", st.places.union(Set(p)))
      .with("nextPlace", st.nextPlace + 1)
      .with("lastGot", st.lastGot.set(i, st.now))
      .with("grants", st.grants.append({
        countBefore: placeCount(st),
        limit: st.limit,
        inst: i,
      }))
  }

  // The waiting instance takes the place itself, so one that is down or silent
  // gets nothing. Its wish expires.
  pure def handToWaiter(st: State): State = {
    val w = chosenWaiter(st)
    if (w.inst == "" or not(instanceMayAct(st, w.inst)) or not(roomOnMachine(st)) or not(underInstanceLimit(st, w.inst)))
      st
    else
      grantPlace(withoutWaiter(st, w.inst), w.inst, w.kind, w.launch)
        .with("handoffs", st.handoffs.append({
          to: w.inst,
          oldest: oldestWaiter(st).inst,
          waiting: st.waiting.map(x => x.inst),
        }))
  }

  pure def logFree(st: State, sid: int, confirmed: bool, crash: bool): State =
    st.with("frees", st.frees.append({
      session: sid,
      confirmedEnded: confirmed,
      byCrashOrRestart: crash,
    }))

  pure def restoreIfDue(st: State): State =
    APIS.fold(st, (acc, api) => {
      val until = exhaustedUntilOf(acc, ACCOUNT, api)
      if (until >= 0 and acc.now >= until)
        setExhausted(
          setRemaining(
            setBudget(acc, ACCOUNT, api, { remaining: BUDGET_MAX, reset: acc.now + RESET_AFTER }),
            ACCOUNT,
            api,
            BUDGET_MAX,
          ),
          ACCOUNT,
          api,
          -1,
        )
      else acc
    })

  // ---- Initial state ----

  action init = s' = {
    now: 0,
    limit: MACHINE_LIMIT,
    places: Set(),
    waiting: Set(),
    fileState: "ok",
    service: INSTANCES.mapBy(_ => true),
    silent: INSTANCES.mapBy(_ => false),
    sessions: Set(),
    budget: ACCOUNTS.mapBy(_ => APIS.mapBy(_ => { remaining: BUDGET_MAX, reset: RESET_AFTER })),
    ghRemaining: ACCOUNTS.mapBy(_ => APIS.mapBy(_ => BUDGET_MAX)),
    exhaustedUntil: ACCOUNTS.mapBy(_ => APIS.mapBy(_ => -1)),
    lastGot: INSTANCES.mapBy(_ => -1),
    savedRuns: INSTANCES.mapBy(_ => Set()),
    claimed: Set(),
    claimedBy: TASKS.mapBy(_ => ""),
    started: Set(),
    ready: TASKS,
    githubUp: true,
    harnessUp: true,
    nextPlace: 1,
    nextSession: 1,
    nextPid: 100,
    ranSession: INSTANCES.mapBy(_ => false),
    grants: List(),
    frees: List(),
    handoffs: List(),
    fileEvents: List(),
    claims: List(),
    ghLog: List(),
    kindStarts: List(),
    crashFrees: 0,
  }

  // ---- Places and sessions ----

  // AS3: the machine file lock and the whole-file replace are one step.
  pure def canRequestPlace(st: State, i: str, kind: str, launch: int, started: bool): bool = and {
    instanceMayAct(st, i),
    fileOk(st),
    countedKind(kind),
    launch >= 1,
    launch <= MAX_LAUNCH,
    not(hasLaunch(st, i, launch)),
    not(isWaiting(st, i)),
    underInstanceLimit(st, i),
    // Within an instance, started tasks come before new tickets.
    started or not(startedNeedsPlace(st, i)),
  }

  action requestPlace(i: str, kind: str, launch: int, started: bool): bool = {
    val canTake = and {
      roomOnMachine(s),
      underInstanceLimit(s, i),
      s.waiting.size() == 0 or chosenWaiter(s).inst == i,
    }
    val afterReq = if (canTake)
      grantPlace(s, i, kind, launch)
    else
      s.with("waiting", s.waiting.union(Set({
        inst: i,
        lastGot: lastGotOf(s, i),
        since: s.now,
        launch: launch,
        kind: kind,
        started: started,
      })))
    all {
      canRequestPlace(s, i, kind, launch, started),
      s' = afterReq,
    }
  }

  // Join `waiting` without taking a place. Used when a broken grant would
  // otherwise skip the queue.
  pure def canWaitForPlace(st: State, i: str, kind: str, launch: int, started: bool): bool = and {
    instanceMayAct(st, i),
    fileOk(st),
    countedKind(kind),
    launch >= 1,
    launch <= MAX_LAUNCH,
    not(hasLaunch(st, i, launch)),
    not(isWaiting(st, i)),
  }

  action waitForPlace(i: str, kind: str, launch: int, started: bool): bool = all {
    canWaitForPlace(s, i, kind, launch, started),
    s' = s.with("waiting", s.waiting.union(Set({
      inst: i,
      lastGot: lastGotOf(s, i),
      since: s.now,
      launch: launch,
      kind: kind,
      started: started,
    }))),
  }

  // A waiting instance takes a free place when its turn has come.
  pure def canTakeTurn(st: State, i: str): bool = and {
    instanceMayAct(st, i),
    fileOk(st),
    isWaiting(st, i),
    chosenWaiter(st).inst == i,
    roomOnMachine(st),
    underInstanceLimit(st, i),
  }

  action takeTurn(i: str): bool = all {
    canTakeTurn(s, i),
    s' = handToWaiter(s),
  }

  // A wish that its instance does not repeat expires, so an instance that is
  // down or silent holds up nobody.
  pure def canExpireWait(st: State, i: str): bool = and {
    fileOk(st),
    isWaiting(st, i),
    not(instanceMayAct(st, i)),
  }

  action expireWait(i: str): bool = all {
    canExpireWait(s, i),
    s' = withoutWaiter(s, i),
  }

  pure def canStartSession(st: State, i: str, launch: int): bool = {
    val p = placeByLaunch(st, i, launch)
    and {
      instanceMayAct(st, i),
      START_WHILE_DAMAGED or fileOk(st),
      st.harnessUp,
      hasLaunch(st, i, launch),
      p.status == "reserved",
      st.nextSession <= MAX_SESSION,
    }
  }

  action startSession(i: str, launch: int): bool = {
    val p = placeByLaunch(s, i, launch)
    val sid = s.nextSession
    val startedPlace = p
      .with("status", "session")
      .with("pid", s.nextPid)
      .with("start", s.now)
      .with("session", sid)
    val rec = {
      id: sid,
      inst: i,
      kind: p.kind,
      launch: launch,
      state: "live",
      chat: false,
    }
    all {
      canStartSession(s, i, launch),
      s' = s
        .with("places", s.places.exclude(Set(p)).union(Set(startedPlace)))
        .with("sessions", s.sessions.union(Set(rec)))
        .with("savedRuns", s.savedRuns.set(i, savedOf(s, i).union(Set(launch))))
        .with("nextSession", s.nextSession + 1)
        .with("nextPid", s.nextPid + 1)
        .with("ranSession", s.ranSession.set(i, true))
        .with("fileEvents", s.fileEvents.append({
          damaged: fileBlocked(s),
          started: true,
          stopped: false,
        }))
        .with("kindStarts", s.kindStarts.append({
          kind: p.kind,
          chat: false,
          hasPlace: true,
        })),
    }
  }

  // A counted kind that starts with no place. Only the broken variant allows it.
  pure def canStartWithoutPlace(st: State, i: str, kind: str, launch: int): bool = and {
    KIND_WITHOUT_PLACE,
    instanceMayAct(st, i),
    fileOk(st),
    st.harnessUp,
    countedKind(kind),
    st.nextSession <= MAX_SESSION,
    launch >= 1,
  }

  action startWithoutPlace(i: str, kind: str, launch: int): bool = {
    val rec = {
      id: s.nextSession,
      inst: i,
      kind: kind,
      launch: launch,
      state: "live",
      chat: false,
    }
    all {
      canStartWithoutPlace(s, i, kind, launch),
      s' = s
        .with("sessions", s.sessions.union(Set(rec)))
        .with("nextSession", s.nextSession + 1)
        .with("ranSession", s.ranSession.set(i, true))
        .with("kindStarts", s.kindStarts.append({
          kind: kind,
          chat: false,
          hasPlace: false,
        })),
    }
  }

  pure def canEndSession(st: State, sid: int): bool = {
    val rec = sessionById(st, sid)
    hasSession(st, sid) and rec.state == "live"
  }

  action endSession(sid: int): bool = {
    val rec = sessionById(s, sid)
    all {
      canEndSession(s, sid),
      s' = replaceSession(s, rec.with("state", "ended")),
    }
  }

  // FM5: the session ends with no outcome the dispatcher can read yet.
  pure def canLoseOutcome(st: State, sid: int): bool = {
    val rec = sessionById(st, sid)
    hasSession(st, sid) and rec.state == "live" and not(rec.chat)
  }

  action loseOutcome(sid: int): bool = {
    val rec = sessionById(s, sid)
    val p = placeBySession(s, sid)
    all {
      canLoseOutcome(s, sid),
      s' = replaceSession(s, rec.with("state", "unknown"))
        .with("places", if (p.id == 0) s.places else s.places.exclude(Set(p)).union(Set(p.with("status", "unknown")))),
    }
  }

  pure def canCheckOutcome(st: State, sid: int): bool = {
    val rec = sessionById(st, sid)
    hasSession(st, sid) and rec.state == "unknown"
  }

  action checkOutcome(sid: int): bool = {
    val rec = sessionById(s, sid)
    all {
      canCheckOutcome(s, sid),
      s' = replaceSession(s, rec.with("state", "ended")),
    }
  }

  pure def canStopSession(st: State, sid: int): bool = {
    val rec = sessionById(st, sid)
    and {
      hasSession(st, sid),
      rec.state == "live",
      instanceMayAct(st, rec.inst),
      START_WHILE_DAMAGED or fileOk(st),
    }
  }

  action stopSession(sid: int): bool = {
    val rec = sessionById(s, sid)
    all {
      canStopSession(s, sid),
      s' = replaceSession(s, rec.with("state", "ended"))
        .with("fileEvents", s.fileEvents.append({
          damaged: fileBlocked(s),
          started: false,
          stopped: true,
        })),
    }
  }

  pure def canFreePlace(st: State, sid: int): bool = {
    val rec = sessionById(st, sid)
    val p = placeBySession(st, sid)
    and {
      fileOk(st),
      hasSession(st, sid),
      rec.state == "ended",
      p.id != 0,
    }
  }

  action freePlace(sid: int): bool = {
    val p = placeBySession(s, sid)
    val freed = logFree(withoutPlace(s, p), sid, true, false)
    all {
      canFreePlace(s, sid),
      s' = handToWaiter(freed),
    }
  }

  // Chat sessions take no place. The broken variant puts them in `places`.
  pure def canStartChat(st: State, i: str): bool = and {
    instanceMayAct(st, i),
    fileOk(st),
    st.nextSession <= MAX_SESSION,
    not(CHAT_TAKES_PLACE) or roomOnMachine(st),
  }

  action startChat(i: str): bool = {
    val sid = s.nextSession
    val rec = {
      id: sid,
      inst: i,
      kind: "chat",
      launch: 0,
      state: "live",
      chat: true,
    }
    val withChat = s
      .with("sessions", s.sessions.union(Set(rec)))
      .with("nextSession", s.nextSession + 1)
      .with("kindStarts", s.kindStarts.append({
        kind: "chat",
        chat: true,
        hasPlace: CHAT_TAKES_PLACE,
      }))
    val chatPlace = {
      id: s.nextPlace,
      inst: i,
      launch: 0,
      kind: "chat",
      status: "session",
      pid: s.nextPid,
      start: s.now,
      session: sid,
    }
    val afterChat = if (CHAT_TAKES_PLACE)
      withChat
        .with("places", withChat.places.union(Set(chatPlace)))
        .with("nextPlace", s.nextPlace + 1)
        .with("grants", withChat.grants.append({
          countBefore: placeCount(s),
          limit: s.limit,
          inst: i,
        }))
    else withChat
    all {
      canStartChat(s, i),
      s' = afterChat,
    }
  }

  pure def canEndChat(st: State, sid: int): bool = {
    val rec = sessionById(st, sid)
    hasSession(st, sid) and rec.chat and rec.state == "live"
  }

  action endChat(sid: int): bool = {
    val rec = sessionById(s, sid)
    val p = placeBySession(s, sid)
    val ended = replaceSession(s, rec.with("state", "ended"))
    all {
      canEndChat(s, sid),
      s' = if (p.id == 0) ended else withoutPlace(ended, p),
    }
  }

  // ---- Service crash and restart (FM1) ----

  pure def canServiceCrash(st: State, i: str): bool =
    INSTANCES.contains(i) and isUp(st, i)

  action serviceCrash(i: str): bool = {
    val held = placesOf(s, i)
    val crashed = s.with("service", s.service.set(i, false))
    val after = if (FREE_ON_CRASH)
      held.fold(crashed, (acc, p) =>
        logFree(withoutPlace(acc, p), p.session, false, true)
          .with("crashFrees", acc.crashFrees + 1))
    else crashed
    all {
      canServiceCrash(s, i),
      s' = after,
    }
  }

  pure def canServiceRestart(st: State, i: str): bool =
    INSTANCES.contains(i) and not(isUp(st, i))

  action serviceRestart(i: str): bool = {
    val up = s.with("service", s.service.set(i, true))
    // Reconcile reserved places against saved runs before freeing any.
    val reconciled = placesOf(up, i).fold(up, (acc, p) => {
      val saved = savedOf(acc, i).contains(p.launch)
      val rec = sessionById(acc, p.session)
      if (p.status == "reserved" and saved and hasSession(acc, p.session) and rec.state == "live")
        acc.with("places", acc.places.exclude(Set(p)).union(Set(
          p.with("status", "session").with("pid", acc.nextPid).with("start", acc.now)
        )))
      else if (p.status == "reserved" and not(saved))
        logFree(withoutPlace(acc, p), 0, true, false)
      else if (p.session != 0 and hasSession(acc, p.session) and sessionById(acc, p.session).state == "ended")
        logFree(withoutPlace(acc, p), p.session, true, false)
      else acc
    })
    val afterCrashFree = if (FREE_ON_CRASH)
      placesOf(reconciled, i).fold(reconciled, (acc, p) =>
        logFree(withoutPlace(acc, p), p.session, false, true)
          .with("crashFrees", acc.crashFrees + 1))
    else reconciled
    all {
      canServiceRestart(s, i),
      s' = if (fileOk(afterCrashFree)) handToWaiter(afterCrashFree) else afterCrashFree,
    }
  }

  // ---- File damage and rebuild ----

  pure def canDamageFile(st: State): bool = st.fileState == "ok"

  action damageFile: bool = all {
    canDamageFile(s),
    s' = s.with("fileState", "damaged"),
  }

  pure def canRebuild(st: State): bool = st.fileState == "damaged"

  action rebuild: bool = all {
    canRebuild(s),
    s' = s.with("fileState", "rebuilding"),
  }

  pure def canFinishRebuild(st: State): bool = st.fileState == "rebuilding"

  action finishRebuild: bool = {
    val live = s.sessions.filter(x =>
      not(x.chat) and (x.state == "live" or x.state == "unknown")
    )
    val rebuiltPlaces = live.map(x => {
      val old = placeBySession(s, x.id)
      if (old.id != 0) old.with("status", if (x.state == "unknown") "unknown" else "session")
      else {
        id: s.nextPlace + x.id,
        inst: x.inst,
        launch: x.launch,
        kind: x.kind,
        status: if (x.state == "unknown") "unknown" else "session",
        pid: s.nextPid + x.id,
        start: s.now,
        session: x.id,
      }
    })
    val reserved = s.places.filter(p =>
      p.status == "reserved" and savedOf(s, p.inst).contains(p.launch)
    )
    all {
      canFinishRebuild(s),
      s' = s
        .with("fileState", "ok")
        .with("places", rebuiltPlaces.union(reserved))
        .with("waiting", Set()),
    }
  }

  pure def canLowerLimit(st: State, n: int): bool = and {
    fileOk(st),
    n >= 0,
    n < st.limit,
  }

  action lowerLimit(n: int): bool = all {
    canLowerLimit(s, n),
    s' = s.with("limit", n),
  }

  // ---- GitHub budget ----

  pure def canGhRequest(st: State, i: str, api: str): bool = and {
    instanceMayAct(st, i),
    fileOk(st),
    st.githubUp,
    APIS.contains(api),
    IGNORE_SHARED_EXHAUSTION or not(isExhausted(st, ACCOUNT, api)),
    IGNORE_SHARED_EXHAUSTION or remainingOf(st, ACCOUNT, api) > 0,
  }

  action ghRequest(i: str, api: str): bool = {
    val left = remainingOf(s, ACCOUNT, api) - 1
    val reset = resetOf(s, ACCOUNT, api)
    val exhausted = isExhausted(s, ACCOUNT, api)
    all {
      canGhRequest(s, i, api),
      s' = setBudget(
        setRemaining(s, ACCOUNT, api, left),
        ACCOUNT,
        api,
        { remaining: left, reset: reset },
      ).with("ghLog", s.ghLog.append({
        inst: i,
        api: api,
        exhausted: exhausted,
        now: s.now,
        reset: exhaustedUntilOf(s, ACCOUNT, api),
      })),
    }
  }

  pure def canRateLimited(st: State, i: str, api: str): bool = and {
    instanceMayAct(st, i),
    fileOk(st),
    st.githubUp,
    APIS.contains(api),
  }

  action rateLimited(i: str, api: str): bool = {
    val reset = if (resetOf(s, ACCOUNT, api) > s.now) resetOf(s, ACCOUNT, api) else s.now + RESET_AFTER
    all {
      canRateLimited(s, i, api),
      s' = setBudget(
        setRemaining(
          setExhausted(s, ACCOUNT, api, reset),
          ACCOUNT,
          api,
          0,
        ),
        ACCOUNT,
        api,
        { remaining: 0, reset: reset },
      ),
    }
  }

  // People and agents spend the account. Last known remaining stays until a request.
  pure def canPeopleSpend(st: State, api: str): bool = and {
    st.githubUp,
    APIS.contains(api),
    remainingOf(st, ACCOUNT, api) > 0,
  }

  action peopleSpend(api: str): bool = all {
    canPeopleSpend(s, api),
    s' = setRemaining(s, ACCOUNT, api, remainingOf(s, ACCOUNT, api) - 1),
  }

  pure def canClaimTicket(st: State, i: str, t: int): bool = and {
    instanceMayAct(st, i),
    st.githubUp,
    TASKS.contains(t),
    st.ready.contains(t),
    CLAIM_BELOW_RESERVE or not(belowReserve(st)),
    APIS.forall(api => IGNORE_SHARED_EXHAUSTION or not(isExhausted(st, ACCOUNT, api))),
  }

  action claimTicket(i: str, t: int): bool = all {
    canClaimTicket(s, i, t),
    s' = s
      .with("ready", s.ready.exclude(Set(t)))
      .with("claimed", s.claimed.union(Set(t)))
      .with("claimedBy", s.claimedBy.set(t, i))
      .with("started", s.started.union(Set(t)))
      .with("claims", s.claims.append({
        inst: i,
        task: t,
        remaining: minKnown(s),
      })),
  }

  // A started task continues below the reserve: it may still take a session.
  pure def canContinueStarted(st: State, i: str, t: int): bool = and {
    instanceMayAct(st, i),
    st.started.contains(t),
    st.claimedBy.get(t) == i,
  }

  action continueStarted(i: str, t: int): bool = all {
    canContinueStarted(s, i, t),
    s' = s,
  }

  // ---- Environment ----

  action advance: bool = all {
    s.now < MAX_TIME,
    s' = restoreIfDue(s.with("now", s.now + 1)),
  }

  action githubDown: bool = all {
    s.githubUp,
    s' = s.with("githubUp", false),
  }

  action githubUpAgain: bool = all {
    not(s.githubUp),
    s' = s.with("githubUp", true),
  }

  action harnessDown: bool = all {
    s.harnessUp,
    s' = s.with("harnessUp", false),
  }

  action harnessUpAgain: bool = all {
    not(s.harnessUp),
    s' = s.with("harnessUp", true),
  }

  action goSilent(i: str): bool = all {
    INSTANCES.contains(i),
    not(isSilent(s, i)),
    s' = s.with("silent", s.silent.set(i, true)),
  }

  action wake(i: str): bool = all {
    INSTANCES.contains(i),
    isSilent(s, i),
    s' = s.with("silent", s.silent.set(i, false)),
  }

  action addTicket(t: int): bool = all {
    TASKS.contains(t),
    not(s.ready.contains(t)),
    not(s.claimed.contains(t)),
    s' = s.with("ready", s.ready.union(Set(t))),
  }

  // Step helpers pick a live launch or session from the current state, so
  // simulation can start, end, and free the sessions that exist.
  pure def reservedLaunchOf(st: State, i: str): int =
    placesOf(st, i).fold(0, (acc, p) =>
      if (acc != 0) acc else if (p.status == "reserved") p.launch else 0)

  pure def sessionIdWhere(st: State, pred: SessionRec => bool): int =
    st.sessions.fold(0, (acc, rec) =>
      if (acc != 0) acc else if (pred(rec)) rec.id else 0)

  pure def reservedPlace(st: State): Place =
    st.places.fold(emptyPlace, (acc, p) =>
      if (acc.id != 0) acc else if (p.status == "reserved") p else acc)

  action startHeld(i: str): bool =
    startSession(i, reservedLaunchOf(s, i))

  action startReserved: bool = {
    val p = reservedPlace(s)
    startSession(p.inst, p.launch)
  }

  action endLive: bool = {
    val sid = sessionIdWhere(s, rec => rec.state == "live")
    val rec = sessionById(s, sid)
    if (rec.chat) endChat(sid) else endSession(sid)
  }

  action loseLive: bool =
    loseOutcome(sessionIdWhere(s, rec => rec.state == "live" and not(rec.chat)))

  action checkUnknown: bool =
    checkOutcome(sessionIdWhere(s, rec => rec.state == "unknown"))

  action stopLive: bool =
    stopSession(sessionIdWhere(s, rec => rec.state == "live" and not(rec.chat)))

  action freeEnded: bool =
    freePlace(sessionIdWhere(s, rec => rec.state == "ended" and not(rec.chat)))

  pure def unusedLaunch(st: State, i: str): int =
    1.to(MAX_LAUNCH).fold(0, (acc, n) =>
      if (acc != 0) acc else if (hasLaunch(st, i, n)) 0 else n)

  action requestFree(i: str, kind: str, started: bool): bool =
    requestPlace(i, kind, unusedLaunch(s, i), started)

  action envStep: bool = {
    nondet i = INSTANCES.oneOf()
    nondet api = APIS.oneOf()
    nondet t = TASKS.oneOf()
    nondet n = 1.to(MACHINE_LIMIT).oneOf()
    any {
      serviceCrash(i),
      serviceRestart(i),
      damageFile,
      rebuild,
      finishRebuild,
      lowerLimit(n),
      peopleSpend(api),
      advance,
      githubDown,
      githubUpAgain,
      harnessDown,
      harnessUpAgain,
      goSilent(i),
      wake(i),
      addTicket(t),
    }
  }

  action sideStep: bool = {
    nondet i = INSTANCES.oneOf()
    nondet api = APIS.oneOf()
    nondet t = TASKS.oneOf()
    any {
      loseLive,
      checkUnknown,
      stopLive,
      startChat(i),
      claimTicket(i, t),
      continueStarted(i, t),
      ghRequest(i, api),
      rateLimited(i, api),
    }
  }

  // ---- Step ----

  action step = {
    nondet i = INSTANCES.oneOf()
    nondet kind = KINDS.oneOf()
    nondet started = Set(true, false).oneOf()
    any {
      requestFree(i, kind, started),
      startReserved,
      endLive,
      freeEnded,
      takeTurn(i),
      expireWait(i),
      sideStep,
      envStep,
    }
  }

  // ---- Invariants ----

  /// ML-I1: no new place is given while the number of places is at or
  /// above `limit`. Lowering the limit stops no session, so the count may
  /// sit above a later limit.
  val machineLimit = s.grants.indices().forall(k =>
    s.grants[k].countBefore < s.grants[k].limit
  )

  /// ML-I2: an instance never holds more places than its own limit.
  val instanceLimit = INSTANCES.forall(i => instancePlaces(s, i) <= INSTANCE_LIMIT)

  /// ML-I3: a place is freed only when its session is confirmed ended.
  /// A service crash or restart frees nothing by itself. An unknown
  /// session keeps its place until the outcome is checked.
  val placeFollowsSession = and {
    s.frees.indices().forall(k => s.frees[k].confirmedEnded and not(s.frees[k].byCrashOrRestart)),
    s.crashFrees == 0,
    s.sessions.forall(x =>
      x.chat or x.state == "ended" or s.places.exists(p => p.session == x.id)
    ),
  }

  /// ML-I4: a freed place goes to the waiting instance that got one
  /// longest ago.
  val oldestWaiterFirst = s.handoffs.indices().forall(k =>
    s.handoffs[k].waiting.size() == 0 or s.handoffs[k].to == s.handoffs[k].oldest
  )

  /// ML-I5: while the file is damaged or being rebuilt, no session starts
  /// and none is stopped.
  val damagedFileBlocksStarts = s.fileEvents.indices().forall(k =>
    not(s.fileEvents[k].damaged) or (not(s.fileEvents[k].started) and not(s.fileEvents[k].stopped))
  )

  /// ML-I6: below the reserve, no ticket is claimed; started tasks continue.
  val reserveStopsClaims = s.claims.indices().forall(k => s.claims[k].remaining >= RESERVE)

  /// ML-I7: after any instance records exhaustion for an account and API,
  /// no instance of that account sends a request on that API before reset.
  val exhaustionIsShared = s.ghLog.indices().forall(k => not(s.ghLog[k].exhausted))

  /// ML-I9: chat sessions take no place.
  val chatNotCounted = and {
    s.places.forall(p => p.kind != "chat"),
    s.kindStarts.indices().forall(k => not(s.kindStarts[k].chat) or not(s.kindStarts[k].hasPlace)),
    s.sessions.forall(x => not(x.chat) or not(s.places.exists(p => p.session == x.id))),
  }

  /// ML-I10: work, planning, review, queue repair, self-heal, and
  /// self-improvement sessions each take a place.
  val everyKindCounts = s.kindStarts.indices().forall(k =>
    s.kindStarts[k].chat or (countedKind(s.kindStarts[k].kind) and s.kindStarts[k].hasPlace)
  )

  val allInvariants = and {
    machineLimit,
    instanceLimit,
    placeFollowsSession,
    oldestWaiterFirst,
    damagedFileBlocksStarts,
    reserveStopsClaims,
    exhaustionIsShared,
    chatNotCounted,
    everyKindCounts,
  }

  // ---- Witnesses ----
  // `quint run --invariant=allInstancesServedNever` must find a counterexample.

  /// ML-W1: each of three instances runs a session.
  val allInstancesServed = INSTANCES.forall(i =>
    s.ranSession.keys().contains(i) and s.ranSession.get(i)
  )

  val allInstancesServedNever = not(allInstancesServed)

  // ---- Liveness ----
  // Checked by `tests/machine_live.qnt`. F1 includes that a killed service
  // starts again, because a place that it only reserved waits for it.

  /// F1, F3, F4 for places: sessions start, end, and free their places; a
  /// waiting instance takes its turn; a wish of a stopped instance expires.
  temporal placeFairness = and {
    fileFairness,
    harnessUpAgain.weakFair(Set(s)),
    INSTANCES.forall(i => serviceRestart(i).weakFair(Set(s))),
    INSTANCES.forall(i => wake(i).weakFair(Set(s))),
    1.to(MAX_SESSION).forall(sid => endSession(sid).weakFair(Set(s))),
    1.to(MAX_SESSION).forall(sid => checkOutcome(sid).weakFair(Set(s))),
    {
      nondet i = INSTANCES.oneOf()
      nondet launch = 1.to(MAX_LAUNCH).oneOf()
      startSession(i, launch)
    }.strongFair(Set(s)),
    { nondet sid = 1.to(MAX_SESSION).oneOf() freePlace(sid) }.strongFair(Set(s)),
    { nondet i = INSTANCES.oneOf() takeTurn(i) }.strongFair(Set(s)),
    { nondet i = INSTANCES.oneOf() expireWait(i) }.strongFair(Set(s)),
  }

  temporal fileFairness = rebuild.weakFair(Set(s)) and finishRebuild.weakFair(Set(s))

  /// ML-L1 (F1, F3, F4): an instance that waits for a place eventually gets
  /// one. The wait ends without a place only when the instance is down or
  /// silent, or when the damaged file is rebuilt and it has to ask again.
  temporal noStarvation = placeFairness.implies(INSTANCES.forall(i =>
    isWaiting(s, i) leadsTo not(isWaiting(s, i))
  ))

  /// ML-L2 (F1): a damaged file is eventually rebuilt.
  temporal fileRebuilt = fileFairness.implies(fileBlocked(s) leadsTo fileOk(s))
}

// Bounds from the plan, broken flags off. Used by `quint run`.
module machineMain {
  import machine(
    INSTANCES = Set("a", "b", "c"),
    TASKS = Set(1, 2, 3, 4),
    ACCOUNTS = Set("acct"),
    ACCOUNT = "acct",
    APIS = Set("graphql", "rest"),
    KINDS = Set("work", "planning", "review", "queueRepair", "selfHeal", "selfImprovement"),
    MACHINE_LIMIT = 2,
    INSTANCE_LIMIT = 2,
    BUDGET_MAX = 10,
    RESERVE = 2,
    RESET_AFTER = 3,
    MAX_TIME = 12,
    MAX_LAUNCH = 8,
    MAX_SESSION = 12,
    GRANT_OVER_LIMIT = false,
    IGNORE_INSTANCE_LIMIT = false,
    FREE_ON_CRASH = false,
    NEWEST_WAITER_FIRST = false,
    START_WHILE_DAMAGED = false,
    CLAIM_BELOW_RESERVE = false,
    IGNORE_SHARED_EXHAUSTION = false,
    CHAT_TAKES_PLACE = false,
    KIND_WITHOUT_PLACE = false,
  ).*
}

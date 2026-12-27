// Distribution and updates: docs/plans/20261223-distribution-and-updates.md,
// section Model. Shared terms, failure model, and fairness:
// docs/plans/20261224-formal-model.md.
//
// Each action is `all { canX(s, ...), s' = ... }`, so tests can check that an
// action is refused with `expect(not(canX(s, ...)))` and go on.
//
// Self-contained. Task fields the transaction must preserve (attempt,
// generation, phase, policy, pending handover, in-flight ops) are modeled
// here. Later composition with claims.qnt, policy.qnt, landing.qnt, and
// machine.qnt is outside this module: DU-S4 mentions ML-I3, DU-S12 mentions
// OC-I2.
//
// Liveness DU-L1 and DU-L2 is named here; checking it needs fairness and
// `quint verify --temporal`.
module update {
  const SERVICES: Set[str]
  const DISPATCH: str
  const COLLECTOR: str
  const TASKS: Set[int]
  const SESSION: str
  const OLD: int
  const NEW: int
  const DELAY: int
  const VERIFY_LIMIT: int
  const START_LIMIT: int
  const MAX_TIME: int
  const LOCAL_FORMAT: int
  // Broken variants that the tests expect to violate an invariant.
  const TWO_MUTATING_VERSIONS: bool
  const WRITE_DURING_BARRIER: bool
  const TXN_ENDS_SESSION: bool
  const CONSUME_TWICE: bool
  const ROLLBACK_RESTORES_WORK: bool
  const REINSTALL_SKIPPED: bool
  const INSTALL_WITHDRAWN: bool
  const ENABLE_ON_SWITCH: bool
  const RETRY_BEFORE_ENDED: bool
  const SWITCH_RESETS_TASK: bool
  const WRITE_BLOCKED_SCOPE: bool
  const CLAIM_NEWER_FORMAT: bool
  const DOWNGRADE_DROPS_PROGRESS: bool
  const RECOVERY_REPUBLISHES: bool

  type RunState = Running | Stopped | Paused | Disabled
  type Mode = Normal | Verify
  type TxnStep = Prepared | Barrier | Switched | Verifying | Committed | RollingBack
  type Outcome = Finished | Unfinished | Missing
  type Txn = NoTxn | TxnOpen(TxnRec)

  type Installed = {
    versions: Set[int],
    current: int,
    previous: int,
    pin: int,
    skipped: Set[int],
  }

  type Release = {
    published: bool,
    at: int,
    withdrawn: bool,
  }

  type TxnRec = {
    old: int,
    neu: int,
    expected: Set[str],
    step: TxnStep,
    ticks: int,
    manual: bool,
    back: bool,
  }

  type Service = {
    status: RunState,
    version: int,
    mode: Mode,
    failedStarts: int,
    verified: bool,
    up: bool,
  }

  type Op = {
    id: int,
    task: int,
    gen: int,
    kind: str,
    unknown: bool,
  }

  type SessionRec = {
    live: bool,
    started: int,
    handle: int,
    task: int,
    attempt: int,
    gen: int,
    phase: int,
    policy: int,
    endedKnown: bool,
    placeHeld: bool,
  }

  type ResultRec = {
    id: int,
    session: str,
    task: int,
    outcome: Outcome,
    consumes: int,
    published: bool,
    draft: bool,
  }

  type TaskRec = {
    attempt: int,
    gen: int,
    phase: int,
    policy: int,
    handover: bool,
    claimed: bool,
    merged: bool,
    worktree: int,
    branch: int,
    pr: int,
    claimGen: int,
  }

  type Mutation = {
    kind: str,
    version: int,
    task: int,
    barrier: bool,
    current: int,
  }

  type TaskSnap = {
    task: int,
    attempt: int,
    gen: int,
    phase: int,
    policy: int,
    handover: bool,
  }

  type WorkSnap = {
    task: int,
    worktree: int,
    branch: int,
    pr: int,
    claimGen: int,
    merged: bool,
  }

  type StatusSnap = {
    svc: str,
    status: RunState,
  }

  type InstallEvent = {
    version: int,
    automatic: bool,
    withdrawnInDelay: bool,
    skipped: bool,
  }

  type State = {
    now: int,
    githubUp: bool,
    auto: bool,
    recovered: bool,
    installed: Installed,
    releases: int -> Release,
    txn: Txn,
    barrier: bool,
    service: str -> Service,
    inFlight: Set[Op],
    nextOp: int,
    session: str -> SessionRec,
    results: List[ResultRec],
    nextResult: int,
    stateFormat: int -> int,
    blockedScope: Set[int],
    mutations: List[Mutation],
    tasks: int -> TaskRec,
    sharedFormat: int,
    localFormat: int,
    candidate: int,
    ingressIssues: Set[int],
    taskSnaps: List[TaskSnap],
    workSnaps: List[WorkSnap],
    statusSnaps: List[StatusSnap],
    installLog: List[InstallEvent],
    retryLog: List[bool],
    blockedWrites: List[int],
    sessionEndedByTxn: bool,
    secondWriter: bool,
    placeFreedWhileLive: bool,
    downgradeDropped: bool,
    formatWrites: int,
    claimsOnNewer: int,
    recoveryPublishCount: int -> int,
    retriedMerged: bool,
    workAfterRollback: List[WorkSnap],
    rolledBack: bool,
  }

  var s: State

  // ---- Helpers ----

  pure val emptyTxn: TxnRec = {
    old: 0,
    neu: 0,
    expected: Set(),
    step: Prepared,
    ticks: 0,
    manual: false,
    back: false,
  }

  pure val emptyRelease: Release = {
    published: false,
    at: 0,
    withdrawn: false,
  }

  pure val emptyService: Service = {
    status: Stopped,
    version: 0,
    mode: Normal,
    failedStarts: 0,
    verified: false,
    up: false,
  }

  pure val emptySession: SessionRec = {
    live: false,
    started: 0,
    handle: 0,
    task: 0,
    attempt: 0,
    gen: 0,
    phase: 0,
    policy: 0,
    endedKnown: true,
    placeHeld: false,
  }

  pure val emptyTask: TaskRec = {
    attempt: 0,
    gen: 0,
    phase: 0,
    policy: 0,
    handover: false,
    claimed: false,
    merged: false,
    worktree: 0,
    branch: 0,
    pr: 0,
    claimGen: 0,
  }

  pure def txnOpen(st: State): bool = st.txn != NoTxn

  pure def txnOf(st: State): TxnRec = match st.txn {
    | NoTxn => emptyTxn
    | TxnOpen(t) => t
  }

  pure def releaseOf(st: State, v: int): Release =
    if (st.releases.keys().contains(v)) st.releases.get(v) else emptyRelease

  pure def svcOf(st: State, n: str): Service =
    if (st.service.keys().contains(n)) st.service.get(n) else emptyService

  pure def sessOf(st: State, x: str): SessionRec =
    if (st.session.keys().contains(x)) st.session.get(x) else emptySession

  pure def taskOf(st: State, t: int): TaskRec =
    if (st.tasks.keys().contains(t)) st.tasks.get(t) else emptyTask

  pure def setSvc(st: State, n: str, rec: Service): State =
    st.with("service", st.service.set(n, rec))

  pure def setTask(st: State, t: int, rec: TaskRec): State =
    st.with("tasks", st.tasks.set(t, rec))

  pure def setSess(st: State, x: str, rec: SessionRec): State =
    st.with("session", st.session.set(x, rec))

  pure def expectedOf(st: State): Set[str] =
    SERVICES.filter(n => svcOf(st, n).status == Running)

  pure def allSettled(st: State): bool = st.inFlight.size() == 0

  pure def allVerified(st: State): bool =
    txnOf(st).expected.forall(n => svcOf(st, n).verified)

  pure def startLimitHit(st: State): bool =
    SERVICES.exists(n => svcOf(st, n).failedStarts >= START_LIMIT)

  pure def verifyLimitHit(st: State): bool = txnOf(st).ticks >= VERIFY_LIMIT

  pure def pastDelay(st: State, v: int): bool =
    st.now - releaseOf(st, v).at > DELAY

  pure def withdrawnInDelay(st: State, v: int): bool = {
    val r = releaseOf(st, v)
    r.withdrawn and (st.now - r.at <= DELAY)
  }

  pure def eligible(st: State, v: int, ignoreDelay: bool): bool = and {
    releaseOf(st, v).published,
    ignoreDelay or pastDelay(st, v),
    INSTALL_WITHDRAWN or not(releaseOf(st, v).withdrawn),
    REINSTALL_SKIPPED or not(st.installed.skipped.contains(v)),
    st.installed.pin == 0 or v <= st.installed.pin,
    v != st.installed.current,
    v == NEW,
  }

  pure def formatOk(st: State): bool =
    CLAIM_NEWER_FORMAT or st.sharedFormat <= st.localFormat

  pure def writesOpen(st: State): bool = and {
    st.recovered,
    WRITE_DURING_BARRIER or not(st.barrier),
    formatOk(st),
  }

  pure def svcMayWrite(st: State, n: str): bool = {
    val sv = svcOf(st, n)
    and {
      sv.up,
      sv.status == Running,
      sv.mode == Normal or TWO_MUTATING_VERSIONS,
      writesOpen(st),
    }
  }

  pure def mutatingVersions(st: State): Set[int] =
    SERVICES.filter(n => svcMayWrite(st, n)).map(n => svcOf(st, n).version)

  pure def liveOn(st: State, t: int): bool =
    sessOf(st, SESSION).live and sessOf(st, SESSION).task == t

  pure def snapTasks(st: State): List[TaskSnap] =
    TASKS.fold(List(), (acc, t) => {
      val r = taskOf(st, t)
      acc.append({
        task: t,
        attempt: r.attempt,
        gen: r.gen,
        phase: r.phase,
        policy: r.policy,
        handover: r.handover,
      })
    })

  pure def snapWork(st: State): List[WorkSnap] =
    TASKS.fold(List(), (acc, t) => {
      val r = taskOf(st, t)
      acc.append({
        task: t,
        worktree: r.worktree,
        branch: r.branch,
        pr: r.pr,
        claimGen: r.claimGen,
        merged: r.merged,
      })
    })

  pure def snapStatus(st: State): List[StatusSnap] =
    SERVICES.fold(List(), (acc, n) => acc.append({ svc: n, status: svcOf(st, n).status }))

  pure def recordMutation(st: State, kind: str, version: int, t: int): State =
    st.with("mutations", st.mutations.append({
      kind: kind,
      version: version,
      task: t,
      barrier: st.barrier,
      current: st.installed.current,
    }))

  pure def refreshSnaps(st: State): State =
    st
      .with("taskSnaps", if (st.taskSnaps.length() == 0) st.taskSnaps else snapTasks(st))
      .with("workSnaps", if (st.workSnaps.length() == 0) st.workSnaps else snapWork(st))
      .with("statusSnaps", if (st.statusSnaps.length() == 0) st.statusSnaps else snapStatus(st))

  pure def noteBlocked(st: State, t: int): State =
    if (st.blockedScope.contains(t)) st.with("blockedWrites", st.blockedWrites.append(t))
    else st

  pure def restartRunning(st: State, version: int, mode: Mode): State = {
    val svc1 = SERVICES.fold(st.service, (m, n) => {
      val sv = if (m.keys().contains(n)) m.get(n) else emptyService
      if (sv.status == Running or ENABLE_ON_SWITCH)
        m.set(n, {
          status: if (ENABLE_ON_SWITCH and (sv.status == Disabled or sv.status == Paused)) Running else sv.status,
          version: if (TWO_MUTATING_VERSIONS and n == COLLECTOR) OLD else version,
          mode: mode,
          failedStarts: 0,
          verified: false,
          up: sv.status == Running or ENABLE_ON_SWITCH,
        })
      else m.set(n, sv.with("version", version).with("up", false).with("mode", mode).with("verified", false))
    })
    st.with("service", svc1)
  }

  pure def resetTasks(st: State): State = {
    if (not(SWITCH_RESETS_TASK)) st
    else {
      val tasks1 = TASKS.fold(st.tasks, (m, t) => {
        val r = if (m.keys().contains(t)) m.get(t) else emptyTask
        m.set(t, r.with("attempt", 0).with("gen", 0).with("phase", 0).with("policy", 0).with("handover", false))
      })
      st.with("tasks", tasks1)
    }
  }

  pure def restoreWork(st: State): State = {
    if (not(ROLLBACK_RESTORES_WORK) or st.workSnaps.length() == 0) st
    else {
      val tasks1 = st.workSnaps.foldl(st.tasks, (m, w) => {
        val r = if (m.keys().contains(w.task)) m.get(w.task) else emptyTask
        m.set(w.task, r
          .with("worktree", 0)
          .with("branch", 0)
          .with("pr", 0)
          .with("claimGen", 0)
          .with("merged", false))
      })
      st.with("tasks", tasks1)
    }
  }

  pure def endLiveSession(st: State): State = {
    if (not(TXN_ENDS_SESSION)) st
    else {
      val sess = sessOf(st, SESSION)
      if (not(sess.live)) st
      else setSess(st, SESSION, sess.with("live", false).with("placeHeld", false))
        .with("sessionEndedByTxn", true)
        .with("placeFreedWhileLive", true)
    }
  }

  // ---- Initial state ----

  action init = s' = {
    now: 0,
    githubUp: true,
    auto: true,
    recovered: true,
    installed: {
      versions: Set(OLD),
      current: OLD,
      previous: 0,
      pin: 0,
      skipped: Set(),
    },
    releases: Map(
      OLD -> { published: true, at: 0 - DELAY - 1, withdrawn: false },
      NEW -> { published: true, at: 0, withdrawn: false },
    ),
    txn: NoTxn,
    barrier: false,
    service: Map(
      DISPATCH -> {
        status: Running,
        version: OLD,
        mode: Normal,
        failedStarts: 0,
        verified: false,
        up: true,
      },
      COLLECTOR -> {
        status: Running,
        version: OLD,
        mode: Normal,
        failedStarts: 0,
        verified: false,
        up: true,
      },
    ),
    inFlight: Set(),
    nextOp: 0,
    session: Map(SESSION -> {
      live: true,
      started: OLD,
      handle: 1,
      task: 1,
      attempt: 1,
      gen: 0,
      phase: 2,
      policy: 1,
      endedKnown: true,
      placeHeld: true,
    }),
    results: List(),
    nextResult: 0,
    stateFormat: Map(OLD -> LOCAL_FORMAT, NEW -> 0),
    blockedScope: Set(),
    mutations: List(),
    tasks: Map(
      1 -> {
        attempt: 1,
        gen: 0,
        phase: 2,
        policy: 1,
        handover: false,
        claimed: true,
        merged: false,
        worktree: 1,
        branch: 1,
        pr: 1,
        claimGen: 0,
      },
      2 -> emptyTask,
    ),
    sharedFormat: LOCAL_FORMAT,
    localFormat: LOCAL_FORMAT,
    candidate: 0,
    ingressIssues: Set(),
    taskSnaps: List(),
    workSnaps: List(),
    statusSnaps: List(),
    installLog: List(),
    retryLog: List(),
    blockedWrites: List(),
    sessionEndedByTxn: false,
    secondWriter: false,
    placeFreedWhileLive: false,
    downgradeDropped: false,
    formatWrites: 0,
    claimsOnNewer: 0,
    recoveryPublishCount: Map(),
    retriedMerged: false,
    workAfterRollback: List(),
    rolledBack: false,
  }

  // ---- Check, prepare, barrier ----

  pure def canCheck(st: State, ignoreDelay: bool): bool = and {
    st.githubUp,
    st.recovered,
    not(txnOpen(st)),
    ignoreDelay or st.auto,
    eligible(st, NEW, ignoreDelay),
  }

  action check: bool = all {
    canCheck(s, false),
    s' = s.with("candidate", NEW),
  }

  action manualCheck: bool = all {
    canCheck(s, true),
    s' = s.with("candidate", NEW),
  }

  pure def canPrepare(st: State): bool = and {
    st.githubUp,
    st.recovered,
    not(txnOpen(st)),
    st.candidate == NEW,
    eligible(st, NEW, true) or (st.auto and eligible(st, NEW, false)),
    INSTALL_WITHDRAWN or not(releaseOf(st, NEW).withdrawn),
  }

  action prepare: bool = all {
    canPrepare(s),
    s' = {
      val withdrawnEarly = withdrawnInDelay(s, NEW) or releaseOf(s, NEW).withdrawn
      val skipped = s.installed.skipped.contains(NEW)
      s
        .with("installed", s.installed.with("versions", s.installed.versions.union(Set(NEW))))
        .with("txn", TxnOpen({
          old: s.installed.current,
          neu: NEW,
          expected: expectedOf(s),
          step: Prepared,
          ticks: 0,
          manual: not(s.auto),
          back: false,
        }))
        .with("installLog", s.installLog.append({
          version: NEW,
          automatic: s.auto,
          withdrawnInDelay: withdrawnEarly,
          skipped: skipped,
        }))
        .with("candidate", 0)
    },
  }

  pure def canRaiseBarrier(st: State): bool = and {
    st.recovered,
    txnOpen(st),
    txnOf(st).step == Prepared,
  }

  action raiseBarrier: bool = all {
    canRaiseBarrier(s),
    s' = endLiveSession(s)
      .with("barrier", true)
      .with("txn", TxnOpen(txnOf(s).with("step", Barrier)))
      .with("workSnaps", snapWork(s))
      .with("statusSnaps", snapStatus(s))
      .with("taskSnaps", snapTasks(s)),
  }

  pure def canSettleInFlight(st: State): bool = and {
    st.recovered,
    st.barrier,
    txnOpen(st),
    txnOf(st).step == Barrier,
    st.inFlight.size() > 0,
  }

  action settleInFlight: bool = all {
    canSettleInFlight(s),
    s' = {
      val unknownTasks = s.inFlight.filter(op => true).map(op => op.task)
      val issues = s.inFlight.fold(s.ingressIssues, (acc, op) =>
        if (op.kind == "ingress") acc.union(Set(op.task)) else acc
      )
      s
        .with("inFlight", Set())
        .with("blockedScope", s.blockedScope.union(unknownTasks))
        .with("ingressIssues", issues)
    },
  }

  // ---- Migrate, switch, verify ----

  pure def canMigrate(st: State): bool = and {
    st.recovered,
    st.barrier,
    txnOpen(st),
    txnOf(st).step == Barrier,
    allSettled(st),
  }

  action migrate: bool = all {
    canMigrate(s),
    s' = s.with("stateFormat", s.stateFormat.set(txnOf(s).neu, s.localFormat)),
  }

  pure def canSwitch(st: State): bool = and {
    st.recovered,
    st.barrier,
    txnOpen(st),
    txnOf(st).step == Barrier,
    allSettled(st),
    st.stateFormat.keys().contains(txnOf(st).neu),
    st.stateFormat.get(txnOf(st).neu) > 0,
  }

  action switch: bool = all {
    canSwitch(s),
    s' = {
      val neu = txnOf(s).neu
      val old = txnOf(s).old
      val st1 = restartRunning(s, neu, Verify)
      val st2 = resetTasks(st1)
      val st3 = endLiveSession(st2)
      st3
        .with("installed", st3.installed.with("current", neu).with("previous", old))
        .with("txn", TxnOpen(txnOf(s).with("step", Switched)))
        .with("localFormat", LOCAL_FORMAT)
        .with("taskSnaps", snapTasks(s))
        .with("statusSnaps", snapStatus(s))
        .with("workSnaps", snapWork(s))
    },
  }

  pure def canBeginVerify(st: State): bool = and {
    st.recovered,
    txnOpen(st),
    txnOf(st).step == Switched,
  }

  action beginVerify: bool = all {
    canBeginVerify(s),
    s' = s.with("txn", TxnOpen(txnOf(s).with("step", Verifying))),
  }

  pure def canVerifyTick(st: State, n: str): bool = and {
    st.recovered,
    txnOpen(st),
    Set(Switched, Verifying).contains(txnOf(st).step),
    txnOf(st).expected.contains(n),
    svcOf(st, n).up,
    svcOf(st, n).mode == Verify,
    not(svcOf(st, n).verified),
  }

  // A read-only recovery tick. An outside outage is not a failure.
  action verifyTick(n: str): bool = all {
    canVerifyTick(s, n),
    s' = {
      val ticks = if (s.githubUp) txnOf(s).ticks + 1 else txnOf(s).ticks
      val st1 = setSvc(s, n, svcOf(s, n).with("verified", true))
      st1.with("txn", TxnOpen(txnOf(s).with("step", Verifying).with("ticks", ticks)))
    },
  }

  pure def canLocalVerifyFail(st: State, n: str): bool = and {
    st.recovered,
    txnOpen(st),
    txnOf(st).step == Verifying or txnOf(st).step == Switched,
    txnOf(st).expected.contains(n),
    svcOf(st, n).mode == Verify,
  }

  action localVerifyFail(n: str): bool = all {
    canLocalVerifyFail(s, n),
    s' = s
      .with("txn", TxnOpen(txnOf(s).with("step", Verifying).with("ticks", txnOf(s).ticks + 1)))
      .with("service", s.service.set(n, svcOf(s, n).with("verified", false))),
  }

  pure def canFailStart(st: State, n: str): bool = and {
    st.recovered,
    txnOpen(st),
    Set(Switched, Verifying, RollingBack).contains(txnOf(st).step),
    svcOf(st, n).status == Running,
  }

  action failStart(n: str): bool = all {
    canFailStart(s, n),
    s' = setSvc(s, n, svcOf(s, n)
      .with("up", false)
      .with("failedStarts", svcOf(s, n).failedStarts + 1)
      .with("verified", false)),
  }

  // The service manager starts a service again after a failed start.
  pure def canStartAgain(st: State, n: str): bool = and {
    st.recovered,
    txnOpen(st),
    Set(Switched, Verifying).contains(txnOf(st).step),
    svcOf(st, n).status == Running,
    not(svcOf(st, n).up),
    svcOf(st, n).failedStarts < START_LIMIT,
  }

  action startAgain(n: str): bool = all {
    canStartAgain(s, n),
    s' = setSvc(s, n, svcOf(s, n).with("up", true)),
  }

  pure def canCommit(st: State): bool = and {
    st.recovered,
    txnOpen(st),
    txnOf(st).step == Verifying,
    allVerified(st),
  }

  action commit: bool = all {
    canCommit(s),
    s' = {
      val svc1 = SERVICES.fold(s.service, (m, n) => {
        val sv = if (m.keys().contains(n)) m.get(n) else emptyService
        m.set(n, sv.with("mode", Normal).with("verified", false))
      })
      s
        .with("barrier", false)
        .with("txn", NoTxn)
        .with("service", svc1)
        .with("candidate", 0)
    },
  }

  // ---- Rollback ----

  pure def canRollback(st: State): bool = and {
    st.recovered,
    txnOpen(st),
    Set(Switched, Verifying).contains(txnOf(st).step),
    verifyLimitHit(st) or startLimitHit(st),
  }

  action rollback: bool = all {
    canRollback(s),
    s' = s
      .with("txn", TxnOpen(txnOf(s).with("step", RollingBack)))
      .with("workSnaps", snapWork(s))
      .with("taskSnaps", snapTasks(s))
      .with("statusSnaps", snapStatus(s)),
  }

  pure def canFinishRollback(st: State): bool = and {
    st.recovered,
    txnOpen(st),
    txnOf(st).step == RollingBack,
  }

  action finishRollback: bool = all {
    canFinishRollback(s),
    s' = {
      val old = txnOf(s).old
      val neu = txnOf(s).neu
      val st1 = restartRunning(s, old, Normal)
      val st2 = resetTasks(st1)
      val st3 = restoreWork(st2)
      val st4 = endLiveSession(st3)
      st4
        .with("installed", st4.installed
          .with("current", old)
          .with("previous", 0)
          .with("skipped", st4.installed.skipped.union(Set(neu))))
        .with("barrier", false)
        .with("txn", NoTxn)
        .with("rolledBack", true)
        .with("workAfterRollback", snapWork(st4))
    },
  }

  // ---- Crash and recover ----

  pure def canCrash(st: State): bool =
    SERVICES.exists(n => svcOf(st, n).up)

  action crash: bool = all {
    canCrash(s),
    s' = {
      val svc1 = SERVICES.fold(s.service, (m, n) => {
        val sv = if (m.keys().contains(n)) m.get(n) else emptyService
        m.set(n, sv.with("up", false))
      })
      s.with("service", svc1).with("recovered", false)
    },
  }

  pure def canRecover(st: State): bool = not(st.recovered)

  action recover: bool = all {
    canRecover(s),
    s' = {
      val version = s.installed.current
      val mode = if (txnOpen(s) and Set(Switched, Verifying).contains(txnOf(s).step)) Verify else Normal
      val svc1 = SERVICES.fold(s.service, (m, n) => {
        val sv = if (m.keys().contains(n)) m.get(n) else emptyService
        if (sv.status == Running)
          m.set(n, sv.with("up", true).with("version", version).with("mode", mode))
        else m.set(n, sv.with("up", false))
      })
      val st1 = s.with("service", svc1).with("recovered", true)
      if (RECOVERY_REPUBLISHES and st1.results.length() > 0) {
        val r = st1.results[0]
        val count = if (st1.recoveryPublishCount.keys().contains(r.id))
          st1.recoveryPublishCount.get(r.id) + 1
        else 1
        st1
          .with("results", st1.results.replaceAt(0, r.with("published", true).with("consumes", r.consumes + 1)))
          .with("recoveryPublishCount", st1.recoveryPublishCount.put(r.id, count + 1))
      } else st1
    },
  }

  // ---- Sessions, results, reboot ----

  pure def canSessionEnds(st: State, x: str): bool =
    sessOf(st, x).live

  action sessionEnds(x: str): bool = all {
    canSessionEnds(s, x),
    s' = {
      val sess = sessOf(s, x)
      val rec = {
        id: s.nextResult,
        session: x,
        task: sess.task,
        outcome: Finished,
        consumes: 0,
        published: false,
        draft: false,
      }
      setSess(s, x, sess.with("live", false).with("endedKnown", true).with("placeHeld", false))
        .with("results", s.results.append(rec))
        .with("nextResult", s.nextResult + 1)
    },
  }

  action sessionEndsUnfinished(x: str): bool = all {
    canSessionEnds(s, x),
    s' = {
      val sess = sessOf(s, x)
      val rec = {
        id: s.nextResult,
        session: x,
        task: sess.task,
        outcome: Unfinished,
        consumes: 0,
        published: false,
        draft: false,
      }
      setSess(s, x, sess.with("live", false).with("endedKnown", true).with("placeHeld", false))
        .with("results", s.results.append(rec))
        .with("nextResult", s.nextResult + 1)
    },
  }

  pure def resultIndex(st: State, id: int): int =
    st.results.indices().fold(-1, (acc, i) => if (st.results[i].id == id) i else acc)

  pure def canConsume(st: State, id: int): bool = {
    val i = resultIndex(st, id)
    and {
      st.recovered,
      writesOpen(st),
      i >= 0,
      CONSUME_TWICE or st.results[i].consumes == 0,
    }
  }

  action consume(id: int): bool = all {
    canConsume(s, id),
    s' = {
      val i = resultIndex(s, id)
      val r = s.results[i]
      val draft = r.outcome != Finished
      val published = true
      val r1 = r.with("consumes", r.consumes + 1).with("published", published).with("draft", draft)
      val count = if (s.recoveryPublishCount.keys().contains(id))
        s.recoveryPublishCount.get(id) + 1
      else 1
      val st1 = s
        .with("results", s.results.replaceAt(i, r1))
        .with("recoveryPublishCount", s.recoveryPublishCount.put(id, count))
      recordMutation(st1, "publish", st1.installed.current, r.task)
    },
  }

  pure def canReboot(st: State): bool = true

  action reboot: bool = all {
    canReboot(s),
    s' = {
      val sess = sessOf(s, SESSION)
      val sess1 = if (sess.live)
        sess.with("live", false).with("endedKnown", false).with("placeHeld", true)
      else sess
      val svc1 = SERVICES.fold(s.service, (m, n) => {
        val sv = if (m.keys().contains(n)) m.get(n) else emptyService
        m.set(n, sv.with("up", false))
      })
      setSess(s, SESSION, sess1).with("service", svc1).with("recovered", false)
    },
  }

  pure def canConfirmEnded(st: State): bool =
    not(sessOf(st, SESSION).live) and not(sessOf(st, SESSION).endedKnown)

  action confirmEnded: bool = all {
    canConfirmEnded(s),
    s' = setSess(s, SESSION, sessOf(s, SESSION).with("endedKnown", true).with("placeHeld", false)),
  }

  pure def canRetry(st: State, t: int): bool = and {
    st.recovered,
    writesOpen(st),
    taskOf(st, t).claimed,
    not(sessOf(st, SESSION).live),
    RETRY_BEFORE_ENDED or sessOf(st, SESSION).endedKnown,
    not(taskOf(st, t).merged) or RECOVERY_REPUBLISHES,
  }

  action retry(t: int): bool = all {
    canRetry(s, t),
    s' = {
      val known = sessOf(s, SESSION).endedKnown
      val merged = taskOf(s, t).merged
      setSess(s, SESSION, {
        live: true,
        started: s.installed.current,
        handle: sessOf(s, SESSION).handle + 1,
        task: t,
        attempt: taskOf(s, t).attempt,
        gen: taskOf(s, t).gen,
        phase: taskOf(s, t).phase,
        policy: taskOf(s, t).policy,
        endedKnown: true,
        placeHeld: true,
      })
        .with("retryLog", s.retryLog.append(known))
        .with("retriedMerged", s.retriedMerged or merged)
    },
  }

  // ---- Dispatcher writes ----

  pure def canLaunch(st: State, t: int): bool = and {
    svcMayWrite(st, DISPATCH),
    TASKS.contains(t),
    taskOf(st, t).claimed,
    WRITE_BLOCKED_SCOPE or not(st.blockedScope.contains(t)),
    not(liveOn(st, t)) or TXN_ENDS_SESSION,
    not(taskOf(st, t).merged),
  }

  action launch(t: int): bool = all {
    canLaunch(s, t),
    s' = {
      val second = liveOn(s, t)
      val st1 = if (not(sessOf(s, SESSION).live))
        setSess(s, SESSION, {
          live: true,
          started: s.installed.current,
          handle: sessOf(s, SESSION).handle + 1,
          task: t,
          attempt: taskOf(s, t).attempt,
          gen: taskOf(s, t).gen,
          phase: taskOf(s, t).phase,
          policy: taskOf(s, t).policy,
          endedKnown: true,
          placeHeld: true,
        })
      else s
      val st2 = noteBlocked(st1, t).with("secondWriter", st1.secondWriter or second)
      recordMutation(st2, "launch", svcOf(s, DISPATCH).version, t)
    },
  }

  pure def canClaim(st: State, t: int): bool = and {
    svcMayWrite(st, DISPATCH) or (CLAIM_NEWER_FORMAT and st.recovered and not(st.barrier)),
    TASKS.contains(t),
    not(taskOf(st, t).claimed),
    WRITE_BLOCKED_SCOPE or not(st.blockedScope.contains(t)),
    formatOk(st) or CLAIM_NEWER_FORMAT,
  }

  action claim(t: int): bool = all {
    canClaim(s, t),
    s' = {
      val newer = s.sharedFormat > s.localFormat
      val st1 = setTask(s, t, taskOf(s, t)
        .with("claimed", true)
        .with("attempt", 1)
        .with("gen", 0)
        .with("phase", 1)
        .with("policy", 1)
        .with("worktree", t)
        .with("branch", t)
        .with("pr", t)
        .with("claimGen", 0))
      val st2 = noteBlocked(st1, t)
        .with("claimsOnNewer", if (newer) st1.claimsOnNewer + 1 else st1.claimsOnNewer)
        .with("formatWrites", if (newer) st1.formatWrites + 1 else st1.formatWrites)
      refreshSnaps(recordMutation(st2, "claim", svcOf(s, DISPATCH).version, t))
    },
  }

  pure def canPublish(st: State, t: int): bool = and {
    svcMayWrite(st, DISPATCH),
    TASKS.contains(t),
    taskOf(st, t).claimed,
    WRITE_BLOCKED_SCOPE or not(st.blockedScope.contains(t)),
    st.githubUp,
  }

  action publish(t: int): bool = all {
    canPublish(s, t),
    s' = recordMutation(noteBlocked(s, t), "publish", svcOf(s, DISPATCH).version, t),
  }

  pure def canLand(st: State, t: int): bool = and {
    svcMayWrite(st, DISPATCH),
    TASKS.contains(t),
    taskOf(st, t).claimed,
    WRITE_BLOCKED_SCOPE or not(st.blockedScope.contains(t)),
    st.githubUp,
  }

  action land(t: int): bool = all {
    canLand(s, t),
    s' = recordMutation(noteBlocked(s, t), "landing", svcOf(s, DISPATCH).version, t),
  }

  pure def canIngress(st: State, t: int): bool = and {
    svcMayWrite(st, COLLECTOR),
    TASKS.contains(t),
    WRITE_BLOCKED_SCOPE or not(st.blockedScope.contains(t)),
    st.githubUp,
    not(st.ingressIssues.contains(t)),
  }

  action ingress(t: int): bool = all {
    canIngress(s, t),
    s' = {
      val op = { id: s.nextOp, task: t, gen: taskOf(s, t).gen, kind: "ingress", unknown: false }
      noteBlocked(s, t)
        .with("inFlight", s.inFlight.union(Set(op)))
        .with("nextOp", s.nextOp + 1)
        .with("mutations", s.mutations.append({
          kind: "ingress",
          version: svcOf(s, COLLECTOR).version,
          task: t,
          barrier: s.barrier,
          current: s.installed.current,
        }))
    },
  }

  action ingressApply(t: int): bool = all {
    s.inFlight.exists(op => op.task == t and op.kind == "ingress"),
    s.githubUp,
    s' = s
      .with("inFlight", s.inFlight.filter(op => not(op.task == t and op.kind == "ingress")))
      .with("ingressIssues", s.ingressIssues.union(Set(t))),
  }

  pure def canCleanup(st: State, t: int): bool = and {
    svcMayWrite(st, DISPATCH),
    TASKS.contains(t),
    WRITE_BLOCKED_SCOPE or not(st.blockedScope.contains(t)),
  }

  action cleanup(t: int): bool = all {
    canCleanup(s, t),
    s' = recordMutation(noteBlocked(s, t), "cleanup", svcOf(s, DISPATCH).version, t),
  }

  pure def canReconcile(st: State, t: int): bool = and {
    st.recovered,
    st.blockedScope.contains(t),
    not(st.barrier),
  }

  action reconcile(t: int): bool = all {
    canReconcile(s, t),
    s' = s.with("blockedScope", s.blockedScope.exclude(Set(t))),
  }

  // ---- People, GitHub, time, services ----

  action personMerge(t: int): bool = all {
    TASKS.contains(t),
    taskOf(s, t).claimed,
    not(taskOf(s, t).merged),
    s' = refreshSnaps(setTask(s, t, taskOf(s, t).with("merged", true))),
  }

  action withdraw(v: int): bool = all {
    Set(OLD, NEW).contains(v),
    releaseOf(s, v).published,
    not(releaseOf(s, v).withdrawn),
    s' = s.with("releases", s.releases.set(v, releaseOf(s, v).with("withdrawn", true))),
  }

  pure def canManualDowngrade(st: State, v: int): bool = and {
    st.recovered,
    not(txnOpen(st)),
    not(st.barrier),
    v == st.installed.previous or (st.installed.previous == 0 and v == OLD and st.installed.current == NEW),
    v != st.installed.current,
  }

  action manualDowngrade(v: int): bool = all {
    canManualDowngrade(s, v),
    s' = {
      val drop = DOWNGRADE_DROPS_PROGRESS
      val results1 = if (drop) List() else s.results
      val st1 = restartRunning(s, v, Normal)
      st1
        .with("installed", st1.installed
          .with("current", v)
          .with("previous", s.installed.current)
          .with("skipped", st1.installed.skipped.union(Set(s.installed.current))))
        .with("results", results1)
        .with("downgradeDropped", s.downgradeDropped or drop)
        .with("taskSnaps", snapTasks(s))
        .with("statusSnaps", snapStatus(s))
    },
  }

  action autoupdate(on: bool): bool = all {
    s' = s.with("auto", on),
  }

  action pinTo(v: int): bool = all {
    Set(0, OLD, NEW).contains(v),
    s' = s.with("installed", s.installed.with("pin", v)),
  }

  action githubDown: bool = all {
    s.githubUp,
    s' = s.with("githubUp", false),
  }

  action githubUpAgain: bool = all {
    not(s.githubUp),
    s' = s.with("githubUp", true),
  }

  action advance: bool = all {
    s.now < MAX_TIME,
    s' = s.with("now", s.now + 1),
  }

  action pauseService(n: str): bool = all {
    SERVICES.contains(n),
    svcOf(s, n).status == Running,
    not(txnOpen(s)),
    s' = refreshSnaps(setSvc(s, n, svcOf(s, n).with("status", Paused).with("up", false))),
  }

  action disableService(n: str): bool = all {
    SERVICES.contains(n),
    svcOf(s, n).status == Running or svcOf(s, n).status == Paused,
    not(txnOpen(s)),
    s' = refreshSnaps(setSvc(s, n, svcOf(s, n).with("status", Disabled).with("up", false))),
  }

  action beginHandover(t: int): bool = all {
    TASKS.contains(t),
    taskOf(s, t).claimed,
    not(taskOf(s, t).handover),
    s' = refreshSnaps(setTask(s, t, taskOf(s, t).with("handover", true))),
  }

  action newerSharedFormat: bool = all {
    s.sharedFormat <= s.localFormat,
    s' = s.with("sharedFormat", s.localFormat + 1),
  }

  action touchShared: bool = all {
    s.sharedFormat > s.localFormat,
    CLAIM_NEWER_FORMAT,
    s' = s.with("formatWrites", s.formatWrites + 1),
  }

  action startWrite(t: int, kind: str): bool = all {
    svcMayWrite(s, DISPATCH),
    TASKS.contains(t),
    Set("publish", "claim", "landing", "cleanup").contains(kind),
    s' = {
      val op = { id: s.nextOp, task: t, gen: taskOf(s, t).gen, kind: kind, unknown: false }
      s.with("inFlight", s.inFlight.union(Set(op))).with("nextOp", s.nextOp + 1)
    },
  }

  // ---- Step ----

  action step = {
    nondet n = SERVICES.oneOf()
    nondet t = TASKS.oneOf()
    nondet id = 0.to(3).oneOf()
    nondet v = Set(OLD, NEW).oneOf()
    nondet on = Set(true, false).oneOf()
    nondet kind = Set("publish", "claim", "landing", "cleanup").oneOf()
    any {
      check,
      manualCheck,
      prepare,
      raiseBarrier,
      settleInFlight,
      migrate,
      switch,
      beginVerify,
      verifyTick(n),
      localVerifyFail(n),
      failStart(n),
      startAgain(n),
      commit,
      rollback,
      finishRollback,
      crash,
      recover,
      sessionEnds(SESSION),
      sessionEndsUnfinished(SESSION),
      consume(id),
      reboot,
      confirmEnded,
      retry(t),
      launch(t),
      claim(t),
      publish(t),
      land(t),
      ingress(t),
      ingressApply(t),
      cleanup(t),
      reconcile(t),
      personMerge(t),
      withdraw(v),
      manualDowngrade(OLD),
      autoupdate(on),
      pinTo(v),
      githubDown,
      githubUpAgain,
      advance,
      pauseService(n),
      disableService(n),
      beginHandover(t),
      newerSharedFormat,
      touchShared,
      startWrite(t, kind),
    }
  }

  // ---- Invariants ----

  /// DU-I1: at most one version sends dispatcher writes, and none does
  /// between raiseBarrier and commit or the end of rollback.
  val oneMutatingVersion = and {
    mutatingVersions(s).size() <= 1,
    s.barrier implies mutatingVersions(s).size() == 0,
    s.mutations.indices().forall(i => not(s.mutations[i].barrier)),
    s.mutations.indices().forall(i => s.mutations[i].version == s.mutations[i].current),
    SERVICES.forall(n =>
      (svcOf(s, n).up and svcOf(s, n).status == Running and svcOf(s, n).mode == Normal)
        implies svcOf(s, n).version == s.installed.current
    ),
  }

  /// DU-I2: while the barrier is up, no launch, claim, publish, landing,
  /// Ingress, or cleanup write starts.
  val barrierHolds = s.mutations.indices().forall(i =>
    not(s.mutations[i].barrier) or not(Set(
      "launch", "claim", "publish", "landing", "ingress", "cleanup",
    ).contains(s.mutations[i].kind))
  )

  /// DU-I3: no transaction step ends a live session, and no restart starts
  /// a second writer in its worktree.
  val sessionsSurvive = and {
    not(s.sessionEndedByTxn),
    not(s.secondWriter),
    not(s.placeFreedWhileLive),
  }

  /// DU-I4: each durable result is consumed at most once, across a switch
  /// and a rollback.
  val resultConsumedOnce = s.results.indices().forall(i => s.results[i].consumes <= 1)

  /// DU-I5: a rollback changes only the executable and local service state;
  /// worktrees, branches, PRs, and claims stay as they were.
  val workIsNotRolledBack = (not(s.rolledBack) or s.workSnaps.length() == 0) or
    s.workSnaps.indices().forall(i => {
      val w = s.workSnaps[i]
      val t = taskOf(s, w.task)
      t.worktree == w.worktree and t.branch == w.branch and t.pr == w.pr and t.claimGen == w.claimGen
    })

  /// DU-I6: a version left by rollback or --back is not installed again
  /// automatically.
  val failedReleaseSkipped = s.installLog.indices().forall(i =>
    not(s.installLog[i].automatic and s.installLog[i].skipped)
  )

  /// DU-I7: a release withdrawn within its delay is never installed.
  val withdrawnNotInstalled = s.installLog.indices().forall(i =>
    not(s.installLog[i].withdrawnInDelay)
  )

  /// DU-I8: a disabled service stays disabled and a paused one stays paused
  /// through the switch and rollback.
  val serviceStatePreserved = s.statusSnaps.indices().forall(i =>
    ((s.statusSnaps[i].status == Disabled) implies (svcOf(s, s.statusSnaps[i].svc).status == Disabled))
      and ((s.statusSnaps[i].status == Paused) implies (svcOf(s, s.statusSnaps[i].svc).status == Paused))
  )

  /// DU-I9: an interrupted run is retried only after the old run is known
  /// to have ended.
  val retryAfterRebootWaits = s.retryLog.indices().forall(i => s.retryLog[i])

  /// DU-I10: a switch or rollback keeps each task's attempt, generation,
  /// phase, policy, and pending handover.
  val taskStatePreserved = s.taskSnaps.indices().forall(i => {
    val snap = s.taskSnaps[i]
    val t = taskOf(s, snap.task)
    t.attempt == snap.attempt and t.gen == snap.gen and t.phase == snap.phase
      and t.policy == snap.policy and t.handover == snap.handover
  })

  /// DU-I11: writes for a task in blockedScope stay paused until it is
  /// reconciled.
  val unreconciledStaysPaused = s.blockedWrites.length() == 0

  /// DU-I12: an instance that meets a shared record of a newer format
  /// changes nothing there and claims no new ticket.
  val newerFormatIsReadOnly = s.formatWrites == 0 and s.claimsOnNewer == 0

  /// DU-I13: a manual downgrade keeps every result and write accepted since
  /// activation, or is refused and leaves the current version.
  val downgradeKeepsProgress = not(s.downgradeDropped)

  /// DU-I14: recovery publishes no result twice and retries no merged work.
  val noDuplicateAfterRecovery = and {
    s.results.indices().forall(i =>
      not(s.recoveryPublishCount.keys().contains(s.results[i].id))
        or s.recoveryPublishCount.get(s.results[i].id) <= 1
    ),
    not(s.retriedMerged),
    s.ingressIssues.size() <= TASKS.size(),
  }

  val allInvariants = and {
    oneMutatingVersion,
    barrierHolds,
    sessionsSurvive,
    resultConsumedOnce,
    workIsNotRolledBack,
    failedReleaseSkipped,
    withdrawnNotInstalled,
    serviceStatePreserved,
    retryAfterRebootWaits,
    taskStatePreserved,
    unreconciledStaysPaused,
    newerFormatIsReadOnly,
    downgradeKeepsProgress,
    noDuplicateAfterRecovery,
  }

  // ---- Witnesses ----
  // `quint run --invariant=<name>Never` must find a counterexample.

  /// DU-W1: a session that started on the old version ends after the
  /// switch, and its result is published.
  val upgradeWithLiveSession = and {
    s.installed.current == NEW,
    not(txnOpen(s)),
    not(s.barrier),
    s.results.indices().exists(i =>
      s.results[i].session == SESSION and s.results[i].published
    ),
    sessOf(s, SESSION).started == OLD,
  }

  val upgradeWithLiveSessionNever = not(upgradeWithLiveSession)

  /// DU-W2: a release that cannot verify is rolled back and work continues.
  val rollbackCompletes = and {
    s.rolledBack,
    s.installed.current == OLD,
    s.installed.skipped.contains(NEW),
    not(s.barrier),
    not(txnOpen(s)),
    SERVICES.exists(n => svcOf(s, n).status == Running and svcOf(s, n).up),
  }

  val rollbackCompletesNever = not(rollbackCompletes)

  // ---- Liveness ----
  // Checked by `tests/update_live.qnt`.

  /// F1 and F2 together: again and again the service is up while GitHub
  /// answers. A service that is down in every such moment can do nothing.
  temporal upWithGitHub = always(eventually(s.recovered and s.githubUp))

  // The next step of an open transaction.
  action txnForward: bool = {
    nondet n = SERVICES.oneOf()
    any {
      raiseBarrier,
      settleInFlight,
      migrate,
      switch,
      beginVerify,
      verifyTick(n),
      startAgain(n),
      commit,
      rollback,
      finishRollback,
    }
  }

  action updateForward: bool = any { check, prepare, txnForward }

  /// DU-L1 (F1, F4): every transaction eventually commits or rolls back.
  temporal transactionEnds = and {
    recover.weakFair(Set(s)),
    txnForward.strongFair(Set(s)),
  }.implies(txnOpen(s) leadsTo not(txnOpen(s)))

  /// DU-L2 (F1, F2, F4): with automatic updates on, an eligible release is
  /// eventually current, unless it stops being eligible or the updates are
  /// turned off.
  temporal releaseArrives = and {
    upWithGitHub,
    recover.weakFair(Set(s)),
    githubUpAgain.weakFair(Set(s)),
    updateForward.strongFair(Set(s)),
  }.implies(
    (s.auto and eligible(s, NEW, false)) leadsTo
      (s.installed.current == NEW or not(s.auto) or not(eligible(s, NEW, false)))
  )
}

// Bounds from the plan, broken flags off. Used by `quint run`.
module updateMain {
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
    MAX_TIME = 12,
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
  ).*
}

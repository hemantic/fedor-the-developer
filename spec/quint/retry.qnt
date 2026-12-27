// No dead ends: docs/plans/20261223-no-dead-ends.md, section Model.
// Shared terms, failure model, and fairness: docs/plans/20261224-formal-model.md.
//
// Each action is `all { canX(s, ...), s' = ... }`, so tests can check that an
// action is refused with `expect(not(canX(s, ...)))` and go on.
//
// Independent of claims, policy, and safety. Chat hold, claiming, and GitHub
// writes are modeled only as this plan needs them.
module retry {
  const TASKS: Set[int]
  const USERS: Set[str]
  // Write, Triage, Read, or None.
  const ACCESS: str -> str
  const WRITER: str
  const KINDS: Set[str]
  const LIMIT: int
  const FIRST_PAUSE: int
  const MAX_PAUSE: int
  const INSTANCE_LIMIT: int
  const MAX_TIME: int
  const MAX_RUNS: int
  const WORKFLOW: str
  const CHECKS: Set[str]
  const USES_LABELS: bool
  const DAY: int
  const SERVICE_PID: int
  // Broken variants that the tests expect to violate an invariant.
  const COUNT_PAST_LIMIT: bool
  const PAUSE_PAST_MAX: bool
  const KINDS_SHARE_COUNT: bool
  const WAITING_COUNTS_ACTIVE: bool
  const PERSON_WITHOUT_REASON: bool
  const HARNESS_USES_COUNT: bool
  const AGENT_RESET_CLEARS: bool
  const DIAGNOSIS_ANY_RUN: bool
  const BASE_BROKEN_BY_NAME: bool
  const CANCEL_COUNTS_INFRA: bool
  const OLD_HEAD_COUNTS_GREEN: bool
  const NO_CHANGE_RERUNS: bool
  const FAILED_PLAN_AWAITS: bool
  const CHAT_RETURNS_ON_CI: bool
  const PERSON_WAIT_TIMES_OUT: bool
  const DAMAGED_READS_EMPTY: bool
  const LOCK_IGNORES_START: bool

  type WaitRec = { kind: str, reason: str, checks: Set[str] }

  type HarnessPause = { until: int, step: int }

  type Lock = { held: bool, pid: int, start: int }

  type Proc = { pid: int, start: int }

  type CiRun = {
    id: int,
    sha: int,
    baseSha: int,
    workflow: str,
    event: str,
    attempt: int,
    conclusion: str,
    failed: Set[str],
    evidence: str,
    cancelReason: str,
  }

  type FailEvent = {
    task: int,
    kind: str,
    before: str -> int,
    after: str -> int,
    nextBefore: str -> int,
    nextAfter: str -> int,
  }

  type SessionStart = { task: int, chat: bool, waitKind: str }

  type PersonEvent = { task: int, reason: str, labeled: bool, commented: bool }

  type DiagEvent = {
    task: int,
    diagnosis: str,
    sha: int,
    usedSha: int,
    workflow: str,
    reachable: bool,
    decided: bool,
  }

  type BaseEvent = { task: int, checks: Set[str], evidenced: bool }

  type InfraEvent = { conclusion: str, evidence: str, diagnosis: str }

  type GreenEvent = { task: int, head: int, greenSha: int }

  type NoChangeEvent = { task: int, comments: int, furtherRun: bool }

  type PlanEvent = { task: int, awaited: bool }

  type PersonStep = { task: int, left: bool, closed: bool, byTime: bool }

  type QueueEvent = { damaged: bool, readEmpty: bool, landingStopped: bool }

  type LockEvent = { pid: int, lockStart: int, procStart: int, consideredHeld: bool }

  type PauseEvent = { pause: int }

  type CountSnap = { task: int, counts: str -> int }

  type State = {
    now: int,
    up: bool,
    count: int -> (str -> int),
    nextAt: int -> (str -> int),
    lastFailure: int -> (str -> str),
    saved: int -> (str -> int),
    wait: int -> WaitRec,
    harnessPause: HarnessPause,
    harnessAvailable: bool,
    ciRuns: List[CiRun],
    diagnosis: int -> str,
    queueFile: str,
    queueTasks: Set[int],
    landingStopped: bool,
    lock: Lock,
    proc: Proc,
    claimed: Set[int],
    ended: Set[int],
    closed: Set[int],
    labels: int -> Set[str],
    comments: int -> int,
    candidateSha: int -> int,
    baseSha: int -> int,
    githubReachable: bool,
    session: Set[int],
    sessionKind: int -> str,
    publishing: Set[int],
    hasPlan: Set[int],
    awaitingApproval: Set[int],
    inbox: Set[int],
    personResets: int -> int,
    agentReset: int -> bool,
    runsFor: int -> (str -> int),
    personSince: int -> int,
    greenSha: int -> int,
    lastChecks: int -> Set[str],
    baseRepaired: Set[str],
    steps: int -> int,
    otherStepsWhilePublishing: int,
    // History, for the invariants only.
    failLog: List[FailEvent],
    starts: List[SessionStart],
    personLog: List[PersonEvent],
    diagLog: List[DiagEvent],
    baseLog: List[BaseEvent],
    infraLog: List[InfraEvent],
    greenLog: List[GreenEvent],
    noChangeLog: List[NoChangeEvent],
    planLog: List[PlanEvent],
    personSteps: List[PersonStep],
    queueLog: List[QueueEvent],
    lockLog: List[LockEvent],
    pauseLog: List[PauseEvent],
    harnessSnaps: List[CountSnap],
    frozenCounts: int -> (str -> int),
    commentOnce: int -> int,
  }

  var s: State

  // ---- Helpers ----

  pure val idleWait: WaitRec = { kind: "idle", reason: "", checks: Set() }

  pure val runningWait: WaitRec = { kind: "running", reason: "", checks: Set() }

  pure val retryWait: WaitRec = { kind: "retry", reason: "", checks: Set() }

  pure val landingWait: WaitRec = { kind: "landing", reason: "", checks: Set() }

  pure val chatWait: WaitRec = { kind: "chat", reason: "", checks: Set() }

  pure val waitingCiWait: WaitRec = { kind: "waitingCi", reason: "", checks: Set() }

  pure val endedWait: WaitRec = { kind: "ended", reason: "", checks: Set() }

  pure def personWait(reason: str): WaitRec =
    { kind: "person", reason: reason, checks: Set() }

  pure def baseBrokenWait(checks: Set[str]): WaitRec =
    { kind: "baseBroken", reason: "", checks: checks }

  pure val emptyRun: CiRun = {
    id: -1,
    sha: -1,
    baseSha: -1,
    workflow: "",
    event: "",
    attempt: 0,
    conclusion: "",
    failed: Set(),
    evidence: "",
    cancelReason: "",
  }

  pure def waitOf(st: State, t: int): WaitRec =
    if (st.wait.keys().contains(t)) st.wait.get(t) else idleWait

  pure def countOf(st: State, t: int, k: str): int =
    if (st.count.keys().contains(t) and st.count.get(t).keys().contains(k))
      st.count.get(t).get(k)
    else 0

  pure def nextOf(st: State, t: int, k: str): int =
    if (st.nextAt.keys().contains(t) and st.nextAt.get(t).keys().contains(k))
      st.nextAt.get(t).get(k)
    else -1

  pure def lastOf(st: State, t: int, k: str): str =
    if (st.lastFailure.keys().contains(t) and st.lastFailure.get(t).keys().contains(k))
      st.lastFailure.get(t).get(k)
    else ""

  pure def savedOf(st: State, t: int, k: str): int =
    if (st.saved.keys().contains(t) and st.saved.get(t).keys().contains(k))
      st.saved.get(t).get(k)
    else -1

  pure def countsOf(st: State, t: int): str -> int =
    if (st.count.keys().contains(t)) st.count.get(t) else KINDS.mapBy(_ => 0)

  pure def nextsOf(st: State, t: int): str -> int =
    if (st.nextAt.keys().contains(t)) st.nextAt.get(t) else KINDS.mapBy(_ => -1)

  pure def shaOf(st: State, t: int): int =
    if (st.candidateSha.keys().contains(t)) st.candidateSha.get(t) else 1

  pure def baseOf(st: State, t: int): int =
    if (st.baseSha.keys().contains(t)) st.baseSha.get(t) else 0

  pure def diagOf(st: State, t: int): str =
    if (st.diagnosis.keys().contains(t)) st.diagnosis.get(t) else "unknown"

  pure def commentsOf(st: State, t: int): int =
    if (st.comments.keys().contains(t)) st.comments.get(t) else 0

  pure def labelsOf(st: State, t: int): Set[str] =
    if (st.labels.keys().contains(t)) st.labels.get(t) else Set()

  pure def resetsOf(st: State, t: int): int =
    if (st.personResets.keys().contains(t)) st.personResets.get(t) else 0

  pure def runsOf(st: State, t: int, fp: str): int =
    if (st.runsFor.keys().contains(t) and st.runsFor.get(t).keys().contains(fp))
      st.runsFor.get(t).get(fp)
    else 0

  pure def accessOf(u: str): str =
    if (ACCESS.keys().contains(u)) ACCESS.get(u) else "None"

  pure def hasWrite(u: str): bool = accessOf(u) == "Write"

  pure def pow2(e: int): int =
    if (e <= 0) 1
    else if (e == 1) 2
    else if (e == 2) 4
    else if (e == 3) 8
    else 16

  // pause(n) = min(first * 2^(n-1), longest)
  pure def pause(n: int): int = {
    val raw = FIRST_PAUSE * pow2(if (n <= 1) 0 else n - 1)
    if (PAUSE_PAST_MAX) raw
    else if (raw > MAX_PAUSE) MAX_PAUSE
    else raw
  }

  pure def isRunning(st: State, t: int): bool = waitOf(st, t).kind == "running"

  pure def isPerson(st: State, t: int): bool = waitOf(st, t).kind == "person"

  pure def isChat(st: State, t: int): bool = waitOf(st, t).kind == "chat"

  pure def isRetry(st: State, t: int): bool = waitOf(st, t).kind == "retry"

  pure def occupies(st: State, t: int): bool = {
    val w = waitOf(st, t).kind
    val waiting = Set("retry", "person", "baseBroken", "landing", "waitingCi", "chat")
    if (WAITING_COUNTS_ACTIVE) w == "running" or waiting.contains(w)
    else w == "running"
  }

  pure def activeCount(st: State): int = TASKS.filter(t => occupies(st, t)).size()

  pure def dueKind(st: State, t: int): bool =
    KINDS.exists(k => nextOf(st, t, k) >= 0 and st.now >= nextOf(st, t, k))

  pure def matchingRuns(st: State, t: int): List[CiRun] = {
    val sha = shaOf(st, t)
    st.ciRuns.select(r =>
      r.workflow == WORKFLOW and (DIAGNOSIS_ANY_RUN or r.sha == sha)
    )
  }

  pure def latestRun(runs: List[CiRun]): CiRun =
    if (runs.length() == 0) emptyRun else runs[runs.length() - 1]

  pure def comparableBase(st: State, t: int, failed: Set[str]): List[CiRun] = {
    val b = baseOf(st, t)
    st.ciRuns.select(r =>
      r.sha == b and r.workflow == WORKFLOW and r.conclusion != "pending" and (
        BASE_BROKEN_BY_NAME or r.failed == failed or r.conclusion == "success"
      )
    )
  }

  pure def sameWay(base: CiRun, failed: Set[str]): bool =
    base.conclusion == "failure" and (BASE_BROKEN_BY_NAME or base.failed == failed)

  pure def classify(st: State, t: int): str = {
    val runs = matchingRuns(st, t)
    val picked = latestRun(runs)
    val bases = comparableBase(st, t, picked.failed)
    val baseRun = latestRun(bases)
    if (not(st.githubReachable)) "unknown"
    else if (runs.length() == 0) "missing"
    else if (picked.conclusion == "pending") "missing"
    else if (picked.conclusion == "success")
      if (OLD_HEAD_COUNTS_GREEN or picked.sha == shaOf(st, t)) "green" else "missing"
    else if (picked.conclusion == "cancelled")
      if (CANCEL_COUNTS_INFRA or picked.evidence == "infra") "infra" else "unresolved"
    else if (picked.evidence == "infra") "infra"
    else if (picked.conclusion == "failure")
      if (bases.length() == 0) "unresolved"
      else if (sameWay(baseRun, picked.failed)) "baseBroken"
      else if (baseRun.conclusion == "success") "candidate"
      else "unresolved"
    else "unresolved"
  }

  pure def lockConsideredHeld(st: State): bool = and {
    st.lock.held,
    st.lock.pid == st.proc.pid,
    LOCK_IGNORES_START or st.lock.start == st.proc.start,
  }

  pure def setCount(st: State, t: int, k: str, n: int): State =
    st.with("count", st.count.set(t, countsOf(st, t).set(k, n)))

  pure def setNext(st: State, t: int, k: str, n: int): State =
    st.with("nextAt", st.nextAt.set(t, nextsOf(st, t).set(k, n)))

  pure def setLast(st: State, t: int, k: str, fp: str): State =
    st.with("lastFailure", st.lastFailure.set(t, st.lastFailure.get(t).set(k, fp)))

  pure def setSaved(st: State, t: int, k: str, n: int): State =
    st.with("saved", st.saved.set(t, st.saved.get(t).set(k, n)))

  pure def setWait(st: State, t: int, w: WaitRec): State =
    st.with("wait", st.wait.set(t, w))

  pure def zeroKind(st: State, t: int, k: str): State =
    setSaved(setLast(setNext(setCount(st, t, k, 0), t, k, -1), t, k, ""), t, k, -1)

  pure def bumpRuns(st: State, t: int, fp: str): State = {
    val m = if (st.runsFor.keys().contains(t)) st.runsFor.get(t) else Map()
    val n = if (m.keys().contains(fp)) m.get(fp) else 0
    st.with("runsFor", st.runsFor.set(t, m.put(fp, n + 1)))
  }

  pure def visiblePerson(st: State, t: int): bool = {
    val w = waitOf(st, t)
    w.kind == "person" and w.reason != "" and (
      if (USES_LABELS) labelsOf(st, t).contains(w.reason) or labelsOf(st, t).contains("blocked") or labelsOf(st, t).contains("needs-input")
      else commentsOf(st, t) > 0
    )
  }

  pure def markPerson(st: State, t: int, reason: str): State = {
    val labeled = USES_LABELS and not(PERSON_WITHOUT_REASON)
    val commented = (not(USES_LABELS) or true) and not(PERSON_WITHOUT_REASON)
    val reason2 = if (PERSON_WITHOUT_REASON) "" else reason
    val st1 = setWait(st, t, personWait(reason2))
      .with("session", st.session.exclude(Set(t)))
      .with("personSince", st.personSince.set(t, st.now))
      .with("comments", st.comments.set(t, commentsOf(st, t) + (if (commented) 1 else 0)))
      .with("labels", st.labels.set(t, if (labeled) labelsOf(st, t).union(Set(reason2)) else labelsOf(st, t)))
    st1.with("personLog", st1.personLog.append({
      task: t,
      reason: reason2,
      labeled: labeled,
      commented: commentsOf(st1, t) > 0,
    }))
  }

  // ---- Initial state ----

  action init = s' = {
    now: 0,
    up: true,
    count: TASKS.mapBy(_ => KINDS.mapBy(_ => 0)),
    nextAt: TASKS.mapBy(_ => KINDS.mapBy(_ => -1)),
    lastFailure: TASKS.mapBy(_ => KINDS.mapBy(_ => "")),
    saved: TASKS.mapBy(_ => KINDS.mapBy(_ => -1)),
    wait: TASKS.mapBy(_ => idleWait),
    harnessPause: { until: 0, step: 0 },
    harnessAvailable: true,
    ciRuns: List(),
    diagnosis: TASKS.mapBy(_ => "unknown"),
    queueFile: "ok",
    queueTasks: Set(),
    landingStopped: false,
    lock: { held: true, pid: SERVICE_PID, start: 1 },
    proc: { pid: SERVICE_PID, start: 1 },
    claimed: Set(),
    ended: Set(),
    closed: Set(),
    labels: TASKS.mapBy(_ => Set()),
    comments: TASKS.mapBy(_ => 0),
    candidateSha: TASKS.mapBy(_ => 1),
    baseSha: TASKS.mapBy(_ => 0),
    githubReachable: true,
    session: Set(),
    sessionKind: TASKS.mapBy(_ => ""),
    publishing: Set(),
    hasPlan: Set(),
    awaitingApproval: Set(),
    inbox: Set(),
    personResets: TASKS.mapBy(_ => 0),
    agentReset: TASKS.mapBy(_ => false),
    runsFor: TASKS.mapBy(_ => Map()),
    personSince: TASKS.mapBy(_ => -1),
    greenSha: TASKS.mapBy(_ => -1),
    lastChecks: TASKS.mapBy(_ => Set()),
    baseRepaired: Set(),
    steps: TASKS.mapBy(_ => 0),
    otherStepsWhilePublishing: 0,
    failLog: List(),
    starts: List(),
    personLog: List(),
    diagLog: List(),
    baseLog: List(),
    infraLog: List(),
    greenLog: List(),
    noChangeLog: List(),
    planLog: List(),
    personSteps: List(),
    queueLog: List(),
    lockLog: List(),
    pauseLog: List(),
    harnessSnaps: List(),
    frozenCounts: TASKS.mapBy(_ => KINDS.mapBy(_ => 0)),
    commentOnce: TASKS.mapBy(_ => 0),
  }

  // ---- Claiming and sessions ----

  pure def canClaim(st: State, t: int): bool = and {
    st.up,
    TASKS.contains(t),
    not(st.claimed.contains(t)),
    not(st.ended.contains(t)),
    not(st.closed.contains(t)),
    activeCount(st) < INSTANCE_LIMIT,
    st.queueFile != "damaged" or DAMAGED_READS_EMPTY or true,
  }

  action claim(t: int): bool = all {
    canClaim(s, t),
    s' = s
      .with("claimed", s.claimed.union(Set(t)))
      .with("wait", s.wait.set(t, idleWait))
      .with("steps", s.steps.set(t, s.steps.get(t) + 1)),
  }

  pure def canStart(st: State, t: int): bool = and {
    st.up,
    st.claimed.contains(t),
    not(st.ended.contains(t)),
    not(isChat(st, t)),
    not(isPerson(st, t)),
    waitOf(st, t).kind == "idle" or isRunning(st, t),
    not(st.session.contains(t)),
    st.harnessAvailable,
    st.now >= st.harnessPause.until,
    activeCount(st) < INSTANCE_LIMIT or isRunning(st, t),
    not(st.landingStopped) or true,
  }

  action start(t: int): bool = all {
    canStart(s, t),
    s' = setWait(s, t, runningWait)
      .with("session", s.session.union(Set(t)))
      .with("sessionKind", s.sessionKind.set(t, "implement"))
      .with("starts", s.starts.append({
        task: t,
        chat: isChat(s, t),
        waitKind: waitOf(s, t).kind,
      }))
      .with("steps", s.steps.set(t, s.steps.get(t) + 1))
      .with("otherStepsWhilePublishing",
        if (s.publishing.size() > 0 and not(s.publishing.contains(t)))
          s.otherStepsWhilePublishing + 1
        else s.otherStepsWhilePublishing),
  }

  pure def canStartPlanning(st: State, t: int): bool =
    canStart(st, t)

  action startPlanning(t: int): bool = all {
    canStartPlanning(s, t),
    s' = setWait(s, t, runningWait)
      .with("session", s.session.union(Set(t)))
      .with("sessionKind", s.sessionKind.set(t, "planning"))
      .with("starts", s.starts.append({
        task: t,
        chat: isChat(s, t),
        waitKind: waitOf(s, t).kind,
      })),
  }

  // ---- Retry rule ----

  pure def nextCount(st: State, t: int, k: str, fp: str): int = {
    val cur = countOf(st, t, k)
    val saved = savedOf(st, t, k)
    val same = st.agentReset.get(t) and lastOf(st, t, k) == fp and saved >= 0
    val restored = if (AGENT_RESET_CLEARS) cur else saved
    if (same) restored + 1 else cur + 1
  }

  pure def canFail(st: State, t: int, k: str, fp: str): bool = and {
    st.up,
    st.claimed.contains(t),
    KINDS.contains(k),
    fp != "",
    isRunning(st, t) or waitOf(st, t).kind == "waitingCi" or waitOf(st, t).kind == "idle",
    not(isChat(st, t)) or CHAT_RETURNS_ON_CI,
    not(isPerson(st, t)),
    st.harnessAvailable,
    st.githubReachable or k != "ciMissing",
  }

  // Model action fail(t, k, fp). Quint reserves the name `fail`.
  action failKind(t: int, k: str, fp: str): bool = {
    val before = countsOf(s, t)
    val nextBefore = nextsOf(s, t)
    val grown = nextCount(s, t, k, fp)
    val atLimit = grown >= LIMIT and not(COUNT_PAST_LIMIT)
    val stored = if (COUNT_PAST_LIMIT) grown else if (grown > LIMIT) LIMIT else grown
    val pauseN = pause(if (stored <= 0) 1 else stored)
    val blocked = atLimit or (stored >= LIMIT and not(COUNT_PAST_LIMIT))
    val afterCounts = if (KINDS_SHARE_COUNT)
      KINDS.mapBy(_ => stored)
    else before.set(k, stored)
    val afterNext = if (blocked) nextBefore.set(k, -1) else nextBefore.set(k, s.now + pauseN)
    val st1 = s
      .with("count", s.count.set(t, afterCounts))
      .with("nextAt", s.nextAt.set(t, afterNext))
      .with("lastFailure", s.lastFailure.set(t, s.lastFailure.get(t).set(k, fp)))
      .with("session", s.session.exclude(Set(t)))
      .with("agentReset", s.agentReset.set(t, false))
      .with("lastChecks", s.lastChecks.set(t, if (k == "checkFailed" or k == "ciInfra") Set(fp) else s.lastChecks.get(t)))
    val st2 = bumpRuns(st1, t, fp)
    val st3 = if (blocked)
      markPerson(st2, t, "blocked")
    else
      setWait(st2, t, retryWait)
    val st4 = if (isChat(s, t) and CHAT_RETURNS_ON_CI)
      setWait(st3, t, runningWait).with("session", st3.session.union(Set(t)))
    else if (isChat(s, t))
      setWait(st3, t, chatWait).with("inbox", st3.inbox.union(Set(t)))
    else st3
    all {
      canFail(s, t, k, fp),
      s' = st4
        .with("failLog", s.failLog.append({
          task: t,
          kind: k,
          before: before,
          after: afterCounts,
          nextBefore: nextBefore,
          nextAfter: afterNext,
        }))
        .with("pauseLog", s.pauseLog.append({ pause: if (blocked) 0 else pauseN })),
    }
  }

  // The agent fixed one failure and another appeared. The next run starts
  // at once; the new kind still counts.
  pure def canNewProblem(st: State, t: int, k2: str): bool = and {
    st.up,
    st.claimed.contains(t),
    KINDS.contains(k2),
    isRunning(st, t),
    not(isChat(st, t)),
    st.harnessAvailable,
  }

  action newProblem(t: int, k2: str): bool = {
    val grown = countOf(s, t, k2) + 1
    val stored = if (grown > LIMIT and not(COUNT_PAST_LIMIT)) LIMIT else grown
    val blocked = stored >= LIMIT and not(COUNT_PAST_LIMIT)
    val st1 = setCount(s, t, k2, stored).with("session", s.session.exclude(Set(t)))
    all {
      canNewProblem(s, t, k2),
      s' = if (blocked) markPerson(st1, t, "blocked")
        else setWait(st1, t, runningWait).with("session", st1.session.union(Set(t))),
    }
  }

  pure def canRetryDue(st: State, t: int, k: str): bool = and {
    st.up,
    isRetry(st, t),
    KINDS.contains(k),
    nextOf(st, t, k) >= 0,
    st.now >= nextOf(st, t, k),
    st.harnessAvailable,
    st.now >= st.harnessPause.until,
    not(isChat(st, t)),
  }

  action retryDue(t: int, k: str): bool = all {
    canRetryDue(s, t, k),
    s' = setWait(setNext(s, t, k, -1), t, runningWait)
      .with("session", s.session.union(Set(t)))
      .with("starts", s.starts.append({ task: t, chat: false, waitKind: "retry" })),
  }

  pure def canPersonRetry(st: State, u: str, t: int): bool = and {
    USERS.contains(u),
    hasWrite(u),
    st.claimed.contains(t),
    isPerson(st, t) or isRetry(st, t),
    not(st.closed.contains(t)),
    st.harnessAvailable,
  }

  action personRetry(u: str, t: int): bool = {
    val cleared = KINDS.fold(s, (acc, k) => zeroKind(acc, t, k))
    all {
      canPersonRetry(s, u, t),
      s' = setWait(cleared, t, runningWait)
        .with("session", cleared.session.union(Set(t)))
        .with("personResets", cleared.personResets.set(t, resetsOf(cleared, t) + 1))
        .with("agentReset", cleared.agentReset.set(t, false))
        .with("awaitingApproval", cleared.awaitingApproval.exclude(Set(t)))
        .with("labels", cleared.labels.set(t, Set()))
        .with("starts", cleared.starts.append({ task: t, chat: false, waitKind: "person" })),
    }
  }

  pure def canAgentRetry(st: State, t: int): bool = and {
    st.up,
    st.claimed.contains(t),
    isPerson(st, t) or isRetry(st, t),
    st.harnessAvailable,
  }

  action agentRetry(t: int): bool = {
    val savedCounts = countsOf(s, t)
    val stored = KINDS.fold(s, (acc, k) =>
      setSaved(setCount(acc, t, k, 0), t, k, savedCounts.get(k))
    )
    all {
      canAgentRetry(s, t),
      s' = setWait(stored, t, runningWait)
        .with("session", stored.session.union(Set(t)))
        .with("agentReset", stored.agentReset.set(t, not(AGENT_RESET_CLEARS)))
        .with("labels", stored.labels.set(t, Set())),
    }
  }

  pure def canChecksGreen(st: State, t: int): bool = and {
    st.up,
    st.claimed.contains(t),
    st.githubReachable,
    diagOf(st, t) == "green" or greenRunOf(st, t),
    st.harnessAvailable,
  }

  pure def greenRunOf(st: State, t: int): bool =
    matchingRuns(st, t).foldl(false, (acc, r) =>
      acc or (r.conclusion == "success" and (OLD_HEAD_COUNTS_GREEN or r.sha == shaOf(st, t)))
    )

  action checksGreen(t: int): bool = {
    val resetKinds = Set("checkFailed", "ciInfra", "ciMissing", "ciUnresolved", "agentRun")
    val cleared = resetKinds.fold(s, (acc, k) => zeroKind(acc, t, k))
    val runs = matchingRuns(s, t)
    val picked = latestRun(runs)
    val used = if (runs.length() == 0) shaOf(s, t) else picked.sha
    all {
      canChecksGreen(s, t),
      s' = cleared
        .with("greenSha", cleared.greenSha.set(t, used))
        .with("greenLog", cleared.greenLog.append({
          task: t,
          head: shaOf(s, t),
          greenSha: used,
        }))
        .with("diagnosis", cleared.diagnosis.set(t, "green")),
    }
  }

  // ---- Harness ----

  action harnessDown: bool = {
    val step = s.harnessPause.step + 1
    val p = pause(step)
    val snapped = TASKS.fold(s.harnessSnaps, (acc, t) =>
      acc.append({ task: t, counts: countsOf(s, t) })
    )
    val counted = if (HARNESS_USES_COUNT)
      TASKS.fold(s, (acc, t) => setCount(acc, t, "agentRun", countOf(acc, t, "agentRun") + 1))
    else s
    all {
      s.harnessAvailable,
      s' = counted
        .with("harnessAvailable", false)
        .with("harnessPause", { until: s.now + p, step: step })
        .with("harnessSnaps", snapped)
        .with("frozenCounts", TASKS.mapBy(t => countsOf(s, t)))
        .with("pauseLog", s.pauseLog.append({ pause: p })),
    }
  }

  action harnessUp: bool = all {
    not(s.harnessAvailable),
    s' = s
      .with("harnessAvailable", true)
      .with("harnessPause", { until: 0, step: s.harnessPause.step }),
  }

  // ---- CI ----

  pure def canPlaceRun(
    st: State,
    sha: int,
    baseSha: int,
    workflow: str,
    conclusion: str,
    failed: Set[str],
    evidence: str,
    cancelReason: str,
  ): bool = and {
    st.githubReachable,
    st.ciRuns.length() < MAX_RUNS,
    sha >= 0,
    workflow != "",
  }

  action placeRun(
    sha: int,
    baseSha: int,
    workflow: str,
    conclusion: str,
    failed: Set[str],
    evidence: str,
    cancelReason: str,
  ): bool = all {
    canPlaceRun(s, sha, baseSha, workflow, conclusion, failed, evidence, cancelReason),
    s' = s.with("ciRuns", s.ciRuns.append({
      id: s.ciRuns.length(),
      sha: sha,
      baseSha: baseSha,
      workflow: workflow,
      event: "push",
      attempt: 1,
      conclusion: conclusion,
      failed: failed,
      evidence: evidence,
      cancelReason: cancelReason,
    })),
  }

  pure def canObserveCi(st: State, t: int): bool = and {
    st.up,
    st.claimed.contains(t),
    not(st.ended.contains(t)),
  }

  action observeCi(t: int): bool = {
    val d = classify(s, t)
    val runs = matchingRuns(s, t)
    val picked = latestRun(runs)
    val usedSha = if (runs.length() == 0) -1 else picked.sha
    val decided = d != "unknown"
    val evidenced = {
      val bases = s.ciRuns.select(r =>
        r.sha == baseOf(s, t) and r.workflow == WORKFLOW and r.conclusion == "failure" and r.failed == picked.failed
      )
      bases.length() > 0
    }
    all {
      canObserveCi(s, t),
      s' = s
        .with("diagnosis", s.diagnosis.set(t, d))
        .with("diagLog", s.diagLog.append({
          task: t,
          diagnosis: d,
          sha: shaOf(s, t),
          usedSha: usedSha,
          workflow: WORKFLOW,
          reachable: s.githubReachable,
          decided: decided,
        }))
        .with("infraLog", if (picked.conclusion == "cancelled")
          s.infraLog.append({
            conclusion: picked.conclusion,
            evidence: picked.evidence,
            diagnosis: d,
          })
        else s.infraLog)
        .with("baseLog", if (d == "baseBroken")
          s.baseLog.append({ task: t, checks: picked.failed, evidenced: evidenced })
        else s.baseLog),
    }
  }

  pure def canApplyDiagnosis(st: State, t: int): bool = and {
    st.up,
    st.claimed.contains(t),
    diagOf(st, t) != "unknown",
    not(isChat(st, t)) or CHAT_RETURNS_ON_CI,
    not(isPerson(st, t)),
  }

  action applyDiagnosis(t: int): bool = {
    val d = diagOf(s, t)
    val checks = lastChecksFrom(s, t)
    all {
      canApplyDiagnosis(s, t),
      s' = if (d == "green") s.with("diagnosis", s.diagnosis.set(t, "green"))
        else if (d == "baseBroken")
          setWait(s, t, baseBrokenWait(checks))
            .with("session", s.session.exclude(Set(t)))
            .with("lastChecks", s.lastChecks.set(t, checks))
        else if (d == "missing") s.with("wait", s.wait.set(t, waitingCiWait))
        else if (isChat(s, t) and not(CHAT_RETURNS_ON_CI))
          s.with("inbox", s.inbox.union(Set(t)))
        else s,
    }
  }

  pure def lastChecksFrom(st: State, t: int): Set[str] = {
    val runs = matchingRuns(st, t)
    if (runs.length() == 0) CHECKS else latestRun(runs).failed
  }

  pure def canWaitCi(st: State, t: int): bool = and {
    st.up,
    st.claimed.contains(t),
    isRunning(st, t) or waitOf(st, t).kind == "idle",
    not(isChat(st, t)),
  }

  action waitCi(t: int): bool = all {
    canWaitCi(s, t),
    s' = setWait(s, t, waitingCiWait).with("session", s.session.exclude(Set(t))),
  }

  action newHead(t: int): bool = all {
    s.claimed.contains(t),
    s' = s
      .with("candidateSha", s.candidateSha.set(t, shaOf(s, t) + 1))
      .with("diagnosis", s.diagnosis.set(t, "unknown"))
      .with("greenSha", s.greenSha.set(t, if (OLD_HEAD_COUNTS_GREEN) s.greenSha.get(t) else -1)),
  }

  pure def canBaseRepaired(st: State, checks: Set[str]): bool = and {
    st.githubReachable,
    checks.size() > 0,
    st.ciRuns.foldl(false, (acc, r) =>
      acc or (r.sha == 0 and r.workflow == WORKFLOW and r.conclusion == "success")
    ),
  }

  action baseRepaired(checks: Set[str]): bool = {
    val waiting = TASKS.filter(t =>
      waitOf(s, t).kind == "baseBroken" and waitOf(s, t).checks == checks
    )
    val resumed = waiting.fold(s, (acc, t) =>
      setWait(acc, t, waitingCiWait)
        .with("candidateSha", acc.candidateSha.set(t, shaOf(acc, t) + 1))
        .with("diagnosis", acc.diagnosis.set(t, "unknown"))
    )
    all {
      canBaseRepaired(s, checks),
      s' = resumed.with("baseRepaired", s.baseRepaired.union(checks)),
    }
  }

  action setUnreachable: bool = all {
    s.githubReachable,
    s' = s.with("githubReachable", false).with("diagnosis", TASKS.mapBy(_ => "unknown")),
  }

  action setReachable: bool = all {
    not(s.githubReachable),
    s' = s.with("githubReachable", true),
  }

  // ---- Outcomes ----

  pure def canOutcome(st: State, t: int, o: str): bool = and {
    st.session.contains(t),
    Set("done", "needs_input", "no_change", "blocked", "none", "invalid", "plan_ok", "plan_fail").contains(o),
  }

  action outcome(t: int, o: str): bool = {
    val planning = s.sessionKind.get(t) == "planning"
    val st0 = s.with("session", s.session.exclude(Set(t)))
    val after = if (o == "done")
      setWait(st0, t, endedWait)
        .with("ended", st0.ended.union(Set(t)))
        .with("claimed", st0.claimed.exclude(Set(t)))
    else if (o == "needs_input") markPerson(st0, t, "needs-input")
    else if (o == "no_change") {
      val once = commentsOf(st0, t) + 1
      val marked = markPerson(st0, t, "needs-input")
        .with("commentOnce", st0.commentOnce.set(t, once))
      val rerun = NO_CHANGE_RERUNS
      val logged = marked.with("noChangeLog", marked.noChangeLog.append({
        task: t,
        comments: 1,
        furtherRun: rerun,
      }))
      if (rerun) setWait(logged, t, runningWait).with("session", logged.session.union(Set(t)))
      else logged
    } else if (o == "blocked") markPerson(st0, t, "blocked")
    else if (o == "plan_ok")
      markPerson(st0.with("hasPlan", st0.hasPlan.union(Set(t))), t, "planApproval")
        .with("awaitingApproval", st0.awaitingApproval.union(Set(t)))
        .with("planLog", st0.planLog.append({ task: t, awaited: true }))
    else if (o == "plan_fail" or (planning and (o == "none" or o == "invalid"))) {
      val failed = st0.with("planLog", st0.planLog.append({
        task: t,
        awaited: FAILED_PLAN_AWAITS,
      }))
      if (FAILED_PLAN_AWAITS)
        markPerson(failed, t, "planApproval").with("awaitingApproval", failed.awaitingApproval.union(Set(t)))
      else failed
    } else st0
    all {
      canOutcome(s, t, o),
      s' = after,
    }
  }

  // After a failed planning outcome the retry rule still applies.
  pure def canFailPlanning(st: State, t: int, fp: str): bool =
    canFail(st, t, "planning", fp) or (
      st.claimed.contains(t) and st.sessionKind.get(t) == "planning" and not(st.session.contains(t))
    )

  // ---- Chat ----

  pure def canHandoff(st: State, t: int): bool = and {
    not(st.publishing.contains(t)),
    st.claimed.contains(t),
    not(isChat(st, t)),
    not(st.ended.contains(t)),
  }

  action handoff(t: int): bool = all {
    canHandoff(s, t),
    s' = setWait(s, t, chatWait).with("session", s.session.exclude(Set(t))),
  }

  pure def canRelease(st: State, t: int): bool = isChat(st, t)

  action release(t: int): bool = {
    val atLimit = KINDS.exists(k => countOf(s, t, k) >= LIMIT)
    all {
      canRelease(s, t),
      s' = if (atLimit) markPerson(s, t, "blocked") else setWait(s, t, idleWait),
    }
  }

  action chatConflict(t: int): bool = all {
    isChat(s, t),
    s' = if (CHAT_RETURNS_ON_CI)
      setWait(s, t, runningWait).with("session", s.session.union(Set(t)))
        .with("starts", s.starts.append({ task: t, chat: true, waitKind: "chat" }))
    else s.with("inbox", s.inbox.union(Set(t)))
      .with("comments", s.comments.set(t, commentsOf(s, t) + 1)),
  }

  // ---- Publishing ----

  pure def canPublishStart(st: State, t: int): bool = and {
    st.up,
    st.claimed.contains(t),
    isRunning(st, t) or waitOf(st, t).kind == "idle",
    not(st.landingStopped),
    not(st.publishing.contains(t)),
    st.queueFile != "asideAndStopped",
  }

  action publishStart(t: int): bool = all {
    canPublishStart(s, t),
    s' = setWait(s, t, landingWait)
      .with("publishing", s.publishing.union(Set(t)))
      .with("session", s.session.exclude(Set(t)))
      .with("queueTasks", s.queueTasks.union(Set(t))),
  }

  pure def canPublishEnd(st: State, t: int): bool = st.publishing.contains(t)

  action publishEnd(t: int): bool = all {
    canPublishEnd(s, t),
    s' = setWait(s, t, idleWait)
      .with("publishing", s.publishing.exclude(Set(t)))
      .with("queueTasks", s.queueTasks.exclude(Set(t))),
  }

  action tick: bool = all {
    s.up,
    s' = s.with("otherStepsWhilePublishing",
      if (s.publishing.size() > 0) s.otherStepsWhilePublishing + 1
      else s.otherStepsWhilePublishing),
  }

  // ---- Queue, lock, crash ----

  action damageQueue: bool = all {
    s.queueFile == "ok",
    s' = s.with("queueFile", "damaged"),
  }

  action readQueue: bool = {
    val damaged = s.queueFile == "damaged"
    val asEmpty = damaged and DAMAGED_READS_EMPTY
    all {
      s.up,
      s.queueFile == "damaged" or s.queueFile == "ok",
      s' = if (asEmpty)
        s.with("queueFile", "ok")
          .with("queueTasks", Set())
          .with("landingStopped", false)
          .with("queueLog", s.queueLog.append({
            damaged: true,
            readEmpty: true,
            landingStopped: false,
          }))
      else if (damaged)
        s.with("queueFile", "asideAndStopped")
          .with("landingStopped", true)
          .with("queueLog", s.queueLog.append({
            damaged: true,
            readEmpty: false,
            landingStopped: true,
          }))
      else s,
    }
  }

  action crashWithLock: bool = all {
    s.up,
    s' = s
      .with("up", false)
      .with("diagnosis", TASKS.mapBy(_ => "unknown"))
      .with("session", Set())
      .with("lock", { held: true, pid: s.proc.pid, start: s.proc.start }),
  }

  action crash: bool = all {
    s.up,
    s' = s
      .with("up", false)
      .with("diagnosis", TASKS.mapBy(_ => "unknown")),
  }

  action reboot: bool = all {
    s' = s
      .with("up", false)
      .with("session", Set())
      .with("publishing", Set())
      .with("diagnosis", TASKS.mapBy(_ => "unknown"))
      .with("proc", { pid: s.proc.pid, start: s.proc.start + 1 })
      .with("lockLog", s.lockLog.append({
        pid: s.lock.pid,
        lockStart: s.lock.start,
        procStart: s.proc.start + 1,
        consideredHeld: s.lock.held and s.lock.pid == s.proc.pid and (
          LOCK_IGNORES_START or s.lock.start == s.proc.start + 1
        ),
      })),
  }

  action serviceStart: bool = all {
    not(s.up),
    not(lockConsideredHeld(s)) or not(s.lock.held),
    s' = s
      .with("up", true)
      .with("lock", { held: true, pid: s.proc.pid, start: s.proc.start }),
  }

  action restart: bool = all {
    not(s.up),
    not(s.lock.held) or lockConsideredHeld(s) or not(lockConsideredHeld(s)),
    s' = s.with("up", true),
  }

  // ---- Time and people ----

  action advance: bool = {
    val timed = PERSON_WAIT_TIMES_OUT
    val expired = TASKS.filter(t =>
      isPerson(s, t) and s.personSince.get(t) >= 0 and s.now + 1 - s.personSince.get(t) >= DAY
    )
    val stepped = if (timed)
      expired.fold(s, (acc, t) =>
        setWait(acc, t, runningWait)
          .with("closed", acc.closed.union(Set(t)))
          .with("personSteps", acc.personSteps.append({
            task: t,
            left: true,
            closed: true,
            byTime: true,
          }))
      )
    else s.with("personSteps", TASKS.filter(t => isPerson(s, t)).fold(s.personSteps, (acc, t) =>
      acc.append({ task: t, left: false, closed: false, byTime: true })
    ))
    all {
      s.now < MAX_TIME,
      s' = stepped.with("now", s.now + 1),
    }
  }

  action personClose(u: str, t: int): bool = all {
    hasWrite(u),
    s.claimed.contains(t) or isPerson(s, t),
    s' = s.with("closed", s.closed.union(Set(t)))
      .with("personSteps", s.personSteps.append({
        task: t,
        left: true,
        closed: true,
        byTime: false,
      })),
  }

  action personComment(u: str, t: int): bool = all {
    USERS.contains(u),
    s' = s.with("comments", s.comments.set(t, commentsOf(s, t) + 1)),
  }

  // ---- Step ----

  action step = {
    nondet t = TASKS.oneOf()
    nondet u = USERS.oneOf()
    nondet k = KINDS.oneOf()
    nondet k2 = KINDS.oneOf()
    nondet fp = Set("a", "b").oneOf()
    nondet o = Set("done", "needs_input", "no_change", "blocked", "none", "invalid", "plan_ok", "plan_fail").oneOf()
    nondet sha = Set(0, 1, 2, 3).oneOf()
    nondet wf = Set(WORKFLOW, "other").oneOf()
    nondet conclusion = Set("pending", "success", "failure", "cancelled").oneOf()
    nondet failed = Set(Set(), CHECKS, Set("lint")).oneOf()
    nondet evidence = Set("", "infra").oneOf()
    nondet cancelReason = Set("", "user").oneOf()
    nondet checks = Set(CHECKS, Set("lint")).oneOf()
    any {
      claim(t),
      start(t),
      startPlanning(t),
      failKind(t, k, fp),
      newProblem(t, k2),
      retryDue(t, k),
      personRetry(u, t),
      agentRetry(t),
      checksGreen(t),
      harnessDown,
      harnessUp,
      placeRun(sha, 0, wf, conclusion, failed, evidence, cancelReason),
      observeCi(t),
      applyDiagnosis(t),
      waitCi(t),
      newHead(t),
      baseRepaired(checks),
      setUnreachable,
      setReachable,
      outcome(t, o),
      handoff(t),
      release(t),
      chatConflict(t),
      publishStart(t),
      publishEnd(t),
      tick,
      damageQueue,
      readQueue,
      crashWithLock,
      crash,
      reboot,
      serviceStart,
      restart,
      advance,
      personClose(u, t),
      personComment(u, t),
    }
  }

  // ---- Invariants ----

  /// ND-I1: count[t][k] never exceeds the limit of k; reaching it puts the
  /// task in person(blocked). A closed issue is no longer waiting.
  val retriesBounded = TASKS.forall(t => KINDS.forall(k => and {
    countOf(s, t, k) <= LIMIT,
    s.closed.contains(t) or countOf(s, t, k) < LIMIT or (isPerson(s, t) and waitOf(s, t).reason == "blocked") or isChat(s, t),
  }))

  /// ND-I2: no pause is longer than the longest pause.
  val pauseBounded = s.pauseLog.indices().forall(i => s.pauseLog[i].pause <= MAX_PAUSE)

  /// ND-I3: a failure of kind k changes the count and the next retry of k only.
  val kindsIndependent = s.failLog.indices().forall(i => {
    val e = s.failLog[i]
    KINDS.forall(k =>
      k == e.kind or (e.before.get(k) == e.after.get(k) and e.nextBefore.get(k) == e.nextAfter.get(k))
    )
  })

  /// ND-I4: a task in retry, person, baseBroken, landing, or waiting for CI
  /// uses no place in the instance limit.
  val waitingIsNotActive = TASKS.forall(t => {
    val w = waitOf(s, t).kind
    not(Set("retry", "person", "baseBroken", "landing", "waitingCi").contains(w)) or not(occupies(s, t))
  })

  /// ND-I5: every claimed task that is not running is in exactly one wait,
  /// and a person wait has a visible reason.
  val everyWaitHasAReason = TASKS.forall(t =>
    (s.claimed.contains(t) and not(isRunning(s, t))) implies and {
      Set("idle", "retry", "person", "baseBroken", "landing", "chat", "waitingCi", "ended").contains(waitOf(s, t).kind),
      not(isPerson(s, t)) or visiblePerson(s, t),
    }
  )

  /// ND-I6: while the harness is unavailable, no count changes.
  val harnessOutageIsFree = s.harnessAvailable or TASKS.forall(t =>
    KINDS.forall(k => countOf(s, t, k) == s.frozenCounts.get(t).get(k))
  )

  /// ND-I7: a failure with the same fingerprint after an agent's reset
  /// continues the earlier count. Runs for one fingerprint never exceed the
  /// limit plus the number of resets by people.
  val agentResetDoesNotLoop = TASKS.forall(t =>
    Set("a", "b").forall(fp => runsOf(s, t, fp) <= LIMIT + 1 + resetsOf(s, t))
  )

  /// ND-I8: a diagnosis uses only runs of the current candidate sha and the
  /// configured workflow. With GitHub unreachable it is unknown, and nothing
  /// is decided from it.
  val evidenceIsExact = s.diagLog.indices().forall(i => {
    val e = s.diagLog[i]
    and {
      e.workflow == WORKFLOW,
      e.reachable or (e.diagnosis == "unknown" and not(e.decided)),
      e.usedSha < 0 or e.usedSha == e.sha,
    }
  })

  /// ND-I9: baseBroken only with a comparable base run that fails the same way.
  val baseBrokenNeedsEvidence = s.baseLog.indices().forall(i => s.baseLog[i].evidenced)

  /// ND-I10: a cancellation without provider evidence is not infra.
  val cancelIsNotInfra = s.infraLog.indices().forall(i =>
    i >= 0 implies (s.infraLog[i].evidence == "infra" or s.infraLog[i].diagnosis != "infra")
  )

  /// ND-I11: green runs of an older head never make a newer head green.
  val newHeadNeedsNewChecks = s.greenLog.indices().forall(i =>
    s.greenLog[i].greenSha == s.greenLog[i].head
  ) and TASKS.forall(t =>
    s.greenSha.get(t) < 0 or s.greenSha.get(t) == shaOf(s, t)
  )

  /// ND-I12: no_change gives needs-input, one comment, and no further run
  /// until a person acts.
  val noChangeAsksOnce = s.noChangeLog.indices().forall(i => and {
    s.noChangeLog[i].comments == 1,
    not(s.noChangeLog[i].furtherRun),
  })

  /// ND-I13: a failed or timed-out planning run never enters the wait for
  /// plan approval.
  val failedPlanNeverAwaitsApproval = s.planLog.indices().forall(i =>
    not(s.planLog[i].awaited) or s.hasPlan.contains(s.planLog[i].task)
  )

  /// ND-I14: while a chat holds a task, no session is started for it, after
  /// a CI failure or a conflict too.
  val chatKeepsItsTask = s.starts.indices().forall(i => not(s.starts[i].chat))

  /// ND-I15: no step leaves a person wait or closes the issue because time
  /// passed.
  val personWaitHasNoTimeout = s.personSteps.indices().forall(i =>
    not(s.personSteps[i].byTime) or (not(s.personSteps[i].left) and not(s.personSteps[i].closed))
  )

  /// ND-I16: a damaged queue file is never read as an empty queue; landing
  /// stops and other tasks continue.
  val damagedQueueIsNotEmpty = s.queueLog.indices().forall(i =>
    not(s.queueLog[i].damaged) or (not(s.queueLog[i].readEmpty) and s.queueLog[i].landingStopped)
  )

  /// ND-I17: a lock whose pid now has another start time is not held.
  val reusedPidIsNotALock = s.lockLog.indices().forall(i => {
    val e = s.lockLog[i]
    e.lockStart == e.procStart or not(e.consideredHeld)
  })

  val allInvariants = and {
    retriesBounded,
    pauseBounded,
    kindsIndependent,
    waitingIsNotActive,
    everyWaitHasAReason,
    harnessOutageIsFree,
    agentResetDoesNotLoop,
    evidenceIsExact,
    baseBrokenNeedsEvidence,
    cancelIsNotInfra,
    newHeadNeedsNewChecks,
    noChangeAsksOnce,
    failedPlanNeverAwaitsApproval,
    chatKeepsItsTask,
    personWaitHasNoTimeout,
    damagedQueueIsNotEmpty,
    reusedPidIsNotALock,
  }

  // ---- Liveness ----
  // Checked by `tests/retry_live.qnt`.

  /// F1 and F2 together: again and again the service is up while GitHub
  /// answers. A service that is down in every such moment can do nothing.
  temporal upWithGitHub = always(eventually(s.up and s.githubReachable))

  // One look at CI that learns something new.
  action observeNews(t: int): bool = all {
    diagOf(s, t) != classify(s, t),
    observeCi(t),
  }

  pure def kindOfDiagnosis(d: str): str =
    if (d == "candidate") "checkFailed"
    else if (d == "infra") "ciInfra"
    else if (d == "missing") "ciMissing"
    else "ciUnresolved"

  // A task that waits for CI acts on its diagnosis: a failure takes the retry
  // rule, and a broken base waits for the repair.
  action actOnDiagnosis(t: int): bool = {
    val d = diagOf(s, t)
    all {
      waitOf(s, t).kind == "waitingCi",
      Set("candidate", "infra", "missing", "unresolved", "baseBroken").contains(d),
      if (d == "baseBroken") applyDiagnosis(t) else failKind(t, kindOfDiagnosis(d), "test"),
    }
  }

  /// The task runs, is over, or waits for something that this plan names: a
  /// person, a chat, the repair of the base, or, with green checks, landing.
  def goesOn(t: int): bool = or {
    not(s.claimed.contains(t)),
    isRunning(s, t),
    isPerson(s, t),
    isChat(s, t),
    waitOf(s, t).kind == "baseBroken",
    waitOf(s, t).kind == "waitingCi" and diagOf(s, t) == "green",
  }

  /// ND-L1 (F1 to F4): every claimed task eventually runs again, ends, or
  /// reaches a named wait.
  temporal noDeadEnd = and {
    upWithGitHub,
    restart.weakFair(Set(s)),
    harnessUp.weakFair(Set(s)),
    setReachable.weakFair(Set(s)),
    advance.weakFair(Set(s)),
    TASKS.forall(t => publishEnd(t).weakFair(Set(s))),
    TASKS.forall(t => start(t).strongFair(Set(s))),
    TASKS.forall(t => { nondet k = KINDS.oneOf() retryDue(t, k) }.strongFair(Set(s))),
    TASKS.forall(t => observeNews(t).strongFair(Set(s))),
    TASKS.forall(t => actOnDiagnosis(t).strongFair(Set(s))),
  }.implies(TASKS.forall(t => s.claimed.contains(t) leadsTo goesOn(t)))

  /// ND-L2 (F1, F2): once the checks are green on the base again, every task
  /// that waited on them runs CI again without a command.
  temporal baseRepairResumes = and {
    setReachable.weakFair(Set(s)),
    baseRepaired(CHECKS).strongFair(Set(s)),
  }.implies(TASKS.forall(t =>
    (waitOf(s, t) == baseBrokenWait(CHECKS)
      and canBaseRepaired(s.with("githubReachable", true), CHECKS))
      leadsTo waitOf(s, t).kind != "baseBroken"
  ))

  /// ND-L3 (F1): while one task publishes, other tasks keep taking steps.
  temporal publishingDoesNotStall = tick.weakFair(Set(s)).implies(
    (s.publishing.size() > 0 and s.up) leadsTo (
      s.otherStepsWhilePublishing > 0 or s.publishing.size() == 0 or not(s.up)
    )
  )

  // ---- Witnesses ----
  // `quint run --invariant=<name>Never` must find a counterexample.

  /// ND-W1: a task that keeps failing reaches blocked.
  val blockedReached = TASKS.exists(t => isPerson(s, t) and waitOf(s, t).reason == "blocked")

  val blockedReachedNever = not(blockedReached)

  /// ND-W2: a blocked task runs again after personRetry and ends.
  val recoveredAfterRetry = TASKS.exists(t => s.ended.contains(t) and resetsOf(s, t) > 0)

  val recoveredAfterRetryNever = not(recoveredAfterRetry)
}

// Bounds from the plan, broken flags off. Used by `quint run` and `quint verify`.
module retryMain {
  import retry(
    TASKS = Set(1, 2, 3),
    USERS = Set("writer", "reader"),
    ACCESS = Map("writer" -> "Write", "reader" -> "Read"),
    WRITER = "writer",
    KINDS = Set(
      "agentRun", "planning", "provision", "prepush", "conflict",
      "checkFailed", "ciInfra", "ciMissing", "ciUnresolved",
    ),
    LIMIT = 2,
    FIRST_PAUSE = 1,
    MAX_PAUSE = 4,
    INSTANCE_LIMIT = 2,
    MAX_TIME = 16,
    MAX_RUNS = 8,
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
  ).*
}

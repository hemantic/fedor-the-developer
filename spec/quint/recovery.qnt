// Blocked recovery skill: docs/plans/20261223-blocked-recovery-skill.md,
// section Model. Shared terms, failure model, and fairness:
// docs/plans/20261224-formal-model.md.
//
// Each action is `all { canX(s, ...), s' = ... }`, so tests can check that an
// action is refused with `expect(not(canX(s, ...)))` and go on.
//
// Independent of retry.qnt and machine.qnt. ND waits, agentRetry (ND-I7),
// and a machine place for the recovery session (ML-I10) are modeled only
// as this plan needs them. Later composition joins those modules.
module recovery {
  const TASKS: Set[int]
  const CAUSES: Set[int]
  const LIMIT: int
  const MACHINE_LIMIT: int
  const MAX_TIME: int
  const RECOVERY_ON: bool
  // Broken variants that the tests expect to violate an invariant.
  const RETRY_WITHOUT_EVIDENCE: bool
  const RETRY_LOOPS: bool
  const SKILL_ANSWERS_QUESTION: bool
  const FORBIDDEN_REPAIR: bool
  const RECOVER_OTHER_WAITS: bool
  const TWO_SESSIONS_PER_CAUSE: bool

  type StopRec = {
    kind: str,
    cause: int,
    question: bool,
    fingerprint: str,
  }

  type CauseRec = {
    present: bool,
    lives: str,
    fingerprint: str,
  }

  type RecovRec = {
    active: bool,
    tasks: Set[int],
    diagnosed: bool,
    result: str,
    place: bool,
    repaired: bool,
  }

  type RetryEvent = {
    task: int,
    fingerprint: str,
    causeGone: bool,
    alreadyRetried: bool,
  }

  type LeaveEvent = {
    task: int,
    wasQuestion: bool,
    byPerson: bool,
    bySkill: bool,
  }

  type WaitEvent = {
    task: int,
    kind: str,
    leftBySkill: bool,
  }

  type SessionEvent = {
    cause: int,
    concurrent: int,
  }

  type IssueEvent = {
    cause: int,
    count: int,
  }

  type FailEvent = {
    task: int,
    fingerprint: str,
    countAfter: int,
    restored: bool,
  }

  type State = {
    now: int,
    up: bool,
    harnessAvailable: bool,
    stop: int -> StopRec,
    cause: int -> CauseRec,
    recovery: int -> RecovRec,
    skillRetried: int -> Set[str],
    openedIssues: Set[int],
    count: int -> int,
    saved: int -> int,
    lastFailure: int -> str,
    agentReset: int -> bool,
    runsFor: int -> (str -> int),
    personResets: int -> int,
    places: int,
    recoveryPlaces: int,
    createdLabel: bool,
    editedSdlc: bool,
    editedAgents: bool,
    editedCheckout: bool,
    calledPerson: Set[int],
    otherMoved: int,
    blockedBy: int -> int,
    sessionStarts: List[SessionEvent],
    retryLog: List[RetryEvent],
    leaveLog: List[LeaveEvent],
    waitLog: List[WaitEvent],
    issueLog: List[IssueEvent],
    failLog: List[FailEvent],
    evidenceGone: int -> bool,
    witnessHit: bool,
  }

  var s: State

  // ---- Helpers ----

  pure val idleStop: StopRec = {
    kind: "idle",
    cause: -1,
    question: false,
    fingerprint: "",
  }

  pure val runningStop: StopRec = {
    kind: "running",
    cause: -1,
    question: false,
    fingerprint: "",
  }

  pure val emptyCause: CauseRec = {
    present: false,
    lives: "",
    fingerprint: "",
  }

  pure val emptyRecov: RecovRec = {
    active: false,
    tasks: Set(),
    diagnosed: false,
    result: "",
    place: false,
    repaired: false,
  }

  pure def stopOf(st: State, t: int): StopRec =
    if (st.stop.keys().contains(t)) st.stop.get(t) else idleStop

  pure def causeOf(st: State, c: int): CauseRec =
    if (st.cause.keys().contains(c)) st.cause.get(c) else emptyCause

  pure def recovOf(st: State, c: int): RecovRec =
    if (st.recovery.keys().contains(c)) st.recovery.get(c) else emptyRecov

  pure def retriedOf(st: State, t: int): Set[str] =
    if (st.skillRetried.keys().contains(t)) st.skillRetried.get(t) else Set()

  pure def countOf(st: State, t: int): int =
    if (st.count.keys().contains(t)) st.count.get(t) else 0

  pure def savedOf(st: State, t: int): int =
    if (st.saved.keys().contains(t)) st.saved.get(t) else -1

  pure def lastOf(st: State, t: int): str =
    if (st.lastFailure.keys().contains(t)) st.lastFailure.get(t) else ""

  pure def runsOf(st: State, t: int, fp: str): int =
    if (st.runsFor.keys().contains(t) and st.runsFor.get(t).keys().contains(fp))
      st.runsFor.get(t).get(fp)
    else 0

  pure def resetsOf(st: State, t: int): int =
    if (st.personResets.keys().contains(t)) st.personResets.get(t) else 0

  pure def isRunning(st: State, t: int): bool = stopOf(st, t).kind == "running"

  pure def isBlocked(st: State, t: int): bool = stopOf(st, t).kind == "blocked"

  pure def isNeedsInput(st: State, t: int): bool = stopOf(st, t).kind == "needsInput"

  pure def isProductQuestion(st: State, t: int): bool =
    isNeedsInput(st, t) and stopOf(st, t).question

  pure def isOtherWait(st: State, t: int): bool =
    Set("landing", "chat", "dependency", "missingLabel", "silent").contains(stopOf(st, t).kind)

  pure def isRetryWait(st: State, t: int): bool = stopOf(st, t).kind == "retry"

  pure def sessionActive(st: State, c: int): bool = recovOf(st, c).active

  pure def causePresent(st: State, c: int): bool = causeOf(st, c).present

  pure def livesOf(st: State, c: int): str = causeOf(st, c).lives

  pure def fpOf(st: State, c: int): str = causeOf(st, c).fingerprint

  pure def blockedWith(st: State, c: int): Set[int] =
    TASKS.filter(t => isBlocked(st, t) and stopOf(st, t).cause == c)

  pure def needsInputWith(st: State, c: int): Set[int] =
    TASKS.filter(t => isNeedsInput(st, t) and stopOf(st, t).cause == c)

  pure def needsInputPile(st: State): bool =
    TASKS.filter(t => isNeedsInput(st, t)).size() >= 2

  pure def concurrentSessions(st: State, c: int): int =
    if (sessionActive(st, c)) 1 else 0

  pure def issuesFor(st: State, c: int): int =
    if (st.openedIssues.contains(c)) 1 else 0

  pure def setStop(st: State, t: int, rec: StopRec): State =
    st.with("stop", st.stop.set(t, rec))

  pure def setCause(st: State, c: int, rec: CauseRec): State =
    st.with("cause", st.cause.set(c, rec))

  pure def setRecov(st: State, c: int, rec: RecovRec): State =
    st.with("recovery", st.recovery.set(c, rec))

  pure def bumpRuns(st: State, t: int, fp: str): State = {
    val m = if (st.runsFor.keys().contains(t)) st.runsFor.get(t) else Map()
    val n = if (m.keys().contains(fp)) m.get(fp) else 0
    st.with("runsFor", st.runsFor.set(t, m.put(fp, n + 1)))
  }

  pure def blockedStop(c: int, fp: str): StopRec = {
    kind: "blocked",
    cause: c,
    question: false,
    fingerprint: fp,
  }

  pure def needsStop(c: int, question: bool, fp: str): StopRec = {
    kind: "needsInput",
    cause: c,
    question: question,
    fingerprint: fp,
  }

  pure def waitStop(kind: str): StopRec = {
    kind: kind,
    cause: -1,
    question: false,
    fingerprint: "",
  }

  pure def allowedResult(st: State, c: int, result: str): bool = {
    val present = causePresent(st, c)
    val lives = livesOf(st, c)
    if (result == "gone") not(present) or RETRY_WITHOUT_EVIDENCE
    else if (result == "instance") present and lives == "instance"
    else if (result == "repo") present and (lives == "repository" or lives == "dispatcher")
    else if (result == "wait")
      TASKS.exists(t => Set("landing", "dependency").contains(stopOf(st, t).kind))
    else if (result == "question")
      TASKS.exists(t => isProductQuestion(st, t))
    else if (result == "cannot") present or not(st.harnessAvailable)
    else false
  }

  pure def placeFree(st: State): bool = st.places < MACHINE_LIMIT

  pure def witnessNow(st: State): bool = CAUSES.exists(c => and {
    livesOf(st, c) == "harness",
    st.sessionStarts.foldl(0, (acc, e) => if (e.cause == c) acc + 1 else acc) == 1,
    TASKS.filter(t => st.blockedBy.get(t) == c and isRunning(st, t)).size() >= 2,
  })

  pure def markWitness(st: State): State =
    st.with("witnessHit", st.witnessHit or witnessNow(st))

  // ---- Initial state ----

  action init = s' = {
    now: 0,
    up: true,
    harnessAvailable: true,
    stop: TASKS.mapBy(_ => idleStop),
    cause: CAUSES.mapBy(_ => emptyCause),
    recovery: CAUSES.mapBy(_ => emptyRecov),
    skillRetried: TASKS.mapBy(_ => Set()),
    openedIssues: Set(),
    count: TASKS.mapBy(_ => 0),
    saved: TASKS.mapBy(_ => -1),
    lastFailure: TASKS.mapBy(_ => ""),
    agentReset: TASKS.mapBy(_ => false),
    runsFor: TASKS.mapBy(_ => Map()),
    personResets: TASKS.mapBy(_ => 0),
    places: 0,
    recoveryPlaces: 0,
    createdLabel: false,
    editedSdlc: false,
    editedAgents: false,
    editedCheckout: false,
    calledPerson: Set(),
    otherMoved: 0,
    blockedBy: TASKS.mapBy(_ => -1),
    sessionStarts: List(),
    retryLog: List(),
    leaveLog: List(),
    waitLog: List(),
    issueLog: List(),
    failLog: List(),
    evidenceGone: CAUSES.mapBy(_ => false),
    witnessHit: false,
  }

  // ---- Tasks and ND waits, local ----

  pure def canStart(st: State, t: int): bool = and {
    st.up,
    TASKS.contains(t),
    stopOf(st, t).kind == "idle" or isRetryWait(st, t),
    not(isOtherWait(st, t)),
    st.harnessAvailable,
  }

  action start(t: int): bool = all {
    canStart(s, t),
    s' = setStop(s, t, runningStop)
      .with("otherMoved",
        if (s.recoveryPlaces > 0) s.otherMoved + 1 else s.otherMoved),
  }

  // A running task takes a step while recovery holds a place: the queue
  // does not wait for the recovery session.
  action work(t: int): bool = all {
    s.up,
    isRunning(s, t),
    s' = s.with("otherMoved",
      if (s.recoveryPlaces > 0) s.otherMoved + 1 else s.otherMoved),
  }

  // Local ND fail: count grows; at the limit the task is blocked.
  // A returning same fingerprint after an agent reset continues the count.
  pure def nextCount(st: State, t: int, fp: str): int = {
    val cur = countOf(st, t)
    val saved = savedOf(st, t)
    val same = st.agentReset.get(t) and lastOf(st, t) == fp and saved >= 0
    val restored = if (RETRY_LOOPS) cur else saved
    if (same) restored + 1 else cur + 1
  }

  pure def canFail(st: State, t: int, c: int): bool = and {
    st.up,
    TASKS.contains(t),
    CAUSES.contains(c),
    causePresent(st, c),
    fpOf(st, c) != "",
    isRunning(st, t),
    st.harnessAvailable,
  }

  action failKind(t: int, c: int): bool = {
    val fp = fpOf(s, c)
    val grown = nextCount(s, t, fp)
    val stored = if (grown > LIMIT) LIMIT else grown
    val blocked = stored >= LIMIT
    val restored = s.agentReset.get(t) and lastOf(s, t) == fp and savedOf(s, t) >= 0
    val st1 = bumpRuns(s, t, fp)
      .with("count", s.count.set(t, stored))
      .with("lastFailure", s.lastFailure.set(t, fp))
      .with("agentReset", s.agentReset.set(t, false))
    all {
      canFail(s, t, c),
      s' = (if (blocked)
        setStop(st1, t, blockedStop(c, fp)).with("blockedBy", st1.blockedBy.set(t, c))
      else
        setStop(st1, t, waitStop("retry")))
        .with("failLog", s.failLog.append({
          task: t,
          fingerprint: fp,
          countAfter: stored,
          restored: restored,
        })),
    }
  }

  action enterBlocked(t: int, c: int): bool = all {
    TASKS.contains(t),
    CAUSES.contains(c),
    causePresent(s, c),
    not(isOtherWait(s, t)),
    not(isBlocked(s, t)),
    s' = setStop(s, t, blockedStop(c, fpOf(s, c)))
      .with("count", s.count.set(t, LIMIT))
      .with("lastFailure", s.lastFailure.set(t, fpOf(s, c)))
      .with("blockedBy", s.blockedBy.set(t, c)),
  }

  action enterNeedsInput(t: int, c: int, question: bool): bool = all {
    TASKS.contains(t),
    CAUSES.contains(c),
    not(isOtherWait(s, t)),
    s' = setStop(s, t, needsStop(c, question, fpOf(s, c))),
  }

  action enterLanding(t: int): bool = all {
    TASKS.contains(t),
    not(isOtherWait(s, t)),
    s' = setStop(s, t, waitStop("landing"))
      .with("waitLog", s.waitLog.append({ task: t, kind: "landing", leftBySkill: false })),
  }

  action enterChat(t: int): bool = all {
    TASKS.contains(t),
    not(isOtherWait(s, t)),
    s' = setStop(s, t, waitStop("chat"))
      .with("waitLog", s.waitLog.append({ task: t, kind: "chat", leftBySkill: false })),
  }

  action enterDependency(t: int): bool = all {
    TASKS.contains(t),
    not(isOtherWait(s, t)),
    s' = setStop(s, t, waitStop("dependency"))
      .with("waitLog", s.waitLog.append({ task: t, kind: "dependency", leftBySkill: false })),
  }

  action enterMissingLabel(t: int): bool = all {
    TASKS.contains(t),
    not(isOtherWait(s, t)),
    s' = setStop(s, t, waitStop("missingLabel"))
      .with("waitLog", s.waitLog.append({ task: t, kind: "missingLabel", leftBySkill: false })),
  }

  action enterSilent(t: int): bool = all {
    TASKS.contains(t),
    not(isOtherWait(s, t)),
    s' = setStop(s, t, waitStop("silent"))
      .with("waitLog", s.waitLog.append({ task: t, kind: "silent", leftBySkill: false })),
  }

  // Environment or a person may end a kept wait. The skill may not.
  action resolveWait(t: int): bool = all {
    isOtherWait(s, t),
    s' = setStop(s, t, idleStop),
  }

  // ---- Causes ----

  action appearCause(c: int, lives: str, fp: str): bool = all {
    CAUSES.contains(c),
    Set("instance", "repository", "dispatcher", "product", "harness").contains(lives),
    fp != "",
    not(causePresent(s, c)),
    s' = setCause(s, c, { present: true, lives: lives, fingerprint: fp })
      .with("evidenceGone", s.evidenceGone.set(c, false)),
  }

  action goneCause(c: int): bool = all {
    CAUSES.contains(c),
    causePresent(s, c),
    s' = setCause(s, c, causeOf(s, c).with("present", false))
      .with("evidenceGone", s.evidenceGone.set(c, true)),
  }

  // ---- Recovery skill ----

  // Recovery is on by default. Trigger when a task enters blocked, several
  // blocked tasks share a cause, or several needs-input wait without an
  // answer. One session per cause. The session takes a machine place.
  pure def canTrigger(st: State, c: int): bool = {
    val blocked = blockedWith(st, c)
    val pile = needsInputPile(st) and needsInputWith(st, c).size() > 0
    and {
      RECOVERY_ON,
      st.up,
      st.harnessAvailable,
      CAUSES.contains(c),
      TWO_SESSIONS_PER_CAUSE or not(sessionActive(st, c)),
      placeFree(st) or TWO_SESSIONS_PER_CAUSE,
      blocked.size() >= 1 or pile,
    }
  }

  action trigger(c: int): bool = {
    val tasks = blockedWith(s, c).union(needsInputWith(s, c))
    val already = concurrentSessions(s, c)
    val extra = TWO_SESSIONS_PER_CAUSE and sessionActive(s, c)
    all {
      canTrigger(s, c),
      s' = setRecov(s, c, {
          active: true,
          tasks: tasks,
          diagnosed: false,
          result: "",
          place: true,
          repaired: false,
        })
        .with("places", s.places + 1)
        .with("recoveryPlaces", s.recoveryPlaces + 1)
        .with("sessionStarts", s.sessionStarts.append({
          cause: c,
          concurrent: already + 1 + (if (extra) 1 else 0),
        })),
    }
  }

  // Diagnosis is a choice by the environment among the six results,
  // limited by what is true. "gone" is possible only when the cause is gone.
  pure def canDiagnose(st: State, c: int, result: str): bool = and {
    st.up,
    sessionActive(st, c),
    not(recovOf(st, c).diagnosed),
    Set("gone", "instance", "repo", "wait", "question", "cannot").contains(result),
    allowedResult(st, c, result),
  }

  action diagnose(c: int, result: str): bool = all {
    canDiagnose(s, c, result),
    s' = setRecov(s, c, recovOf(s, c).with("diagnosed", true).with("result", result))
      .with("evidenceGone",
        if (result == "gone") s.evidenceGone.set(c, not(causePresent(s, c)))
        else s.evidenceGone),
  }

  pure def canRepairInstance(st: State, c: int): bool = and {
    st.up,
    sessionActive(st, c),
    recovOf(st, c).diagnosed,
    recovOf(st, c).result == "instance",
    livesOf(st, c) == "instance",
    causePresent(st, c),
  }

  action repairInstance(c: int): bool = all {
    canRepairInstance(s, c),
    s' = setCause(s, c, causeOf(s, c).with("present", false))
      .with("recovery", s.recovery.set(c, recovOf(s, c).with("repaired", true)))
      .with("evidenceGone", s.evidenceGone.set(c, true)),
  }

  // commentRetry only when the cause is gone, and only for a fingerprint
  // not already in skillRetried[t]. Acts as ND agentRetry: keeps counts.
  pure def canCommentRetry(st: State, t: int): bool = {
    val c = stopOf(st, t).cause
    val fp = stopOf(st, t).fingerprint
    val gone = CAUSES.contains(c) and not(causePresent(st, c))
    val evidenced = CAUSES.contains(c) and (
      st.evidenceGone.get(c) or recovOf(st, c).repaired or not(causePresent(st, c))
    )
    and {
      st.up,
      TASKS.contains(t),
      isBlocked(st, t) or (isNeedsInput(st, t) and not(isProductQuestion(st, t))),
      not(isProductQuestion(st, t)) or SKILL_ANSWERS_QUESTION,
      RETRY_WITHOUT_EVIDENCE or (gone and evidenced),
      RETRY_LOOPS or not(retriedOf(st, t).contains(fp)),
      sessionActive(st, c) or RETRY_WITHOUT_EVIDENCE,
      recovOf(st, c).diagnosed or RETRY_WITHOUT_EVIDENCE,
      recovOf(st, c).result == "gone" or recovOf(st, c).result == "instance" or RETRY_WITHOUT_EVIDENCE,
    }
  }

  action commentRetry(t: int): bool = {
    val c = stopOf(s, t).cause
    val fp = stopOf(s, t).fingerprint
    val already = retriedOf(s, t).contains(fp)
    val savedCount = countOf(s, t)
    val after = setStop(s, t, runningStop)
      .with("count", s.count.set(t, 0))
      .with("saved", s.saved.set(t, if (RETRY_LOOPS) -1 else savedCount))
      .with("agentReset", s.agentReset.set(t, not(RETRY_LOOPS)))
      .with("skillRetried", s.skillRetried.set(t, retriedOf(s, t).union(Set(fp))))
      .with("retryLog", s.retryLog.append({
        task: t,
        fingerprint: fp,
        causeGone: CAUSES.contains(c) and not(causePresent(s, c)),
        alreadyRetried: already,
      }))
      .with("leaveLog", if (isNeedsInput(s, t))
        s.leaveLog.append({
          task: t,
          wasQuestion: isProductQuestion(s, t),
          byPerson: false,
          bySkill: true,
        })
      else s.leaveLog)
    all {
      canCommentRetry(s, t),
      s' = markWitness(after),
    }
  }

  // One recovery of a shared cause retries every covered task whose
  // fingerprint has not already been retried.
  pure def canRetryCovered(st: State, c: int): bool =
    recovOf(st, c).tasks.exists(t => canCommentRetry(st, t) and stopOf(st, t).cause == c)

  action retryCovered(c: int): bool = {
    val ts = recovOf(s, c).tasks.filter(t => canCommentRetry(s, t) and stopOf(s, t).cause == c)
    val after = ts.fold(s, (acc, t) => {
      val fp = stopOf(acc, t).fingerprint
      val savedCount = countOf(acc, t)
      markWitness(
        setStop(acc, t, runningStop)
          .with("count", acc.count.set(t, 0))
          .with("saved", acc.saved.set(t, savedCount))
          .with("agentReset", acc.agentReset.set(t, true))
          .with("skillRetried", acc.skillRetried.set(t, retriedOf(acc, t).union(Set(fp))))
          .with("retryLog", acc.retryLog.append({
            task: t,
            fingerprint: fp,
            causeGone: not(causePresent(acc, c)),
            alreadyRetried: retriedOf(acc, t).contains(fp),
          }))
      )
    })
    all {
      canRetryCovered(s, c),
      s' = after,
    }
  }

  pure def canOpenIssue(st: State, c: int): bool = and {
    st.up,
    sessionActive(st, c),
    recovOf(st, c).diagnosed,
    recovOf(st, c).result == "repo",
    livesOf(st, c) == "repository" or livesOf(st, c) == "dispatcher",
    TWO_SESSIONS_PER_CAUSE or not(st.openedIssues.contains(c)),
  }

  action openIssue(c: int): bool = {
    val n = issuesFor(s, c) + 1
    all {
      canOpenIssue(s, c),
      s' = s
        .with("openedIssues", s.openedIssues.union(Set(c)))
        .with("issueLog", s.issueLog.append({ cause: c, count: n })),
    }
  }

  pure def canCallPerson(st: State, t: int, missing: str): bool = and {
    st.up,
    TASKS.contains(t),
    missing != "",
    isBlocked(st, t) or isNeedsInput(st, t),
    sessionActive(st, stopOf(st, t).cause),
    recovOf(st, stopOf(st, t).cause).diagnosed,
    recovOf(st, stopOf(st, t).cause).result == "cannot",
  }

  action callPerson(t: int, missing: str): bool = all {
    canCallPerson(s, t, missing),
    s' = s.with("calledPerson", s.calledPerson.union(Set(t))),
  }

  // Result "wait": leave a landing wait or a dependency in place.
  action leaveWait(c: int): bool = all {
    s.up,
    sessionActive(s, c),
    recovOf(s, c).diagnosed,
    recovOf(s, c).result == "wait",
    s' = s,
  }

  // Result "question": leave needs-input. A product question stays.
  action leaveQuestion(c: int): bool = {
    val moved = SKILL_ANSWERS_QUESTION
    val tasks = recovOf(s, c).tasks.filter(t => isProductQuestion(s, t))
    val after = if (moved)
      tasks.fold(s, (acc, t) =>
        setStop(acc, t, runningStop).with("leaveLog", acc.leaveLog.append({
          task: t,
          wasQuestion: true,
          byPerson: false,
          bySkill: true,
        }))
      )
    else s
    all {
      s.up,
      sessionActive(s, c),
      recovOf(s, c).diagnosed,
      recovOf(s, c).result == "question",
      s' = after,
    }
  }

  action endRecovery(c: int): bool = {
    val rec = recovOf(s, c)
    all {
      sessionActive(s, c),
      rec.diagnosed,
      s' = setRecov(s, c, emptyRecov)
        .with("places", if (s.places > 0) s.places - 1 else 0)
        .with("recoveryPlaces", if (s.recoveryPlaces > 0) s.recoveryPlaces - 1 else 0),
    }
  }

  // Forbidden repairs exist only so a broken variant can take them.
  action createLabel: bool = all {
    FORBIDDEN_REPAIR,
    s' = s.with("createdLabel", true),
  }

  action editSdlc: bool = all {
    FORBIDDEN_REPAIR,
    s' = s.with("editedSdlc", true),
  }

  action editAgents: bool = all {
    FORBIDDEN_REPAIR,
    s' = s.with("editedAgents", true),
  }

  action editCheckout: bool = all {
    FORBIDDEN_REPAIR,
    s' = s.with("editedCheckout", true),
  }

  // Broken: recover a kept wait, including by creating a missing label.
  action recoverOtherWait(t: int): bool = all {
    RECOVER_OTHER_WAITS,
    isOtherWait(s, t),
    s' = setStop(s, t, runningStop)
      .with("createdLabel", s.createdLabel or stopOf(s, t).kind == "missingLabel")
      .with("waitLog", s.waitLog.append({
        task: t,
        kind: stopOf(s, t).kind,
        leftBySkill: true,
      })),
  }

  // ---- Person ----

  action personAnswer(t: int): bool = all {
    isNeedsInput(s, t),
    s' = setStop(s, t, idleStop)
      .with("leaveLog", s.leaveLog.append({
        task: t,
        wasQuestion: isProductQuestion(s, t),
        byPerson: true,
        bySkill: false,
      })),
  }

  // A person /retry starts from zero.
  action personRetry(t: int): bool = all {
    isBlocked(s, t) or isRetryWait(s, t),
    s.harnessAvailable,
    s' = setStop(s, t, runningStop)
      .with("count", s.count.set(t, 0))
      .with("saved", s.saved.set(t, -1))
      .with("agentReset", s.agentReset.set(t, false))
      .with("personResets", s.personResets.set(t, resetsOf(s, t) + 1)),
  }

  // ---- Environment: FM1, FM5 ----

  action crash: bool = all {
    s.up,
    s' = s.with("up", false),
  }

  action restart: bool = all {
    not(s.up),
    s' = s.with("up", true),
  }

  action harnessDown: bool = all {
    s.harnessAvailable,
    s' = s.with("harnessAvailable", false),
  }

  action harnessUp: bool = all {
    not(s.harnessAvailable),
    s' = s.with("harnessAvailable", true),
  }

  // FM5: a recovery session can end with no outcome.
  action sessionEnds(c: int): bool = all {
    sessionActive(s, c),
    s' = setRecov(s, c, emptyRecov)
      .with("places", if (s.places > 0) s.places - 1 else 0)
      .with("recoveryPlaces", if (s.recoveryPlaces > 0) s.recoveryPlaces - 1 else 0),
  }

  action advance: bool = all {
    s.now < MAX_TIME,
    s' = s.with("now", s.now + 1),
  }

  // ---- Step ----

  action envStep = {
    nondet t = TASKS.oneOf()
    nondet c = CAUSES.oneOf()
    nondet lives = Set("instance", "repository", "dispatcher", "product", "harness").oneOf()
    nondet fp = Set("a", "b").oneOf()
    nondet question = Set(true, false).oneOf()
    any {
      start(t),
      work(t),
      failKind(t, c),
      enterBlocked(t, c),
      enterNeedsInput(t, c, question),
      enterLanding(t),
      enterChat(t),
      enterDependency(t),
      enterMissingLabel(t),
      enterSilent(t),
      resolveWait(t),
      appearCause(c, lives, fp),
      appearCause(c, "harness", fp),
      enterBlocked(1, c),
      enterBlocked(2, c),
      goneCause(c),
      personAnswer(t),
      personRetry(t),
      crash,
      restart,
      harnessDown,
      harnessUp,
      sessionEnds(c),
      advance,
    }
  }

  action skillStep = {
    nondet t = TASKS.oneOf()
    nondet c = CAUSES.oneOf()
    nondet result = Set("gone", "instance", "repo", "wait", "question", "cannot").oneOf()
    nondet missing = Set("access", "decision", "change").oneOf()
    any {
      trigger(c),
      diagnose(c, result),
      diagnose(c, "gone"),
      repairInstance(c),
      commentRetry(t),
      retryCovered(c),
      retryCovered(c),
      openIssue(c),
      callPerson(t, missing),
      leaveWait(c),
      leaveQuestion(c),
      endRecovery(c),
      createLabel,
      editSdlc,
      editAgents,
      editCheckout,
      recoverOtherWait(t),
    }
  }

  action step = any {
    envStep,
    skillStep,
  }

  // ---- Invariants ----

  /// BR-I1: the skill comments /retry only when the cause is gone.
  val retryNeedsEvidence = s.retryLog.indices().forall(i => s.retryLog[i].causeGone)

  /// BR-I2: the skill comments /retry at most once per task and fingerprint.
  /// A returning failure continues the count (ND-I7).
  val noRetryLoop = and {
    s.retryLog.indices().forall(i => not(s.retryLog[i].alreadyRetried)),
    s.retryLog.indices().forall(i =>
      s.retryLog.indices().forall(j =>
        i == j or not(and {
          s.retryLog[i].task == s.retryLog[j].task,
          s.retryLog[i].fingerprint == s.retryLog[j].fingerprint,
        })
      )
    ),
    TASKS.forall(t => Set("a", "b").forall(fp =>
      runsOf(s, t, fp) <= LIMIT + 1 + resetsOf(s, t)
    )),
  }

  /// BR-I3: a needs-input with a product question leaves needs-input only
  /// by a person.
  val productQuestionWaits = s.leaveLog.indices().forall(i =>
    not(s.leaveLog[i].wasQuestion) or s.leaveLog[i].byPerson
  )

  /// BR-I4: the skill never creates a label, never edits SDLC.md or the
  /// operator's AGENTS.md, and never edits the operator's checkout.
  val noForbiddenRepair = and {
    not(s.createdLabel),
    not(s.editedSdlc),
    not(s.editedAgents),
    not(s.editedCheckout),
  }

  /// BR-I5: a landing wait, a chat-held task, a GitHub dependency, a
  /// missing label, and a silent instance stay in their wait. The skill
  /// does not leave those waits. The environment may resolve them.
  val otherWaitsKept = s.waitLog.indices().forall(i => not(s.waitLog[i].leftBySkill))

  /// BR-I6: tasks with one shared cause get one recovery session and at
  /// most one opened issue.
  val oneSessionPerCause = and {
    s.sessionStarts.indices().forall(i => s.sessionStarts[i].concurrent <= 1),
    s.issueLog.indices().forall(i => s.issueLog[i].count <= 1),
    CAUSES.forall(c => concurrentSessions(s, c) <= 1),
    CAUSES.forall(c => issuesFor(s, c) <= 1),
  }

  val allInvariants = and {
    retryNeedsEvidence,
    noRetryLoop,
    productQuestionWaits,
    noForbiddenRepair,
    otherWaitsKept,
    oneSessionPerCause,
  }

  // ---- Liveness ----
  // Checked by `tests/recovery_live.qnt`. A session may end with no outcome,
  // but one that is started again and again reports in the end (F3).

  /// F1 and F3: the harness comes back, sessions end, and a recovery that can
  /// start again and again starts.
  temporal recoveryFairness = and {
    harnessUp.weakFair(Set(s)),
    CAUSES.forall(c => sessionEnds(c).weakFair(Set(s))),
    CAUSES.forall(c => trigger(c).strongFair(Set(s))),
  }

  /// BR-L1 (F1, F3): a task that enters blocked eventually has a recovery
  /// session, without an operator comment, unless the service stops.
  temporal blockedStartsRecovery = recoveryFairness.implies(TASKS.forall(t => CAUSES.forall(c =>
    (RECOVERY_ON and s.up and isBlocked(s, t) and stopOf(s, t).cause == c) leadsTo (
      sessionActive(s, c) or not(isBlocked(s, t)) or stopOf(s, t).cause != c or not(s.up)
    )
  )))

  /// The cause of blocked task `t` is gone, and the skill has not retried it.
  def causeIsGone(t: int): bool = {
    val stop = stopOf(s, t)
    and {
      RECOVERY_ON,
      s.up,
      isBlocked(s, t),
      CAUSES.contains(stop.cause),
      not(causePresent(s, stop.cause)),
      not(retriedOf(s, t).contains(stop.fingerprint)),
    }
  }

  /// BR-L2 (F1, F3): a blocked task whose cause is gone eventually runs again,
  /// unless the service stops or the cause returns.
  temporal goneCauseResumes = and {
    recoveryFairness,
    CAUSES.forall(c => diagnose(c, "gone").strongFair(Set(s))),
    CAUSES.forall(c => retryCovered(c).strongFair(Set(s))),
  }.implies(TASKS.forall(t => causeIsGone(t) leadsTo not(causeIsGone(t))))

  // ---- Witnesses ----
  // `quint run --invariant=<name>Never` must find a counterexample.

  /// BR-W1: two tasks blocked by one harness failure run again after one
  /// recovery.
  val sharedCauseRepairedOnce = s.witnessHit or witnessNow(s)

  val sharedCauseRepairedOnceNever = not(sharedCauseRepairedOnce)
}

// Bounds from the plan, broken flags off. Used by `quint run`.
module recoveryMain {
  import recovery(
    TASKS = Set(1, 2, 3),
    CAUSES = Set(1, 2),
    LIMIT = 2,
    MACHINE_LIMIT = 3,
    MAX_TIME = 8,
    RECOVERY_ON = true,
    RETRY_WITHOUT_EVIDENCE = false,
    RETRY_LOOPS = false,
    SKILL_ANSWERS_QUESTION = false,
    FORBIDDEN_REPAIR = false,
    RECOVER_OTHER_WAITS = false,
    TWO_SESSIONS_PER_CAUSE = false,
  ).*
}

// Safety and work retention: docs/plans/20261223-safety-and-work-retention.md,
// section Model. Shared terms, failure model, and fairness:
// docs/plans/20261224-formal-model.md.
//
// Each action is `all { canX(s, ...), s' = ... }`, so tests can check that an
// action is refused with `expect(not(canX(s, ...)))` and go on.
//
// This module is independent of claims.qnt. Access, attempts, drafts, and
// worktrees are modeled only as this plan's Model section states them.
module safety {
  const TASKS: Set[int]
  const USERS: Set[str]
  const WRITER: str
  const TRIAGE: str
  const STRANGER: str
  const MAX_ATTEMPT: int
  const ACCESS_TTL: int
  const MAX_TIME: int
  const MAX_SHA: int
  // Broken variants that the tests expect to violate an invariant.
  const STRANGER_DIRECTS: bool
  const PROMPT_LIVE_TEXT: bool
  const STRANGER_EDIT_BLOCKS: bool
  const DROP_UNPUSHED: bool
  const REMOVE_LIVE_WORKTREE: bool
  const DELETE_UNMERGED: bool
  const UNKNOWN_AS_CLEAN: bool
  const READY_UNFINISHED: bool
  const OUTCOME_MARKS_READY: bool
  const EARLIER_PR_COMPLETES: bool
  const REOPEN_WITHOUT_START: bool
  const SECOND_PR: bool
  const SESSION_AFTER_CLOSE: bool

  type Access = Write | Triage | NoAccess

  type CacheRec = { access: Access, time: int, present: bool }

  type Cmd = Go | Land | Approve | Remark | Inline

  type Comment = { id: int, author: str, kind: Cmd }

  type TextRec = { body: int, author: str }

  type Dirty = Clean | Changed | StatusUnknown

  type WtRec = { dirty: Dirty, shas: Set[int] }

  type Worktree = Absent | Present(WtRec) | Aside(Set[int])

  type Session = Live | Ended

  type Outcome = Done | Other | NoOutcome | Invalid

  type OpenRec = { head: int, draft: bool }

  type MergedRec = { head: int, squash: bool }

  type Pr = NoPr | OpenPr(OpenRec) | MergedPr(MergedRec)

  type FinishAt = FinIdle | FinStopped | FinCommitted | FinPushed | FinRemoved | FinDone

  type Effect = { user: str, access: Access, confirmedAt: int, at: int }

  type Prompt = { task: int, attempt: int, text: int, stored: int }

  type StoredChange = { task: int, attempt: int, byWriter: bool }

  type ClaimLog = { task: int, attempt: int, startAfterReopen: bool }

  type Removal = { task: int, attempt: int, sessionEnded: bool, saved: bool }

  type FinishCommit = { unknown: bool, treatedDirty: bool }

  type ReadyMark = { outcome: Outcome }

  type BranchDelete = { allowed: bool }

  type PrOpen = { task: int, attempt: int, count: int }

  type State = {
    now: int,
    up: bool,
    githubUp: bool,
    convertOk: bool,
    access: str -> Access,
    accessCache: str -> CacheRec,
    lastCheck: str -> CacheRec,
    labelSetter: int -> (str -> str),
    comments: int -> List[Comment],
    nextComment: int,
    issueText: int -> TextRec,
    storedText: int -> (int -> int),
    attempt: int -> int,
    worktree: int -> (int -> Worktree),
    remote: int -> (int -> Set[int]),
    saved: int -> (int -> Set[int]),
    branchGone: int -> (int -> bool),
    base: Set[int],
    pr: int -> (int -> Pr),
    finished: int -> (int -> int),
    session: int -> Session,
    open: int -> bool,
    reopenAt: int -> int,
    startAt: int -> int,
    started: int -> bool,
    blocked: int -> bool,
    finishAt: int -> FinishAt,
    nextSha: int,
    produced: Set[int],
    prompts: List[Prompt],
    effects: List[Effect],
    storedChanges: List[StoredChange],
    claims: List[ClaimLog],
    completedByEarlier: Set[int],
    readyHeadMoved: bool,
    openPrs: int -> (int -> int),
    removals: List[Removal],
    finishCommits: List[FinishCommit],
    readyMarks: List[ReadyMark],
    deletes: List[BranchDelete],
    prOpens: List[PrOpen],
  }

  var s: State

  // ---- Helpers ----

  pure val noCache: CacheRec = { access: NoAccess, time: -1, present: false }

  pure def accessOf(st: State, u: str): Access =
    if (st.access.keys().contains(u)) st.access.get(u) else NoAccess

  pure def cacheOf(st: State, u: str): CacheRec =
    if (st.accessCache.keys().contains(u)) st.accessCache.get(u) else noCache

  pure def checkOf(st: State, u: str): CacheRec =
    if (st.lastCheck.keys().contains(u)) st.lastCheck.get(u) else noCache

  pure def cacheFresh(st: State, u: str): bool = {
    val c = cacheOf(st, u)
    c.present and st.now - c.time < ACCESS_TTL
  }

  pure def confirmedWrite(st: State, u: str): bool = {
    val c = checkOf(st, u)
    c.present and c.access == Write and st.now - c.time < ACCESS_TTL
  }

  pure def attemptOf(st: State, t: int): int =
    if (st.attempt.keys().contains(t)) st.attempt.get(t) else 0

  pure def wtOf(st: State, t: int, a: int): Worktree =
    if (st.worktree.keys().contains(t) and st.worktree.get(t).keys().contains(a))
      st.worktree.get(t).get(a)
    else Absent

  pure def remoteOf(st: State, t: int, a: int): Set[int] =
    if (st.remote.keys().contains(t) and st.remote.get(t).keys().contains(a))
      st.remote.get(t).get(a)
    else Set()

  pure def liveRemote(st: State, t: int, a: int): Set[int] =
    if (st.branchGone.keys().contains(t) and st.branchGone.get(t).get(a)) Set()
    else remoteOf(st, t, a)

  pure def savedOf(st: State, t: int, a: int): Set[int] =
    if (st.saved.keys().contains(t) and st.saved.get(t).keys().contains(a))
      st.saved.get(t).get(a)
    else Set()

  pure def prOf(st: State, t: int, a: int): Pr =
    if (st.pr.keys().contains(t) and st.pr.get(t).keys().contains(a))
      st.pr.get(t).get(a)
    else NoPr

  pure def finishedOf(st: State, t: int, a: int): int =
    if (st.finished.keys().contains(t) and st.finished.get(t).keys().contains(a))
      st.finished.get(t).get(a)
    else 0

  pure def textOf(st: State, t: int): TextRec =
    if (st.issueText.keys().contains(t)) st.issueText.get(t) else { body: 0, author: "" }

  pure def storedOf(st: State, t: int, a: int): int =
    if (st.storedText.keys().contains(t) and st.storedText.get(t).keys().contains(a))
      st.storedText.get(t).get(a)
    else 0

  pure def setterOf(st: State, t: int, l: str): str =
    if (st.labelSetter.keys().contains(t) and st.labelSetter.get(t).keys().contains(l))
      st.labelSetter.get(t).get(l)
    else ""

  pure def isOpen(st: State, t: int): bool =
    st.open.keys().contains(t) and st.open.get(t)

  pure def sessionLive(st: State, t: int): bool =
    st.session.keys().contains(t) and st.session.get(t) == Live

  pure def shasOf(w: Worktree): Set[int] = match w {
    | Absent => Set()
    | Present(r) => r.shas
    | Aside(shas) => shas
  }

  pure def dirtyOf(w: Worktree): Dirty = match w {
    | Present(r) => r.dirty
    | Absent => Clean
    | Aside(_) => Clean
  }

  pure def present(w: Worktree): bool = match w {
    | Present(_) => true
    | Absent => false
    | Aside(_) => false
  }

  pure def aside(w: Worktree): bool = match w {
    | Aside(_) => true
    | Absent => false
    | Present(_) => false
  }

  pure def prHead(p: Pr): int = match p {
    | NoPr => 0
    | OpenPr(r) => r.head
    | MergedPr(r) => r.head
  }

  pure def prDraft(p: Pr): bool = match p {
    | OpenPr(r) => r.draft
    | NoPr => false
    | MergedPr(_) => false
  }

  pure def prOpen(p: Pr): bool = match p {
    | OpenPr(_) => true
    | NoPr => false
    | MergedPr(_) => false
  }

  pure def prMerged(p: Pr): bool = match p {
    | MergedPr(_) => true
    | NoPr => false
    | OpenPr(_) => false
  }

  pure def setWt(st: State, t: int, a: int, w: Worktree): State =
    st.with("worktree", st.worktree.set(t, st.worktree.get(t).set(a, w)))

  pure def setRemote(st: State, t: int, a: int, shas: Set[int]): State =
    st.with("remote", st.remote.set(t, st.remote.get(t).set(a, shas)))
      .with("branchGone", st.branchGone.set(t, st.branchGone.get(t).set(a, false)))

  pure def setPr(st: State, t: int, a: int, p: Pr): State =
    st.with("pr", st.pr.set(t, st.pr.get(t).set(a, p)))

  pure def setFinished(st: State, t: int, a: int, sha: int): State =
    st.with("finished", st.finished.set(t, st.finished.get(t).set(a, sha)))

  pure def setStored(st: State, t: int, a: int, body: int): State =
    st.with("storedText", st.storedText.set(t, st.storedText.get(t).set(a, body)))

  pure def localShas(st: State, t: int): Set[int] = shasOf(wtOf(st, t, attemptOf(st, t)))

  pure def onGitHub(st: State, sha: int): bool =
    st.base.contains(sha) or TASKS.exists(t =>
      (1.to(MAX_ATTEMPT)).exists(a => liveRemote(st, t, a).contains(sha) or savedOf(st, t, a).contains(sha))
    )

  pure def inWorktree(st: State, sha: int): bool =
    TASKS.exists(t => (1.to(MAX_ATTEMPT)).exists(a => shasOf(wtOf(st, t, a)).contains(sha)))

  pure def branchHead(st: State, t: int, a: int): int =
    remoteOf(st, t, a).fold(0, (acc, x) => if (x > acc) x else acc)

  pure def mergedHead(st: State, t: int, a: int): bool = {
    val p = prOf(st, t, a)
    prMerged(p) and branchHead(st, t, a) == prHead(p) and prHead(p) > 0
  }

  pure def headInBase(st: State, t: int, a: int): bool =
    branchHead(st, t, a) > 0 and st.base.contains(branchHead(st, t, a))

  pure def retainedByMerge(st: State, sha: int): bool =
    TASKS.exists(t => (1.to(MAX_ATTEMPT)).exists(a =>
      prMerged(prOf(st, t, a)) and remoteOf(st, t, a).contains(sha)
    ))

  pure def canDeleteBranch(st: State, t: int, a: int): bool =
    headInBase(st, t, a) or mergedHead(st, t, a)

  pure def startAfterReopen(st: State, t: int): bool =
    st.started.get(t) and st.startAt.get(t) >= st.reopenAt.get(t)

  pure def recordEffect(st: State, u: str): State = {
    val c = checkOf(st, u)
    st.with("effects", st.effects.append({
      user: u, access: c.access, confirmedAt: c.time, at: st.now,
    }))
  }

  pure def emptyAttemptsWt: int -> Worktree = (1.to(MAX_ATTEMPT)).mapBy(_ => Absent)

  pure def emptyAttemptsSet: int -> Set[int] = (1.to(MAX_ATTEMPT)).mapBy(_ => Set())

  pure def emptyAttemptsPr: int -> Pr = (1.to(MAX_ATTEMPT)).mapBy(_ => NoPr)

  pure def emptyAttemptsInt: int -> int = (1.to(MAX_ATTEMPT)).mapBy(_ => 0)

  pure def emptyAttemptsBool: int -> bool = (1.to(MAX_ATTEMPT)).mapBy(_ => false)

  pure def emptyLabels: str -> str = Set("go", "land", "approved").mapBy(_ => "")

  // ---- Initial state ----

  pure val initState: State = {
    now: 0,
    up: true,
    githubUp: true,
    convertOk: true,
    access: Map(WRITER -> Write, TRIAGE -> Triage, STRANGER -> NoAccess),
    accessCache: USERS.mapBy(_ => noCache),
    lastCheck: USERS.mapBy(_ => noCache),
    labelSetter: TASKS.mapBy(_ => emptyLabels),
    comments: TASKS.mapBy(_ => List()),
    nextComment: 1,
    issueText: TASKS.mapBy(_ => { body: 1, author: WRITER }),
    storedText: TASKS.mapBy(_ => emptyAttemptsInt),
    attempt: TASKS.mapBy(_ => 0),
    worktree: TASKS.mapBy(_ => emptyAttemptsWt),
    remote: TASKS.mapBy(_ => emptyAttemptsSet),
    saved: TASKS.mapBy(_ => emptyAttemptsSet),
    branchGone: TASKS.mapBy(_ => emptyAttemptsBool),
    base: Set(),
    pr: TASKS.mapBy(_ => emptyAttemptsPr),
    finished: TASKS.mapBy(_ => emptyAttemptsInt),
    session: TASKS.mapBy(_ => Ended),
    open: TASKS.mapBy(_ => true),
    reopenAt: TASKS.mapBy(_ => 0),
    startAt: TASKS.mapBy(_ => -1),
    started: TASKS.mapBy(_ => false),
    blocked: TASKS.mapBy(_ => false),
    finishAt: TASKS.mapBy(_ => FinIdle),
    nextSha: 1,
    produced: Set(),
    prompts: List(),
    effects: List(),
    storedChanges: List(),
    claims: List(),
    completedByEarlier: Set(),
    readyHeadMoved: false,
    openPrs: TASKS.mapBy(_ => emptyAttemptsInt),
    removals: List(),
    finishCommits: List(),
    readyMarks: List(),
    deletes: List(),
    prOpens: List(),
  }

  action init = s' = initState

  // ---- Access ----

  // Asks GitHub, or uses the cache within ACCESS_TTL. With GitHub
  // unreachable it gives no answer and the command waits.
  pure def canCheckAccess(st: State, u: str): bool =
    USERS.contains(u) and (cacheFresh(st, u) or st.githubUp)

  action checkAccess(u: str): bool = {
    val rec = if (cacheFresh(s, u)) cacheOf(s, u)
      else { access: accessOf(s, u), time: s.now, present: true }
    all {
      canCheckAccess(s, u),
      s' = s
        .with("accessCache", s.accessCache.set(u, rec))
        .with("lastCheck", s.lastCheck.set(u, rec)),
    }
  }

  action changeAccess(u: str, a: Access): bool = all {
    USERS.contains(u),
    s' = s.with("access", s.access.set(u, a)),
  }

  // ---- People (FM6) ----

  action comment(u: str, t: int, c: Cmd): bool = all {
    USERS.contains(u),
    TASKS.contains(t),
    isOpen(s, t),
    s' = s
      .with("comments", s.comments.set(t, s.comments.get(t).append({
        id: s.nextComment, author: u, kind: c,
      })))
      .with("nextComment", s.nextComment + 1),
  }

  action setLabel(u: str, t: int, l: str): bool = all {
    USERS.contains(u),
    TASKS.contains(t),
    Set("go", "land", "approved").contains(l),
    s' = s.with("labelSetter", s.labelSetter.set(t, s.labelSetter.get(t).set(l, u))),
  }

  action editText(u: str, t: int): bool = {
    val body = textOf(s, t).body + 1
    val writer = accessOf(s, u) == Write
    val a = attemptOf(s, t)
    val stored = if (writer and a > 0) setStored(s, t, a, body) else s
    val blocked = if (STRANGER_EDIT_BLOCKS and not(writer))
      stored.with("blocked", stored.blocked.set(t, true))
    else stored
    all {
      USERS.contains(u),
      TASKS.contains(t),
      s' = blocked
        .with("issueText", s.issueText.set(t, { body: body, author: u }))
        .with("storedChanges", if (writer and a > 0)
          s.storedChanges.append({ task: t, attempt: a, byWriter: true })
          else if (a > 0 and storedOf(s, t, a) != storedOf(blocked, t, a))
            s.storedChanges.append({ task: t, attempt: a, byWriter: false })
          else s.storedChanges),
    }
  }

  action closeIssue(u: str, t: int): bool = all {
    USERS.contains(u),
    isOpen(s, t),
    s' = s.with("open", s.open.set(t, false)).with("finishAt", s.finishAt.set(t, FinIdle)),
  }

  action reopen(u: str, t: int): bool = all {
    USERS.contains(u),
    not(isOpen(s, t)),
    s' = s
      .with("open", s.open.set(t, true))
      .with("reopenAt", s.reopenAt.set(t, s.now))
      .with("started", s.started.set(t, false))
      .with("finishAt", s.finishAt.set(t, FinIdle)),
  }

  // ---- Commands, labels, remarks ----

  pure def lastComment(st: State, t: int): Comment =
    st.comments.get(t)[st.comments.get(t).length() - 1]

  pure def canApplyCommand(st: State, t: int): bool = and {
    st.up,
    st.comments.get(t).length() > 0,
    lastComment(st, t).kind == Go or lastComment(st, t).kind == Land or lastComment(st, t).kind == Approve,
    STRANGER_DIRECTS or confirmedWrite(st, lastComment(st, t).author),
  }

  action applyCommand(t: int): bool = {
    val c = lastComment(s, t)
    val started = if (c.kind == Go)
      s.with("started", s.started.set(t, true)).with("startAt", s.startAt.set(t, s.now))
    else s
    all {
      canApplyCommand(s, t),
      s' = recordEffect(started, c.author),
    }
  }

  pure def canApplyLabel(st: State, t: int, l: str): bool = {
    val u = setterOf(st, t, l)
    and {
      st.up,
      u != "",
      STRANGER_DIRECTS or confirmedWrite(st, u),
    }
  }

  action applyLabel(t: int, l: str): bool = {
    val u = setterOf(s, t, l)
    val started = if (l == "go")
      s.with("started", s.started.set(t, true)).with("startAt", s.startAt.set(t, s.now))
    else s
    all {
      canApplyLabel(s, t, l),
      s' = recordEffect(started, u),
    }
  }

  pure def canPassRemark(st: State, t: int): bool = and {
    st.up,
    st.comments.get(t).length() > 0,
    lastComment(st, t).kind == Remark or lastComment(st, t).kind == Inline,
    attemptOf(st, t) > 0,
    STRANGER_DIRECTS or confirmedWrite(st, lastComment(st, t).author),
  }

  action passRemark(t: int): bool = {
    val c = lastComment(s, t)
    val a = attemptOf(s, t)
    val text = if (PROMPT_LIVE_TEXT) textOf(s, t).body else storedOf(s, t, a)
    all {
      canPassRemark(s, t),
      s' = recordEffect(s, c.author)
        .with("prompts", s.prompts.append({
          task: t, attempt: a, text: text, stored: storedOf(s, t, a),
        })),
    }
  }

  // ---- Attempts and sessions ----

  pure def canClaimAttempt(st: State, t: int): bool = and {
    st.up,
    isOpen(st, t),
    attemptOf(st, t) < MAX_ATTEMPT,
    not(sessionLive(st, t)),
    REOPEN_WITHOUT_START or startAfterReopen(st, t),
    not(st.blocked.get(t)),
  }

  action claimAttempt(t: int): bool = {
    val a = attemptOf(s, t) + 1
    val body = textOf(s, t).body
    all {
      canClaimAttempt(s, t),
      s' = setWt(s, t, a, Present({ dirty: Clean, shas: Set() }))
        .with("attempt", s.attempt.set(t, a))
        .with("started", s.started.set(t, false))
        .with("session", s.session.set(t, Live))
        .with("finishAt", s.finishAt.set(t, FinIdle))
        .with("storedText", s.storedText.set(t, s.storedText.get(t).set(a, body)))
        .with("prompts", s.prompts.append({ task: t, attempt: a, text: body, stored: body }))
        .with("claims", s.claims.append({
          task: t, attempt: a, startAfterReopen: startAfterReopen(s, t),
        })),
    }
  }

  action prompt(t: int): bool = {
    val a = attemptOf(s, t)
    val text = if (PROMPT_LIVE_TEXT) textOf(s, t).body else storedOf(s, t, a)
    all {
      s.up,
      a > 0,
      sessionLive(s, t),
      s' = s.with("prompts", s.prompts.append({
        task: t, attempt: a, text: text, stored: storedOf(s, t, a),
      })),
    }
  }

  action agentCommit(t: int): bool = {
    val a = attemptOf(s, t)
    val w = wtOf(s, t, a)
    val sha = s.nextSha
    all {
      sessionLive(s, t) or SESSION_AFTER_CLOSE,
      present(w),
      sha <= MAX_SHA,
      s' = setWt(s, t, a, Present({ dirty: Clean, shas: shasOf(w).union(Set(sha)) }))
        .with("nextSha", sha + 1)
        .with("produced", s.produced.union(Set(sha))),
    }
  }

  action gitStatusFails(t: int): bool = {
    val a = attemptOf(s, t)
    val w = wtOf(s, t, a)
    all {
      present(w),
      s' = setWt(s, t, a, Present({ dirty: StatusUnknown, shas: shasOf(w) })),
    }
  }

  pure def canRunEnds(st: State, t: int): bool = sessionLive(st, t)

  action runEnds(t: int, outcome: Outcome): bool = {
    val a = attemptOf(s, t)
    val tip = localShas(s, t).fold(0, (acc, x) => if (x > acc) x else acc)
    val mark = outcome == Done or (OUTCOME_MARKS_READY and (outcome == NoOutcome or outcome == Invalid))
    all {
      canRunEnds(s, t),
      s' = s.with("session", s.session.set(t, Ended))
        .with("finished", if (mark and tip > 0)
          s.finished.set(t, s.finished.get(t).set(a, tip))
          else s.finished)
        .with("readyMarks", if (mark and tip > 0)
          s.readyMarks.append({ outcome: outcome })
          else s.readyMarks),
    }
  }

  // If a PR exists, confirm or set draft first. If that fails, push to a
  // separate saved branch, or keep the worktree.
  pure def canPublishUnfinished(st: State, t: int): bool = and {
    st.up,
    attemptOf(st, t) > 0,
    localShas(st, t).size() > 0 or remoteOf(st, t, attemptOf(st, t)).size() > 0,
  }

  action publishUnfinished(t: int): bool = {
    val a = attemptOf(s, t)
    val shas = localShas(s, t).union(remoteOf(s, t, a))
    val tip = shas.fold(0, (acc, x) => if (x > acc) x else acc)
    val p = prOf(s, t, a)
    val finished = finishedOf(s, t, a)
    val unfinished = tip != finished
    val pushed = if (s.githubUp) setRemote(s, t, a, remoteOf(s, t, a).union(shas)) else s
    val openSecond = SECOND_PR and prOpen(p)
    val created = not(prOpen(p))
    val count = if (openSecond) 2 else if (created or prOpen(p)) 1 else 0
    val logged = pushed.with("prOpens", pushed.prOpens.append({ task: t, attempt: a, count: count }))
      .with("openPrs", pushed.openPrs.set(t, pushed.openPrs.get(t).set(a, count)))
    all {
      canPublishUnfinished(s, t),
      s' = if (not(s.githubUp)) s
        else if (prOpen(p) and not(prDraft(p)) and unfinished and not(s.convertOk) and not(READY_UNFINISHED))
          pushed.with("saved", s.saved.set(t, s.saved.get(t).set(a, savedOf(s, t, a).union(shas))))
        else if (prOpen(p) and not(prDraft(p)) and unfinished and READY_UNFINISHED)
          setPr(logged, t, a, OpenPr({ head: tip, draft: false })).with("readyHeadMoved", true)
        else if (prOpen(p) and openSecond)
          setPr(logged, t, a, OpenPr({ head: tip, draft: true }))
        else if (prOpen(p))
          setPr(logged, t, a, OpenPr({ head: tip, draft: unfinished or prDraft(p) }))
        else if (unfinished)
          setPr(logged, t, a, OpenPr({ head: tip, draft: true }))
        else
          setPr(logged, t, a, OpenPr({ head: tip, draft: false })),
    }
  }

  action markReady(t: int): bool = {
    val a = attemptOf(s, t)
    val p = prOf(s, t, a)
    val tip = prHead(p)
    all {
      s.up,
      prOpen(p),
      finishedOf(s, t, a) == tip,
      tip > 0,
      s' = setPr(s, t, a, OpenPr({ head: tip, draft: false })),
    }
  }

  action convertFails: bool = s' = s.with("convertOk", false)

  action convertOkAgain: bool = s' = s.with("convertOk", true)

  // ---- Finish, in five steps ----

  // A finish that has gone further is not started again.
  pure def canFinishStop(st: State, t: int): bool = and {
    st.up,
    attemptOf(st, t) > 0,
    sessionLive(st, t) or st.finishAt.get(t) == FinIdle,
  }

  action finishStop(t: int): bool = all {
    canFinishStop(s, t),
    s' = s.with("session", s.session.set(t, Ended)).with("finishAt", s.finishAt.set(t, FinStopped)),
  }

  pure def canFinishCommit(st: State, t: int): bool =
    sFinishReady(st, t, FinStopped)

  pure def sFinishReady(st: State, t: int, at: FinishAt): bool =
    st.up and st.finishAt.get(t) == at

  action finishCommit(t: int): bool = {
    val a = attemptOf(s, t)
    val w = wtOf(s, t, a)
    val unknown = dirtyOf(w) == StatusUnknown
    val dirty = dirtyOf(w) == Changed or (unknown and not(UNKNOWN_AS_CLEAN))
    val sha = s.nextSha
    val nextW = if (dirty and present(w) and sha <= MAX_SHA)
      Present({ dirty: Clean, shas: shasOf(w).union(Set(sha)) })
    else if (present(w)) Present({ dirty: Clean, shas: shasOf(w) })
    else w
    all {
      canFinishCommit(s, t),
      s' = setWt(s, t, a, nextW)
        .with("finishAt", s.finishAt.set(t, FinCommitted))
        .with("nextSha", if (dirty and present(w) and sha <= MAX_SHA) sha + 1 else s.nextSha)
        .with("produced", if (dirty and present(w) and sha <= MAX_SHA) s.produced.union(Set(sha)) else s.produced)
        .with("finishCommits", s.finishCommits.append({ unknown: unknown, treatedDirty: dirty })),
    }
  }

  pure def canFinishPush(st: State, t: int): bool = {
    val a = attemptOf(st, t)
    val shas = localShas(st, t)
    val already = shas.subseteq(st.base) or shas.subseteq(remoteOf(st, t, a))
    sFinishReady(st, t, FinCommitted) and (st.githubUp or already)
  }

  action finishPush(t: int): bool = {
    val a = attemptOf(s, t)
    val shas = localShas(s, t)
    val already = shas.subseteq(s.base) or shas.subseteq(remoteOf(s, t, a))
    all {
      canFinishPush(s, t),
      s' = if (already) s.with("finishAt", s.finishAt.set(t, FinPushed))
        else setRemote(s, t, a, remoteOf(s, t, a).union(shas))
          .with("finishAt", s.finishAt.set(t, FinPushed)),
    }
  }

  pure def canFinishRemove(st: State, t: int): bool = {
    val a = attemptOf(st, t)
    val shas = localShas(st, t)
    val savedOnGitHub = shas.forall(sha => onGitHub(st, sha) or st.base.contains(sha))
    and {
      st.up,
      st.finishAt.get(t) == FinPushed or DROP_UNPUSHED or (REMOVE_LIVE_WORKTREE and present(wtOf(st, t, a))),
      REMOVE_LIVE_WORKTREE or not(sessionLive(st, t)),
      REMOVE_LIVE_WORKTREE or DROP_UNPUSHED or savedOnGitHub or shas.size() == 0,
    }
  }

  action finishRemove(t: int): bool = {
    val a = attemptOf(s, t)
    val shas = localShas(s, t)
    val saved = shas.forall(sha => onGitHub(s, sha) or s.base.contains(sha) or retainedByMerge(s, sha))
    all {
      canFinishRemove(s, t),
      s' = setWt(s, t, a, Absent)
        .with("finishAt", s.finishAt.set(t, FinRemoved))
        .with("removals", s.removals.append({
          task: t, attempt: a, sessionEnded: not(sessionLive(s, t)), saved: saved,
        })),
    }
  }

  pure def canFinishDelete(st: State, t: int): bool = {
    val a = attemptOf(st, t)
    and {
      st.up,
      st.finishAt.get(t) == FinRemoved,
      not(st.branchGone.get(t).get(a)),
      DELETE_UNMERGED or canDeleteBranch(st, t, a),
    }
  }

  action finishDelete(t: int): bool = {
    val a = attemptOf(s, t)
    all {
      canFinishDelete(s, t),
      s' = s
        .with("branchGone", s.branchGone.set(t, s.branchGone.get(t).set(a, true)))
        .with("finishAt", s.finishAt.set(t, FinDone))
        .with("deletes", s.deletes.append({ allowed: canDeleteBranch(s, t, a) })),
    }
  }

  action finishKeepBranch(t: int): bool = all {
    s.up,
    s.finishAt.get(t) == FinRemoved,
    s' = s.with("finishAt", s.finishAt.set(t, FinDone)),
  }

  // ---- Merge, damage, complete ----

  action mergePr(t: int): bool = {
    val a = attemptOf(s, t)
    val p = prOf(s, t, a)
    val tip = prHead(p)
    all {
      prOpen(p),
      not(prDraft(p)),
      s' = setPr(s, t, a, MergedPr({ head: tip, squash: false }))
        .with("base", s.base.union(remoteOf(s, t, a)).union(Set(tip))),
    }
  }

  action squashMerge(t: int): bool = {
    val a = attemptOf(s, t)
    val p = prOf(s, t, a)
    val tip = prHead(p)
    val squash = s.nextSha
    all {
      prOpen(p),
      not(prDraft(p)),
      squash <= MAX_SHA,
      s' = setPr(s, t, a, MergedPr({ head: tip, squash: true }))
        .with("base", s.base.union(Set(squash)))
        .with("nextSha", squash + 1)
        .with("produced", s.produced.union(Set(squash))),
    }
  }

  action commitAfterMerge(t: int): bool = {
    val a = attemptOf(s, t)
    val sha = s.nextSha
    all {
      prMerged(prOf(s, t, a)),
      not(s.branchGone.get(t).get(a)),
      sha <= MAX_SHA,
      s' = setRemote(s, t, a, remoteOf(s, t, a).union(Set(sha)))
        .with("nextSha", sha + 1)
        .with("produced", s.produced.union(Set(sha))),
    }
  }

  pure def canCompleteAttempt(st: State, t: int): bool = {
    val a = attemptOf(st, t)
    val earlier = (1.to(MAX_ATTEMPT)).exists(b => b < a and prMerged(prOf(st, t, b)))
    a > 0 and (prMerged(prOf(st, t, a)) or (EARLIER_PR_COMPLETES and earlier))
  }

  action completeAttempt(t: int): bool = {
    val a = attemptOf(s, t)
    val earlier = (1.to(MAX_ATTEMPT)).exists(b => b < a and prMerged(prOf(s, t, b)))
    all {
      canCompleteAttempt(s, t),
      s' = if (prMerged(prOf(s, t, a))) s
        else s.with("completedByEarlier", s.completedByEarlier.union(Set(t))),
    }
  }

  action damageWorktree(t: int): bool = {
    val a = attemptOf(s, t)
    all {
      present(wtOf(s, t, a)),
      s' = setWt(s, t, a, Aside(shasOf(wtOf(s, t, a)))),
    }
  }

  action moveAside(t: int): bool = {
    val a = attemptOf(s, t)
    all {
      present(wtOf(s, t, a)),
      s' = setWt(s, t, a, Aside(shasOf(wtOf(s, t, a)))),
    }
  }

  action restartSession(t: int): bool = all {
    SESSION_AFTER_CLOSE or isOpen(s, t),
    attemptOf(s, t) > 0,
    s.session.get(t) == Ended,
    s.finishAt.get(t) == FinDone or s.finishAt.get(t) == FinIdle,
    s' = s.with("session", s.session.set(t, Live)),
  }

  // ---- Environment ----

  action advance: bool = all {
    s.now < MAX_TIME,
    s' = s.with("now", s.now + 1),
  }

  action crash: bool = all {
    s.up,
    s' = s
      .with("up", false)
      .with("accessCache", USERS.mapBy(_ => noCache))
      .with("lastCheck", USERS.mapBy(_ => noCache)),
  }

  action restart: bool = all {
    not(s.up),
    s' = s.with("up", true),
  }

  action githubDown: bool = all {
    s.githubUp,
    s' = s.with("githubUp", false),
  }

  action githubUpAgain: bool = all {
    not(s.githubUp),
    s' = s.with("githubUp", true),
  }

  action step = {
    nondet u = USERS.oneOf()
    nondet t = TASKS.oneOf()
    nondet c = Set(Go, Land, Approve, Remark, Inline).oneOf()
    nondet l = Set("go", "land", "approved").oneOf()
    nondet a = Set(Write, Triage, NoAccess).oneOf()
    nondet o = Set(Done, Other, NoOutcome, Invalid).oneOf()
    any {
      checkAccess(u),
      changeAccess(u, a),
      comment(u, t, c),
      setLabel(u, t, l),
      editText(u, t),
      closeIssue(u, t),
      reopen(u, t),
      applyCommand(t),
      applyLabel(t, l),
      passRemark(t),
      claimAttempt(t),
      prompt(t),
      agentCommit(t),
      gitStatusFails(t),
      runEnds(t, o),
      publishUnfinished(t),
      markReady(t),
      convertFails,
      convertOkAgain,
      finishStop(t),
      finishCommit(t),
      finishPush(t),
      finishRemove(t),
      finishDelete(t),
      finishKeepBranch(t),
      mergePr(t),
      squashMerge(t),
      commitAfterMerge(t),
      completeAttempt(t),
      damageWorktree(t),
      moveAside(t),
      restartSession(t),
      advance,
      crash,
      restart,
      githubDown,
      githubUpAgain,
    }
  }

  // ---- Invariants ----

  /// SW-I1: every command, label, or remark that has an effect came from a
  /// user whose write access was confirmed within accessTtl.
  val onlyWritersDirect = s.effects.indices().forall(k => {
    val e = s.effects[k]
    e.access == Write and e.at - e.confirmedAt < ACCESS_TTL
  })

  /// SW-I2: every prompt carries storedText of its attempt, and storedText
  /// changes only by an edit of a writer.
  val agentSeesApprovedText = and {
    s.prompts.indices().forall(k => s.prompts[k].text == s.prompts[k].stored),
    s.storedChanges.indices().forall(k => s.storedChanges[k].byWriter),
  }

  /// SW-I3: an edit by a user without write access changes no prompt and
  /// stops no task.
  val strangerEditDoesNotBlock = TASKS.forall(t => not(s.blocked.get(t)))

  /// SW-I4: every sha in produced is reachable from a branch on GitHub, or
  /// is in a worktree that is present or moved aside. A squash commit on
  /// the base also keeps the work.
  val noWorkLost = s.produced.forall(sha =>
    onGitHub(s, sha) or inWorktree(s, sha) or s.base.contains(sha) or retainedByMerge(s, sha)
  )

  /// SW-I5: a worktree is removed only after its session ended and its shas
  /// reached GitHub or the base.
  val worktreeOutlivesSession = s.removals.indices().forall(k =>
    s.removals[k].sessionEnded and s.removals[k].saved
  )

  /// SW-I6: a branch is deleted only when its head is in the base or is
  /// the head of a merged PR.
  val branchDeletedOnlyWhenMerged = s.deletes.indices().forall(k => s.deletes[k].allowed)

  /// SW-I7: when git status fails, the worktree is treated as changed.
  val unknownStatusIsDirty = s.finishCommits.indices().forall(k =>
    not(s.finishCommits[k].unknown) or s.finishCommits[k].treatedDirty
  )

  /// SW-I8: a PR whose head is not finished is draft. A ready PR's head is
  /// never moved to an unfinished sha.
  val unfinishedIsDraft = and {
    not(s.readyHeadMoved),
    TASKS.forall(t => (1.to(MAX_ATTEMPT)).forall(a => {
      val p = prOf(s, t, a)
      val tip = prHead(p)
      (prOpen(p) and tip > 0 and finishedOf(s, t, a) != tip) implies prDraft(p)
    })),
  }

  /// SW-I9: a missing or invalid outcome never sets finished.
  val noOutcomeIsNotReady = s.readyMarks.indices().forall(k => s.readyMarks[k].outcome == Done)

  /// SW-I10: a merged PR of an earlier attempt never completes the current one.
  val currentAttemptOnly = s.completedByEarlier.size() == 0

  /// SW-I11: a reopened issue is claimed only after a start signal from a
  /// writer given after the reopening.
  val reopenNeedsStart = s.claims.indices().forall(k => s.claims[k].startAfterReopen)

  /// SW-I12: at most one open PR per attempt.
  val onePrPerAttempt = s.prOpens.indices().forall(k => s.prOpens[k].count <= 1)

  /// SW-I13: after an issue is closed and finish completed, no session of
  /// it is live.
  val closedIssueStopsSession = TASKS.forall(t =>
    (isOpen(s, t) or s.finishAt.get(t) != FinDone) or not(sessionLive(s, t))
  )

  val allInvariants = and {
    onlyWritersDirect,
    agentSeesApprovedText,
    strangerEditDoesNotBlock,
    noWorkLost,
    worktreeOutlivesSession,
    branchDeletedOnlyWhenMerged,
    unknownStatusIsDirty,
    unfinishedIsDraft,
    noOutcomeIsNotReady,
    currentAttemptOnly,
    reopenNeedsStart,
    onePrPerAttempt,
    closedIssueStopsSession,
  }

  // ---- Liveness ----
  // Checked by `tests/safety_live.qnt`.

  /// F1 and F2 together: again and again the service is up while GitHub
  /// answers. A service that is down in every such moment can do nothing.
  temporal upWithGitHub = always(eventually(s.up and s.githubUp))

  /// F1 and F2 for a finish: the service starts again, GitHub comes back, and
  /// each step of the finish gets its turn. The finish stops the session
  /// itself, so F3 is only that stopping works.
  temporal finishFairness = and {
    upWithGitHub,
    restart.weakFair(Set(s)),
    githubUpAgain.weakFair(Set(s)),
    TASKS.forall(t => finishStop(t).strongFair(Set(s))),
    TASKS.forall(t => finishCommit(t).strongFair(Set(s))),
    TASKS.forall(t => finishPush(t).strongFair(Set(s))),
  }

  /// SW-L1 (F1, F2, F3): the work of a closed issue eventually is on GitHub,
  /// and its session has ended, unless the issue is opened again. The files of
  /// a damaged worktree are kept aside, and the operator is told where.
  temporal closedWorkReachesGitHub = finishFairness.implies(TASKS.forall(t =>
    (not(isOpen(s, t)) and attemptOf(s, t) > 0) leadsTo (isOpen(s, t) or and {
      not(sessionLive(s, t)),
      aside(wtOf(s, t, attemptOf(s, t)))
        or localShas(s, t).forall(sha => onGitHub(s, sha) or s.base.contains(sha)),
    })
  ))

  // ---- Witnesses ----

  /// SW-W1: a squash-merged task leaves no branch and no worktree.
  val squashMergeCleansUp = TASKS.exists(t =>
    (1.to(MAX_ATTEMPT)).exists(a => {
      val p = prOf(s, t, a)
      match p {
        | MergedPr(r) => r.squash and s.branchGone.get(t).get(a) and wtOf(s, t, a) == Absent
        | OpenPr(_) => false
        | NoPr => false
      }
    })
  )

  val squashMergeCleansUpNever = not(squashMergeCleansUp)

  /// SW-W2: a reopened issue gets a second PR that merges.
  val secondAttemptLands = TASKS.exists(t =>
    prMerged(prOf(s, t, 1)) and prMerged(prOf(s, t, 2))
  )

  val secondAttemptLandsNever = not(secondAttemptLands)
}

// Bounds from the plan, broken flags off. Used by `quint run` and `quint verify`.
module safetyMain {
  import safety(
    TASKS = Set(1, 2),
    USERS = Set("writer", "triage", "stranger"),
    WRITER = "writer",
    TRIAGE = "triage",
    STRANGER = "stranger",
    MAX_ATTEMPT = 2,
    ACCESS_TTL = 2,
    MAX_TIME = 8,
    MAX_SHA = 16,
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
  ).*
}

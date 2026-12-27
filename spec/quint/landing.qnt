// Review and landing: docs/plans/20261223-review-and-landing.md,
// section Model. Shared terms, failure model, and fairness:
// docs/plans/20261224-formal-model.md.
//
// Each action is `all { canX(s, ...), s' = ... }`, so tests can check that an
// action is refused with `expect(not(canX(s, ...)))` and go on.
//
// Independent of claims.qnt and policy.qnt. The queue, GitHub, people, and
// the landing-phase policy are modeled only as this plan's Model section
// states them. OC-I10 (the holder of landing) belongs to the composition.
module landing {
  const TASKS: Set[int]
  const USERS: Set[str]
  // Access of each user: Write, Triage, Read, or None.
  const ACCESS: str -> str
  const WRITER: str
  const TRIAGE: str
  const BATCH_SIZE: int
  const MAX_ROUNDS: int
  const QUEUE_ATTEMPTS: int
  const CI_LIMIT: int
  const MAX_TIME: int
  const MAX_SHA: int
  const MAX_POLICY: int
  const CI_ENABLED: bool
  const REVIEW_ENABLED: bool
  // "queue" or "pullRequest"
  const METHOD: str
  // "command" or "auto"
  const MODE: str
  // Broken variants that the tests expect to violate an invariant.
  const LAND_UNCHECKED: bool
  const LAND_DRAFT: bool
  const LAND_WITHOUT_CI: bool
  const LAND_WITHOUT_REQUEST: bool
  const IGNORE_NATIVE_QUEUE: bool
  const REVIEWER_WRITES: bool
  const LAND_BLOCKING_REVIEW: bool
  const REUSE_OLD_EVIDENCE: bool
  const SECOND_MERGE: bool
  const DONE_WITHOUT_PROOF: bool
  const PUSH_FAILING: bool
  const BLAME_INTERACTION: bool
  const REQUEST_ENDS_ON_COMMIT: bool
  const IGNORE_REQUIREMENTS: bool
  const PAUSE_ON_PERSON_PUSH: bool
  const SKIP_POLICY_REVALIDATE: bool

  type Settings = {
    ciEnabled: bool,
    reviewEnabled: bool,
    method: str,
    mode: str,
  }

  type Rules = {
    nativeQueueRequired: bool,
    nativeQueueUnknown: bool,
    directPushAllowed: bool,
    approvalsRequired: bool,
  }

  type PrRec = {
    head: int,
    draft: bool,
    state: str,
    approvalsMet: bool,
    changesRequested: bool,
  }

  type CiRec = { base: int, result: str, policy: int }

  type ReviewRec = { result: str, rounds: int, policy: int }

  type LandReq = { inForce: bool, writer: str }

  type Entry = { task: int, sha: int, policy: int }

  type Batch = {
    base: int,
    members: Set[int],
    heads: int -> int,
    candidate: int,
    evidence: str,
    evidenceBase: int,
    state: str,
    startedAt: int,
    policy: int,
  }

  type Queue = { entries: List[Entry], batch: Batch }

  type Landed = { sha: int, who: str, task: int, checked: int, builtOn: int, baseAtPush: int }

  type Pending = {
    kind: str,
    task: int,
    sha: int,
    expectedHead: int,
    expectedBase: int,
    members: Set[int],
    applied: bool,
  }

  type AdmitLog = { task: int, draft: bool, sha: int }

  type LandLog = {
    task: int,
    sha: int,
    draft: bool,
    request: bool,
    writer: str,
    native: bool,
    review: str,
    evidenceSha: int,
    reviewSha: int,
    approvalsMet: bool,
    changesRequested: bool,
    policy: int,
    landingPolicy: int,
    revalidated: bool,
    ciOn: bool,
    method: str,
  }

  type ReviewLog = { task: int, headBefore: int, headAfter: int, baseBefore: int, baseAfter: int }

  type MergeLog = { task: int, second: bool }

  type CleanLog = { task: int, whileUnknown: bool }

  type DoneLog = { task: int, proved: bool }

  type PushLog = { candidate: int, evidence: str }

  type DiagLog = {
    fullFail: bool,
    allAlonePass: bool,
    baseGreen: bool,
    blamed: bool,
    calledBroken: bool,
  }

  type RequestLog = { task: int, endedBy: str }

  type PauseLog = { paused: bool }

  type PolicySnap = { version: int, review: bool, ci: bool }

  type State = {
    now: int,
    up: bool,
    githubUp: bool,
    settings: Settings,
    rules: Rules,
    pr: int -> PrRec,
    finished: int -> int,
    ci: int -> CiRec,
    review: int -> (int -> ReviewRec),
    landRequest: int -> LandReq,
    gateAllows: int -> bool,
    base: int,
    queue: Queue,
    mergeSent: int -> bool,
    done: int -> bool,
    landedBy: List[Landed],
    nextSha: int,
    pending: Pending,
    worktree: int -> bool,
    issueOpen: int -> bool,
    claimingPaused: bool,
    claimed: Set[int],
    activePolicy: int,
    policyReview: int -> bool,
    policyCi: int -> bool,
    landingPolicy: int -> int,
    inLanding: Set[int],
    revalidated: int -> bool,
    needReview: int -> bool,
    needCi: int -> bool,
    blockedReason: int -> str,
    admitted: Set[int],
    returnedToOwner: Set[int],
    operatorTold: Set[int],
    queueAttempts: int -> int,
    aloneCi: int -> str,
    baseCi: str,
    diagnosis: str,
    baseCalledBroken: bool,
    blamed: Set[int],
    rebuilt: bool,
    stale: bool,
    seenMerged: int -> bool,
    seenCandidateOnBase: bool,
    access: str -> str,
    // History, for the invariants only.
    admitLog: List[AdmitLog],
    landLog: List[LandLog],
    reviewLog: List[ReviewLog],
    mergeLog: List[MergeLog],
    cleanLog: List[CleanLog],
    doneLog: List[DoneLog],
    pushLog: List[PushLog],
    diagLog: List[DiagLog],
    requestLog: List[RequestLog],
    pauseLog: List[PauseLog],
    nativeWrites: int,
  }

  var s: State

  // ---- Helpers ----

  pure val emptyPr: PrRec = {
    head: 0,
    draft: true,
    state: "open",
    approvalsMet: false,
    changesRequested: false,
  }

  pure val emptyCi: CiRec = { base: 0, result: "missing", policy: -1 }

  pure val emptyReview: ReviewRec = { result: "none", rounds: 0, policy: -1 }

  pure val emptyReq: LandReq = { inForce: false, writer: "" }

  pure val idleBatch: Batch = {
    base: 0,
    members: Set(),
    heads: Map(),
    candidate: 0,
    evidence: "missing",
    evidenceBase: 0,
    state: "idle",
    startedAt: 0,
    policy: -1,
  }

  pure val noPending: Pending = {
    kind: "",
    task: 0,
    sha: 0,
    expectedHead: 0,
    expectedBase: 0,
    members: Set(),
    applied: false,
  }

  pure def prOf(st: State, t: int): PrRec =
    if (st.pr.keys().contains(t)) st.pr.get(t) else emptyPr

  pure def finishedOf(st: State, t: int): int =
    if (st.finished.keys().contains(t)) st.finished.get(t) else 0

  pure def ciOf(st: State, sha: int): CiRec =
    if (st.ci.keys().contains(sha)) st.ci.get(sha) else emptyCi

  pure def reviewOf(st: State, t: int, sha: int): ReviewRec =
    if (st.review.keys().contains(t) and st.review.get(t).keys().contains(sha))
      st.review.get(t).get(sha)
    else emptyReview

  pure def reqOf(st: State, t: int): LandReq =
    if (st.landRequest.keys().contains(t)) st.landRequest.get(t) else emptyReq

  pure def gateOf(st: State, t: int): bool =
    if (st.gateAllows.keys().contains(t)) st.gateAllows.get(t) else false

  pure def mergeUnknown(st: State, t: int): bool =
    st.mergeSent.keys().contains(t) and st.mergeSent.get(t)

  pure def isDone(st: State, t: int): bool =
    st.done.keys().contains(t) and st.done.get(t)

  pure def hasWorktree(st: State, t: int): bool =
    st.worktree.keys().contains(t) and st.worktree.get(t)

  pure def issueIsOpen(st: State, t: int): bool =
    not(st.issueOpen.keys().contains(t)) or st.issueOpen.get(t)

  pure def landingPol(st: State, t: int): int =
    if (st.landingPolicy.keys().contains(t)) st.landingPolicy.get(t) else -1

  pure def attemptsOf(st: State, t: int): int =
    if (st.queueAttempts.keys().contains(t)) st.queueAttempts.get(t) else 0

  pure def aloneOf(st: State, t: int): str =
    if (st.aloneCi.keys().contains(t)) st.aloneCi.get(t) else "none"

  pure def reasonOf(st: State, t: int): str =
    if (st.blockedReason.keys().contains(t)) st.blockedReason.get(t) else ""

  pure def accessOf(st: State, u: str): str =
    if (st.access.keys().contains(u)) st.access.get(u) else "None"

  pure def hasWrite(st: State, u: str): bool = accessOf(st, u) == "Write"

  pure def nativeBlocks(st: State): bool =
    st.rules.nativeQueueRequired or st.rules.nativeQueueUnknown

  pure def reviewNeeded(st: State, t: int): bool =
    if (st.inLanding.contains(t) and st.needReview.keys().contains(t)) st.needReview.get(t)
    else st.settings.reviewEnabled

  pure def ciNeeded(st: State, t: int): bool =
    if (st.inLanding.contains(t) and st.needCi.keys().contains(t)) st.needCi.get(t)
    else st.settings.ciEnabled

  pure def policyReviewOf(st: State, v: int): bool =
    if (st.policyReview.keys().contains(v)) st.policyReview.get(v) else st.settings.reviewEnabled

  pure def policyCiOf(st: State, v: int): bool =
    if (st.policyCi.keys().contains(v)) st.policyCi.get(v) else st.settings.ciEnabled

  pure def hasPr(st: State, t: int): bool = prOf(st, t).head != 0

  pure def ciGreenFor(st: State, sha: int): bool =
    ciOf(st, sha).result == "green"

  pure def reviewClearFor(st: State, t: int, sha: int): bool =
    reviewOf(st, t, sha).result == "clear"

  pure def reviewBlockingFor(st: State, t: int, sha: int): bool =
    reviewOf(st, t, sha).result == "blocking"

  pure def evidenceMatches(st: State, t: int, sha: int): bool = {
    val ciOk = not(ciNeeded(st, t)) or (
      ciGreenFor(st, sha) and (REUSE_OLD_EVIDENCE or ciOf(st, sha).base >= 0)
    )
    val revOk = not(reviewNeeded(st, t)) or reviewClearFor(st, t, sha) or (
      LAND_BLOCKING_REVIEW and reviewOf(st, t, sha).result != "none"
    )
    ciOk and revOk
  }

  pure def policyEvidenceOk(st: State, t: int, sha: int, pol: int): bool = {
    val ciOk = not(policyCiOf(st, pol)) or (
      ciGreenFor(st, sha) and ciOf(st, sha).policy == pol
    )
    val revOk = not(policyReviewOf(st, pol)) or (
      reviewClearFor(st, t, sha) and reviewOf(st, t, sha).policy == pol
    )
    ciOk and revOk
  }

  pure def requestOk(st: State, t: int): bool =
    LAND_WITHOUT_REQUEST or st.settings.mode == "auto" or (
      reqOf(st, t).inForce and reqOf(st, t).writer != ""
    )

  pure def autoOk(st: State, t: int): bool =
    st.settings.mode != "auto" or gateOf(st, t) or LAND_WITHOUT_REQUEST

  pure def requirementsOk(st: State, t: int): bool =
    IGNORE_REQUIREMENTS or and {
      not(st.rules.approvalsRequired) or prOf(st, t).approvalsMet,
      not(prOf(st, t).changesRequested),
    }

  pure def admissionCore(st: State, t: int): bool = {
    val p = prOf(st, t)
    val sha = p.head
    and {
      hasPr(st, t),
      p.state == "open",
      LAND_DRAFT or not(p.draft),
      sha == finishedOf(st, t) or LAND_UNCHECKED,
      LAND_WITHOUT_CI or st.settings.ciEnabled,
      LAND_UNCHECKED or not(ciNeeded(st, t)) or ciGreenFor(st, sha),
      LAND_BLOCKING_REVIEW or not(reviewNeeded(st, t)) or reviewClearFor(st, t, sha),
      requirementsOk(st, t),
      IGNORE_NATIVE_QUEUE or not(nativeBlocks(st)),
      requestOk(st, t),
      autoOk(st, t),
      st.inLanding.contains(t) or SKIP_POLICY_REVALIDATE,
      SKIP_POLICY_REVALIDATE or (st.revalidated.keys().contains(t) and st.revalidated.get(t)),
      not(isDone(st, t)),
      not(mergeUnknown(st, t)) or SECOND_MERGE,
    }
  }

  pure def inQueue(st: State, t: int): bool =
    st.queue.entries.indices().exists(i => st.queue.entries[i].task == t) or
      st.queue.batch.members.contains(t)

  pure def entryCount(st: State): int = st.queue.entries.length()

  pure def batchIdle(st: State): bool = st.queue.batch.state == "idle"

  pure def setPr(st: State, t: int, rec: PrRec): State =
    st.with("pr", st.pr.set(t, rec))

  pure def setReview(st: State, t: int, sha: int, rec: ReviewRec): State = {
    val m = if (st.review.keys().contains(t)) st.review.get(t) else Map()
    st.with("review", st.review.set(t, m.put(sha, rec)))
  }

  pure def setReq(st: State, t: int, rec: LandReq): State =
    st.with("landRequest", st.landRequest.set(t, rec))

  pure def dropEntry(st: State, t: int): List[Entry] =
    st.queue.entries.select(e => e.task != t)

  pure def provedMerged(st: State, t: int): bool =
    prOf(st, t).state == "merged" or (
      st.queue.batch.candidate != 0 and st.base == st.queue.batch.candidate and
        st.queue.batch.members.contains(t)
    ) or st.landedBy.indices().exists(i =>
      st.landedBy[i].task == t or (
        st.landedBy[i].who == "dispatcher" and st.base == st.landedBy[i].sha and
          st.queue.batch.members.contains(t)
      )
    )

  pure def candidateOnBase(st: State, t: int): bool =
    st.landedBy.indices().exists(i =>
      st.landedBy[i].who == "dispatcher" and (
        st.landedBy[i].task == t or st.base == st.landedBy[i].sha
      ) and prOf(st, t).state == "merged"
    ) or prOf(st, t).state == "merged"

  pure def clearRequest(st: State, t: int, why: str): State =
    if (reqOf(st, t).inForce)
      setReq(st, t, emptyReq).with("requestLog", st.requestLog.append({ task: t, endedBy: why }))
    else st

  pure def applyQueuePush(st: State): State = {
    val cand = st.pending.sha
    val members = st.pending.members
    val merged = members.fold(st, (acc, t) =>
      setPr(acc, t, prOf(acc, t).with("state", "merged").with("draft", false))
    )
    merged
      .with("base", cand)
      .with("landedBy", merged.landedBy.append({
        sha: cand,
        who: "dispatcher",
        task: 0,
        checked: cand,
        builtOn: st.pending.expectedBase,
        baseAtPush: st.base,
      }))
      .with("queue", {
        entries: members.fold(st.queue.entries, (es, t) => es.select(e => e.task != t)),
        batch: idleBatch,
      })
      .with("pending", st.pending.with("applied", true))
      .with("seenCandidateOnBase", true)
  }

  pure def applyPrMerge(st: State, t: int): State = {
    val sha = st.nextSha
    setPr(st, t, prOf(st, t).with("state", "merged").with("draft", false))
      .with("base", sha)
      .with("nextSha", sha + 1)
      .with("landedBy", st.landedBy.append({
        sha: prOf(st, t).head,
        who: "dispatcher",
        task: t,
        checked: prOf(st, t).head,
        builtOn: st.base,
        baseAtPush: st.base,
      }))
      .with("pending", st.pending.with("applied", true))
  }

  pure def landRecord(st: State, t: int, sha: int): LandLog = {
    val p = prOf(st, t)
    {
      task: t,
      sha: p.head,
      draft: p.draft,
      request: reqOf(st, t).inForce,
      writer: reqOf(st, t).writer,
      native: nativeBlocks(st),
      review: reviewOf(st, t, p.head).result,
      evidenceSha: if (REUSE_OLD_EVIDENCE) finishedOf(st, t) else if (ciGreenFor(st, p.head)) p.head else ciOf(st, p.head).base,
      reviewSha: p.head,
      approvalsMet: p.approvalsMet,
      changesRequested: p.changesRequested,
      policy: landingPol(st, t),
      landingPolicy: landingPol(st, t),
      revalidated: st.revalidated.keys().contains(t) and st.revalidated.get(t),
      ciOn: st.settings.ciEnabled,
      method: st.settings.method,
    }
  }

  // ---- Initial state ----

  pure val initState: State = {
    now: 0,
    up: true,
    githubUp: true,
    settings: {
      ciEnabled: CI_ENABLED,
      reviewEnabled: REVIEW_ENABLED,
      method: METHOD,
      mode: MODE,
    },
    rules: {
      nativeQueueRequired: false,
      nativeQueueUnknown: false,
      directPushAllowed: true,
      approvalsRequired: false,
    },
    pr: TASKS.mapBy(_ => emptyPr),
    finished: TASKS.mapBy(_ => 0),
    ci: Map(),
    review: TASKS.mapBy(_ => Map()),
    landRequest: TASKS.mapBy(_ => emptyReq),
    gateAllows: TASKS.mapBy(_ => false),
    base: 1,
    queue: { entries: List(), batch: idleBatch },
    mergeSent: TASKS.mapBy(_ => false),
    done: TASKS.mapBy(_ => false),
    landedBy: List({
      sha: 1, who: "person", task: 0, checked: 1, builtOn: 0, baseAtPush: 0,
    }),
    nextSha: 2,
    pending: noPending,
    worktree: TASKS.mapBy(_ => true),
    issueOpen: TASKS.mapBy(_ => true),
    claimingPaused: false,
    claimed: Set(),
    activePolicy: 0,
    policyReview: Map(0 -> REVIEW_ENABLED),
    policyCi: Map(0 -> CI_ENABLED),
    landingPolicy: TASKS.mapBy(_ => -1),
    inLanding: Set(),
    revalidated: TASKS.mapBy(_ => false),
    needReview: TASKS.mapBy(_ => REVIEW_ENABLED),
    needCi: TASKS.mapBy(_ => CI_ENABLED),
    blockedReason: TASKS.mapBy(_ => ""),
    admitted: Set(),
    returnedToOwner: Set(),
    operatorTold: Set(),
    queueAttempts: TASKS.mapBy(_ => 0),
    aloneCi: TASKS.mapBy(_ => "none"),
    baseCi: "green",
    diagnosis: "none",
    baseCalledBroken: false,
    blamed: Set(),
    rebuilt: false,
    stale: false,
    seenMerged: TASKS.mapBy(_ => false),
    seenCandidateOnBase: false,
    access: ACCESS,
    admitLog: List(),
    landLog: List(),
    reviewLog: List(),
    mergeLog: List(),
    cleanLog: List(),
    doneLog: List(),
    pushLog: List(),
    diagLog: List(),
    requestLog: List(),
    pauseLog: List(),
    nativeWrites: 0,
  }

  action init = s' = initState

  // ---- Publication, finish, CI, review ----

  // Sets the head of a draft PR. Unfinished work stays draft.
  pure def canPublishDraft(st: State, t: int, sha: int): bool = and {
    st.up,
    st.githubUp,
    TASKS.contains(t),
    sha > 0,
    sha <= MAX_SHA,
    not(isDone(st, t)),
    prOf(st, t).state == "open",
  }

  action publishDraft(t: int, sha: int): bool = {
    val p = prOf(s, t)
    val kept = if (REQUEST_ENDS_ON_COMMIT) emptyReq else reqOf(s, t)
    val ended = REQUEST_ENDS_ON_COMMIT and reqOf(s, t).inForce
    all {
      canPublishDraft(s, t, sha),
      s' = setPr(s, t, p.with("head", sha).with("draft", true).with("state", "open"))
        .with("nextSha", if (sha >= s.nextSha) sha + 1 else s.nextSha)
        .with("landRequest", s.landRequest.set(t, kept))
        .with("requestLog", if (ended)
          s.requestLog.append({ task: t, endedBy: "commit" })
        else s.requestLog)
        .with("revalidated", s.revalidated.set(t, false))
        .with("aloneCi", s.aloneCi.set(t, "none")),
    }
  }

  // Explicit successful outcome and publication checks for sha.
  pure def canMarkFinished(st: State, t: int, sha: int): bool = and {
    st.up,
    TASKS.contains(t),
    hasPr(st, t),
    prOf(st, t).head == sha,
    prOf(st, t).state == "open",
    not(isDone(st, t)),
  }

  action markFinished(t: int, sha: int): bool = all {
    canMarkFinished(s, t, sha),
    s' = s.with("finished", s.finished.set(t, sha)),
  }

  // The environment reports CI on sha against base.
  pure def canCiReport(st: State, sha: int, base: int, result: str): bool = and {
    st.githubUp,
    sha > 0,
    Set("green", "red", "pending").contains(result),
  }

  action ciReport(sha: int, base: int, result: str): bool = all {
    canCiReport(s, sha, base, result),
    s' = s.with("ci", s.ci.put(sha, { base: base, result: result, policy: s.activePolicy })),
  }

  // Reads only. Sets review[t][sha]. Blocking findings return the task to
  // its agent until the rounds are used up, then to the operator.
  pure def canRunReview(st: State, t: int, sha: int): bool = and {
    st.up,
    st.settings.reviewEnabled or policyReviewOf(st, st.activePolicy),
    hasPr(st, t),
    prOf(st, t).head == sha,
    prOf(st, t).state == "open",
    reviewOf(st, t, sha).rounds < MAX_ROUNDS,
    not(isDone(st, t)),
  }

  action runReview(t: int, sha: int): bool = {
    val before = prOf(s, t).head
    val rounds = reviewOf(s, t, sha).rounds + 1
    // The environment chooses the finding through reviewFinding.
    all {
      canRunReview(s, t, sha),
      s' = s.with("reviewLog", s.reviewLog.append({
        task: t,
        headBefore: before,
        headAfter: before,
        baseBefore: s.base,
        baseAfter: s.base,
      })),
    }
  }

  // Environment: the review result for the current head.
  pure def canReviewFinding(st: State, t: int, sha: int, result: str): bool = and {
    st.up,
    canRunReview(st, t, sha) or reviewOf(st, t, sha).rounds > 0,
    Set("clear", "blocking").contains(result),
    prOf(st, t).head == sha,
  }

  action reviewFinding(t: int, sha: int, result: str): bool = {
    val rounds = reviewOf(s, t, sha).rounds + 1
    val headAfter = if (REVIEWER_WRITES) s.nextSha else prOf(s, t).head
    val returned = result == "blocking" and rounds < MAX_ROUNDS
    val toOperator = result == "blocking" and rounds >= MAX_ROUNDS
    val st1 = setReview(s, t, sha, { result: result, rounds: rounds, policy: s.activePolicy })
      .with("reviewLog", s.reviewLog.append({
        task: t,
        headBefore: prOf(s, t).head,
        headAfter: headAfter,
        baseBefore: s.base,
        baseAfter: s.base,
      }))
    val st2 = if (REVIEWER_WRITES)
      setPr(st1, t, prOf(st1, t).with("head", headAfter)).with("nextSha", s.nextSha + 1)
    else st1
    val st3 = if (returned)
      st2.with("finished", st2.finished.set(t, 0))
        .with("returnedToOwner", st2.returnedToOwner.union(Set(t)))
    else st2
    val st4 = if (toOperator)
      st3.with("operatorTold", st3.operatorTold.union(Set(t)))
        .with("blockedReason", st3.blockedReason.set(t, "review-rounds"))
    else st3
    all {
      canReviewFinding(s, t, sha, result),
      s' = st4,
    }
  }

  // Head equals finished[t], CI is green when enabled, review is clear when
  // enabled. Sets draft to false.
  pure def canPromote(st: State, t: int): bool = {
    val p = prOf(st, t)
    val sha = p.head
    and {
      st.up,
      st.githubUp,
      hasPr(st, t),
      p.state == "open",
      p.draft,
      sha == finishedOf(st, t) or LAND_UNCHECKED,
      LAND_UNCHECKED or not(ciNeeded(st, t)) or ciGreenFor(st, sha),
      LAND_BLOCKING_REVIEW or not(reviewNeeded(st, t)) or reviewClearFor(st, t, sha),
      not(isDone(st, t)),
    }
  }

  action promote(t: int): bool = all {
    canPromote(s, t),
    s' = setPr(s, t, prOf(s, t).with("draft", false)),
  }

  // ---- Land requests ----

  // u has write access. The command, the comment, and the label are one
  // action. A ticket or its pull request names the same task t.
  pure def canRequestLand(st: State, u: str, t: int): bool = and {
    USERS.contains(u),
    hasWrite(st, u),
    TASKS.contains(t),
    not(isDone(st, t)),
    st.githubUp,
  }

  action requestLand(u: str, t: int): bool = all {
    canRequestLand(s, u, t),
    s' = setReq(s, t, { inForce: true, writer: u }),
  }

  pure def canWithdrawLand(st: State, u: str, t: int): bool = and {
    USERS.contains(u),
    hasWrite(st, u),
    reqOf(st, t).inForce,
    st.githubUp,
  }

  action withdrawLand(u: str, t: int): bool = all {
    canWithdrawLand(s, u, t),
    s' = clearRequest(s, t, "withdraw"),
  }

  // ---- Phase entry and policy ----

  pure def canChangePolicy(st: State, reviewReq: bool, ciReq: bool): bool = and {
    st.activePolicy < MAX_POLICY,
  }

  action changePolicy(reviewReq: bool, ciReq: bool): bool = {
    val v = s.activePolicy + 1
    all {
      canChangePolicy(s, reviewReq, ciReq),
      s' = s
        .with("activePolicy", v)
        .with("policyReview", s.policyReview.put(v, reviewReq))
        .with("policyCi", s.policyCi.put(v, ciReq)),
    }
  }

  // On entry to landing, take the active policy and revalidate evidence
  // for the same head.
  pure def canEnterLanding(st: State, t: int): bool = and {
    st.up,
    TASKS.contains(t),
    hasPr(st, t),
    not(isDone(st, t)),
    not(st.inLanding.contains(t)),
  }

  action enterLanding(t: int): bool = {
    val pol = s.activePolicy
    val sha = prOf(s, t).head
    val ok = policyEvidenceOk(s, t, sha, pol) or (
      sha == finishedOf(s, t) and (
        not(policyCiOf(s, pol)) or ciGreenFor(s, sha)
      ) and (
        not(policyReviewOf(s, pol)) or reviewClearFor(s, t, sha)
      )
    )
    val entered = s
      .with("inLanding", s.inLanding.union(Set(t)))
      .with("landingPolicy", s.landingPolicy.set(t, pol))
      .with("needReview", s.needReview.set(t, policyReviewOf(s, pol)))
      .with("needCi", s.needCi.set(t, policyCiOf(s, pol)))
      .with("revalidated", s.revalidated.set(t, ok))
      .with("blockedReason", s.blockedReason.set(t, if (ok) "" else "revalidate"))
    all {
      canEnterLanding(s, t),
      s' = if (ok or SKIP_POLICY_REVALIDATE) entered
        else s
          .with("blockedReason", s.blockedReason.set(t, "revalidate"))
          .with("revalidated", s.revalidated.set(t, false)),
    }
  }

  // After a policy change, re-run CI or review so evidence matches.
  action revalidate(t: int): bool = {
    val pol = if (s.inLanding.contains(t)) landingPol(s, t) else s.activePolicy
    val sha = prOf(s, t).head
    val ok = policyEvidenceOk(s, t, sha, pol) or (
      (not(policyCiOf(s, pol)) or ciGreenFor(s, sha)) and
        (not(policyReviewOf(s, pol)) or reviewClearFor(s, t, sha))
    )
    all {
      s.up,
      hasPr(s, t),
      s' = s.with("revalidated", s.revalidated.set(t, ok))
        .with("blockedReason", s.blockedReason.set(t, if (ok) "" else "revalidate")),
    }
  }

  // ---- Admission and landing ----

  // CI on, PR not draft, head equals finished[t], evidence for the head,
  // review clear when on, approvals met, no requested changes, no native
  // queue rule, and a land request in command mode or gateAllows in auto.
  pure def canAdmit(st: State, t: int): bool = and {
    st.up,
    st.githubUp,
    TASKS.contains(t),
    admissionCore(st, t),
    st.baseCi == "green" or LAND_UNCHECKED,
    not(inQueue(st, t)),
    not(st.admitted.contains(t)),
  }

  action admit(t: int): bool = {
    val sha = prOf(s, t).head
    val pol = landingPol(s, t)
    val queued = if (s.settings.method == "queue")
      s.queue.with("entries", s.queue.entries.append({ task: t, sha: sha, policy: pol }))
    else s.queue
    all {
      canAdmit(s, t),
      s' = s
        .with("admitted", s.admitted.union(Set(t)))
        .with("queue", queued)
        .with("admitLog", s.admitLog.append({ task: t, draft: prOf(s, t).draft, sha: sha }))
        .with("nativeWrites", if (nativeBlocks(s)) s.nativeWrites + 1 else s.nativeWrites),
    }
  }

  pure def canBuildBatch(st: State): bool = and {
    st.up,
    st.settings.method == "queue",
    batchIdle(st),
    entryCount(st) > 0,
    st.baseCi == "green" or LAND_UNCHECKED,
  }

  action buildBatch: bool = {
    val n = if (s.queue.entries.length() < BATCH_SIZE) s.queue.entries.length() else BATCH_SIZE
    val members = s.queue.entries.slice(0, n).foldl(Set(), (acc, e) => acc.union(Set(e.task)))
    val heads = members.mapBy(t => prOf(s, t).head)
    val cand = s.nextSha
    val rest = s.queue.entries.slice(n, s.queue.entries.length())
    all {
      canBuildBatch(s),
      s' = s
        .with("nextSha", cand + 1)
        .with("queue", {
          entries: rest,
          batch: {
            base: s.base,
            members: members,
            heads: heads,
            candidate: cand,
            evidence: "pending",
            evidenceBase: s.base,
            state: "waitingCi",
            startedAt: s.now,
            policy: s.activePolicy,
          },
        })
        .with("aloneCi", TASKS.mapBy(_ => "none"))
        .with("diagnosis", "none"),
    }
  }

  pure def canBatchCiReport(st: State, result: str): bool = and {
    st.githubUp,
    st.queue.batch.state == "waitingCi",
    Set("green", "red").contains(result),
  }

  action batchCiReport(result: str): bool = {
    val cand = s.queue.batch.candidate
    val nextState = if (result == "green") "green" else "failed"
    all {
      canBatchCiReport(s, result),
      s' = s
        .with("ci", s.ci.put(cand, { base: s.queue.batch.base, result: result, policy: s.queue.batch.policy }))
        .with("queue", s.queue.with("batch", s.queue.batch
          .with("evidence", result)
          .with("evidenceBase", s.queue.batch.base)
          .with("state", nextState))),
    }
  }

  pure def canMemberCiReport(st: State, t: int, result: str): bool = and {
    st.githubUp,
    st.queue.batch.members.contains(t),
    st.queue.batch.state == "failed" or st.diagnosis == "splitting",
    Set("green", "red").contains(result),
  }

  action memberCiReport(t: int, result: str): bool = all {
    canMemberCiReport(s, t, result),
    s' = s.with("aloneCi", s.aloneCi.set(t, result)),
  }

  action baseCiReport(result: str): bool = all {
    stGithub(s),
    Set("green", "red").contains(result),
    s' = s.with("baseCi", result),
  }

  pure def stGithub(st: State): bool = st.githubUp

  pure def allAloneReported(st: State): bool =
    st.queue.batch.members.forall(t => aloneOf(st, t) != "none")

  pure def allAlonePass(st: State): bool =
    st.queue.batch.members.forall(t => aloneOf(st, t) == "green")

  // Compare against the tested base and split the batch into candidates
  // built on that same base.
  pure def canSplitBatch(st: State): bool = and {
    st.up,
    st.queue.batch.state == "failed",
    st.queue.batch.members.size() > 0,
  }

  action splitBatch: bool = all {
    canSplitBatch(s),
    s' = s.with("diagnosis", "splitting"),
  }

  pure def canDiagnoseBatch(st: State): bool = and {
    st.up,
    st.diagnosis == "splitting" or st.queue.batch.state == "failed",
    allAloneReported(st),
  }

  action diagnoseBatch: bool = {
    val fullFail = s.queue.batch.evidence == "red"
    val alonePass = allAlonePass(s)
    val baseGreen = s.baseCi == "green"
    val interaction = fullFail and alonePass and baseGreen
    val isolated = s.queue.batch.members.filter(t => aloneOf(s, t) == "red")
    val blame = BLAME_INTERACTION and interaction
    val callBroken = (fullFail and not(baseGreen) and not(alonePass)) or (BLAME_INTERACTION and interaction)
    val returned = if (blame) s.queue.batch.members else isolated
    val told = if (interaction or callBroken or isolated.size() == 0) s.queue.batch.members else Set()
    val back = returned.fold(s, (acc, t) => {
      val n = attemptsOf(acc, t) + 1
      val acc1 = acc.with("queueAttempts", acc.queueAttempts.set(t, n))
        .with("admitted", acc.admitted.exclude(Set(t)))
        .with("returnedToOwner", acc.returnedToOwner.union(Set(t)))
      if (n >= QUEUE_ATTEMPTS)
        acc1.with("operatorTold", acc1.operatorTold.union(Set(t)))
      else acc1
    })
    // Tasks that passed alone wait in the queue again.
    val passed = s.queue.batch.members.exclude(returned).exclude(told)
    val kept = passed.fold(back.queue.entries, (es, t) =>
      es.append({ task: t, sha: prOf(s, t).head, policy: landingPol(s, t) })
    )
    all {
      canDiagnoseBatch(s),
      s' = back
        .with("blamed", if (blame) s.queue.batch.members else isolated)
        .with("baseCalledBroken", callBroken)
        .with("diagnosis", if (interaction) "interaction" else if (callBroken) "baseBroken" else "isolated")
        .with("operatorTold", back.operatorTold.union(told).union(if (interaction) s.queue.batch.members else Set()))
        .with("diagLog", s.diagLog.append({
          fullFail: fullFail,
          allAlonePass: alonePass,
          baseGreen: baseGreen,
          blamed: blame or (isolated.size() > 0 and interaction),
          calledBroken: callBroken,
        }))
        .with("queue", {
          entries: kept,
          batch: idleBatch,
        })
        .with("admitted", if (interaction) back.admitted.exclude(s.queue.batch.members) else back.admitted),
    }
  }

  // A batch that cannot be repaired is dissolved; the tasks return to the
  // queue or to the operator, and the operator is told. The queue continues.
  pure def canDissolveBatch(st: State): bool = and {
    st.up,
    st.queue.batch.state == "failed" or st.diagnosis == "splitting" or st.diagnosis == "unresolved",
  }

  action dissolveBatch: bool = {
    val members = s.queue.batch.members
    val restored = members.fold(s.queue.entries, (es, t) =>
      if (isDone(s, t) or prOf(s, t).state == "merged") es
      else es.append({ task: t, sha: prOf(s, t).head, policy: landingPol(s, t) })
    )
    all {
      canDissolveBatch(s),
      s' = s
        .with("queue", { entries: restored, batch: idleBatch })
        .with("operatorTold", s.operatorTold.union(members))
        .with("diagnosis", "dissolved"),
    }
  }

  // No CI on merge-queue: after a time limit the batch is dissolved and
  // the operator is told.
  pure def canCiTimeout(st: State): bool = and {
    st.up,
    st.queue.batch.state == "waitingCi",
    st.now - st.queue.batch.startedAt >= CI_LIMIT,
  }

  action ciTimeout: bool = {
    val members = s.queue.batch.members
    all {
      canCiTimeout(s),
      s' = s
        .with("queue", { entries: s.queue.entries, batch: idleBatch })
        .with("operatorTold", s.operatorTold.union(members))
        .with("admitted", s.admitted.exclude(members))
        .with("diagnosis", "timeout"),
    }
  }

  // Rechecks admission for every member, then pushes the candidate to the
  // base (AS5).
  pure def canPushCandidate(st: State): bool = and {
    st.up,
    st.githubUp,
    st.settings.method == "queue",
    st.queue.batch.state == "green" or
      (PUSH_FAILING and st.queue.batch.state == "failed") or
      (LAND_UNCHECKED and st.queue.batch.state != "idle") or
      (SECOND_MERGE and st.queue.batch.state == "pushed"),
    st.queue.batch.candidate != 0,
    st.rules.directPushAllowed or LAND_UNCHECKED,
    LAND_WITHOUT_CI or st.settings.ciEnabled,
    IGNORE_NATIVE_QUEUE or not(nativeBlocks(st)),
    PUSH_FAILING or LAND_UNCHECKED or st.queue.batch.evidence == "green",
    LAND_UNCHECKED or st.queue.batch.evidenceBase == st.queue.batch.base,
    st.queue.batch.members.forall(t => admissionCore(st, t) or (
      // After a person merge a member may already be merged; remaining
      // members still need admission. A merged member is not pushed again.
      prOf(st, t).state == "merged"
    )),
    st.queue.batch.members.forall(t => not(mergeUnknown(st, t)) or SECOND_MERGE),
    SECOND_MERGE or st.pending.kind == "",
  }

  action pushCandidate: bool = {
    val members = s.queue.batch.members
    val cand = s.queue.batch.candidate
    val logs = members.fold(s.landLog, (acc, t) => acc.append(landRecord(s, t, cand)))
    val sent = members.filter(t => prOf(s, t).state == "open")
      .fold(s.mergeSent, (m, t) => m.set(t, true))
    val mergeLogs = members.fold(s.mergeLog, (acc, t) =>
      acc.append({ task: t, second: mergeUnknown(s, t) })
    )
    all {
      canPushCandidate(s),
      s' = s
        .with("pending", {
          kind: "push",
          task: 0,
          sha: cand,
          expectedHead: cand,
          expectedBase: s.queue.batch.base,
          members: members,
          applied: false,
        })
        .with("mergeSent", sent)
        .with("landLog", logs)
        .with("mergeLog", mergeLogs)
        .with("pushLog", s.pushLog.append({ candidate: cand, evidence: s.queue.batch.evidence }))
        .with("nativeWrites", if (nativeBlocks(s)) s.nativeWrites + 1 else s.nativeWrites)
        .with("queue", s.queue.with("batch", s.queue.batch.with("state", "pushed"))),
    }
  }

  // Rechecks admission, then merges with the expected head (AS4).
  pure def canPrMerge(st: State, t: int): bool = and {
    st.up,
    st.githubUp,
    st.settings.method == "pullRequest",
    TASKS.contains(t),
    admissionCore(st, t),
    st.admitted.contains(t) or admissionCore(st, t),
    not(mergeUnknown(st, t)) or SECOND_MERGE,
    st.pending.kind == "",
    st.baseCi == "green" or LAND_UNCHECKED,
  }

  action prMerge(t: int): bool = {
    val sha = prOf(s, t).head
    all {
      canPrMerge(s, t),
      s' = s
        .with("pending", {
          kind: "merge",
          task: t,
          sha: sha,
          expectedHead: sha,
          expectedBase: s.base,
          members: Set(t),
          applied: false,
        })
        .with("mergeSent", s.mergeSent.set(t, true))
        .with("landLog", s.landLog.append(landRecord(s, t, sha)))
        .with("mergeLog", s.mergeLog.append({ task: t, second: mergeUnknown(s, t) }))
        .with("nativeWrites", if (nativeBlocks(s)) s.nativeWrites + 1 else s.nativeWrites),
    }
  }

  pure def inLine(st: State, t: int): bool =
    st.admitted.contains(t) or inQueue(st, t)

  // A task that waits to land and no longer meets the admission leaves the
  // line and returns to its owner. The rest of its batch is built again.
  pure def canReturnUnfit(st: State, t: int): bool = and {
    st.up,
    st.githubUp,
    inLine(st, t),
    prOf(st, t).state == "open",
    not(isDone(st, t)),
    not(mergeUnknown(st, t)),
    not(admissionCore(st, t)),
  }

  action returnUnfit(t: int): bool = {
    val others = s.queue.batch.members.exclude(Set(t))
    val entries = dropEntry(s, t)
    val rebuilt = others.filter(o => prOf(s, o).state == "open").fold(entries, (es, o) =>
      es.append({ task: o, sha: prOf(s, o).head, policy: landingPol(s, o) })
    )
    all {
      canReturnUnfit(s, t),
      s' = s
        .with("admitted", s.admitted.exclude(Set(t)))
        .with("returnedToOwner", s.returnedToOwner.union(Set(t)))
        .with("queue", if (s.queue.batch.members.contains(t))
          { entries: rebuilt, batch: idleBatch }
        else s.queue.with("entries", entries)),
    }
  }

  // GitHub does not take the push. The operator is told, and the queue goes
  // on with the next entry.
  pure def canRefusedPush(st: State): bool = and {
    st.up,
    st.githubUp,
    st.pending.kind == "",
    st.queue.batch.base == st.base,
    st.queue.batch.state == "pushed" or (
      st.queue.batch.state == "green" and not(st.rules.directPushAllowed)
    ),
  }

  action refusedPush: bool = {
    val members = s.queue.batch.members
    all {
      canRefusedPush(s),
      s' = s
        .with("queue", s.queue.with("batch", idleBatch))
        .with("admitted", s.admitted.exclude(members))
        .with("operatorTold", s.operatorTold.union(members)),
    }
  }

  // GitHub shows that a merge with no clear answer did not happen.
  pure def canResolveUnmerged(st: State, t: int): bool = and {
    st.up,
    st.githubUp,
    mergeUnknown(st, t),
    st.pending.kind == "",
    prOf(st, t).state == "open",
  }

  action resolveUnmerged(t: int): bool = all {
    canResolveUnmerged(s, t),
    s' = s.with("mergeSent", s.mergeSent.set(t, false)),
  }

  // Environment: the write takes effect if AS4/AS5 still hold.
  pure def canWriteTakesEffect(st: State): bool = and {
    st.githubUp,
    st.pending.kind != "",
    not(st.pending.applied),
  }

  action writeTakesEffect: bool = {
    val p = stPending(s)
    val as5 = p.kind != "push" or s.base == p.expectedBase
    val as4 = p.kind != "merge" or prOf(s, p.task).head == p.expectedHead
    val native = nativeBlocks(s) and not(IGNORE_NATIVE_QUEUE)
    val ok = as5 and as4 and not(native)
    val applied = if (not(ok)) s.with("pending", noPending)
      else if (p.kind == "push") applyQueuePush(s)
      else applyPrMerge(s, p.task)
    all {
      canWriteTakesEffect(s),
      s' = applied,
    }
  }

  pure def stPending(st: State): Pending = st.pending

  // Environment: GitHub answers the pending write.
  pure def canWriteAnswer(st: State, ok: bool): bool = and {
    st.githubUp,
    st.pending.kind != "",
  }

  action writeAnswer(ok: bool): bool = {
    val p = s.pending
    val as5 = p.kind != "push" or s.base == p.expectedBase or LAND_UNCHECKED
    val as4 = p.kind != "merge" or prOf(s, p.task).head == p.expectedHead
    val members = if (p.members.size() > 0) p.members else Set(p.task)
    val cleared = members.fold(s.mergeSent, (m, t) => m.set(t, false))
    val applied = if (ok and as5 and as4 and not(s.pending.applied))
      if (s.pending.kind == "push") applyQueuePush(s) else applyPrMerge(s, s.pending.task)
    else s
    all {
      canWriteAnswer(s, ok),
      s' = applied.with("mergeSent", cleared).with("pending", noPending),
    }
  }

  // Reads GitHub and sets done[t] when the PR is merged or the candidate
  // is on the base.
  pure def canObserveMerged(st: State, t: int): bool = and {
    st.up,
    st.githubUp,
    TASKS.contains(t),
    not(isDone(st, t)),
  }

  action observeMerged(t: int): bool = {
    val seen = if (s.stale) s.seenMerged.get(t) else prOf(s, t).state == "merged"
    val candOnBase = if (s.stale) s.seenCandidateOnBase
      else s.landedBy.indices().exists(i => s.landedBy[i].who == "dispatcher" and s.base == s.landedBy[i].sha)
    val proof = seen or (prOf(s, t).state == "merged") or (
      candOnBase and s.queue.batch.members.contains(t)
    ) or provedMerged(s, t)
    val mark = DONE_WITHOUT_PROOF or proof
    val st1 = if (not(s.stale))
      s.with("seenMerged", s.seenMerged.set(t, prOf(s, t).state == "merged"))
        .with("seenCandidateOnBase", candOnBase)
    else s
    val st2 = if (mark)
      st1.with("done", st1.done.set(t, true))
        .with("doneLog", st1.doneLog.append({ task: t, proved: proof }))
        .with("mergeSent", st1.mergeSent.set(t, false))
    else st1
    val st3 = if (mark) clearRequest(st2, t, "land") else st2
    all {
      canObserveMerged(s, t),
      s' = st3.with("stale", false),
    }
  }

  // Cleanup after done. Refused while mergeSent is unknown.
  pure def canCleanup(st: State, t: int): bool = and {
    st.up,
    isDone(st, t) or DONE_WITHOUT_PROOF,
    not(mergeUnknown(st, t)) or SECOND_MERGE,
  }

  action cleanup(t: int): bool = all {
    canCleanup(s, t),
    s' = s
      .with("worktree", s.worktree.set(t, false))
      .with("issueOpen", s.issueOpen.set(t, false))
      .with("cleanLog", s.cleanLog.append({ task: t, whileUnknown: mergeUnknown(s, t) })),
  }

  // ---- Claiming ----

  pure def canClaim(st: State, t: int): bool = and {
    st.up,
    TASKS.contains(t),
    not(st.claimed.contains(t)),
    not(st.claimingPaused),
    not(isDone(st, t)),
  }

  action claim(t: int): bool = all {
    canClaim(s, t),
    s' = s.with("claimed", s.claimed.union(Set(t))),
  }

  // ---- People and GitHub (FM6) ----

  action personPush(t: int): bool = {
    val sha = s.nextSha
    val kept = if (REQUEST_ENDS_ON_COMMIT) emptyReq else reqOf(s, t)
    val ended = REQUEST_ENDS_ON_COMMIT and reqOf(s, t).inForce
    all {
      hasPr(s, t),
      prOf(s, t).state == "open",
      s' = setPr(s, t, prOf(s, t).with("head", sha).with("draft", finishedOf(s, t) != sha))
        .with("nextSha", sha + 1)
        .with("landRequest", s.landRequest.set(t, kept))
        .with("requestLog", if (ended)
          s.requestLog.append({ task: t, endedBy: "commit" })
        else s.requestLog)
        .with("revalidated", s.revalidated.set(t, false)),
    }
  }

  action personToggleDraft(t: int): bool = all {
    hasPr(s, t),
    prOf(s, t).state == "open",
    s' = setPr(s, t, prOf(s, t).with("draft", not(prOf(s, t).draft))),
  }

  action personMerge(t: int): bool = {
    val sha = s.nextSha
    val paused = PAUSE_ON_PERSON_PUSH
    all {
      hasPr(s, t),
      prOf(s, t).state == "open",
      s' = setPr(s, t, prOf(s, t).with("state", "merged").with("draft", false))
        .with("base", sha)
        .with("nextSha", sha + 1)
        .with("landedBy", s.landedBy.append({
          sha: sha,
          who: "person",
          task: t,
          checked: prOf(s, t).head,
          builtOn: s.base,
          baseAtPush: s.base,
        }))
        .with("claimingPaused", paused)
        .with("pauseLog", s.pauseLog.append({ paused: paused }))
        .with("rebuilt", s.queue.batch.state != "idle"),
    }
  }

  action personPushBase: bool = {
    val sha = s.nextSha
    val paused = PAUSE_ON_PERSON_PUSH
    all {
      s' = s
        .with("base", sha)
        .with("nextSha", sha + 1)
        .with("landedBy", s.landedBy.append({
          sha: sha,
          who: "person",
          task: 0,
          checked: sha,
          builtOn: s.base,
          baseAtPush: s.base,
        }))
        .with("claimingPaused", paused)
        .with("pauseLog", s.pauseLog.append({ paused: paused }))
        .with("rebuilt", s.queue.batch.state != "idle"),
    }
  }

  // Rebuild an unfinished batch on the new base after a person moved it.
  pure def canRebuildBatch(st: State): bool = and {
    st.up,
    st.queue.batch.state != "idle",
    st.queue.batch.base != st.base,
  }

  action rebuildBatch: bool = {
    val members = s.queue.batch.members.filter(t => prOf(s, t).state == "open")
    val restored = members.fold(s.queue.entries, (es, t) =>
      es.append({ task: t, sha: prOf(s, t).head, policy: landingPol(s, t) })
    )
    all {
      canRebuildBatch(s),
      s' = s
        .with("queue", { entries: restored, batch: idleBatch })
        .with("rebuilt", true)
        .with("admitted", s.admitted.exclude(s.queue.batch.members)),
    }
  }

  action personApprove(t: int): bool = all {
    hasPr(s, t),
    s' = setPr(s, t, prOf(s, t).with("approvalsMet", true).with("changesRequested", false)),
  }

  action personRequestChanges(t: int): bool = all {
    hasPr(s, t),
    s' = setPr(s, t, prOf(s, t).with("changesRequested", true).with("approvalsMet", false)),
  }

  action changeRules(native: bool, unknown: bool, pushOk: bool, approvals: bool): bool = all {
    s' = s.with("rules", {
      nativeQueueRequired: native,
      nativeQueueUnknown: unknown,
      directPushAllowed: pushOk,
      approvalsRequired: approvals,
    }),
  }

  action setGate(t: int, v: bool): bool = all {
    TASKS.contains(t),
    s' = s.with("gateAllows", s.gateAllows.set(t, v)),
  }

  action setAccess(u: str, a: str): bool = all {
    USERS.contains(u),
    Set("Write", "Triage", "Read", "None").contains(a),
    s' = s.with("access", s.access.set(u, a)),
  }

  // ---- Failure model ----

  action advance: bool = all {
    s.now < MAX_TIME,
    s' = s.with("now", s.now + 1),
  }

  action crash: bool = all {
    s.up,
    s' = s
      .with("up", false)
      .with("gateAllows", TASKS.mapBy(_ => false)),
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

  action staleRead: bool = all {
    s' = s.with("stale", true),
  }

  // Lost answer: the write stays pending and mergeSent stays unknown.
  action loseAnswer: bool = all {
    s.pending.kind != "",
    s' = s,
  }

  // ---- Step ----

  action step = {
    nondet t = TASKS.oneOf()
    nondet u = USERS.oneOf()
    val prHead = prOf(s, t).head
    val cand = s.queue.batch.candidate
    nondet sha = Set(s.nextSha, prHead, cand, s.base).filter(x => x > 0).oneOf()
    nondet base = Set(s.base, s.queue.batch.base, 1).filter(x => x >= 0).oneOf()
    nondet result = Set("green", "red", "pending").oneOf()
    nondet finding = Set("clear", "blocking").oneOf()
    nondet ok = Set(true, false).oneOf()
    nondet native = Set(true, false).oneOf()
    nondet unknown = Set(true, false).oneOf()
    nondet pushOk = Set(true, false).oneOf()
    nondet approvals = Set(true, false).oneOf()
    nondet reviewReq = Set(true, false).oneOf()
    nondet ciReq = Set(true, false).oneOf()
    nondet gate = Set(true, false).oneOf()
    nondet acc = Set("Write", "Triage", "Read", "None").oneOf()
    nondet ci2 = Set("green", "red").oneOf()
    any {
      publishDraft(t, s.nextSha),
      markFinished(t, if (prHead > 0) prHead else sha),
      ciReport(if (prHead > 0) prHead else sha, s.base, result),
      ciReport(if (cand > 0) cand else sha, s.base, result),
      runReview(t, if (prHead > 0) prHead else sha),
      reviewFinding(t, if (prHead > 0) prHead else sha, finding),
      promote(t),
      requestLand(u, t),
      withdrawLand(u, t),
      changePolicy(reviewReq, ciReq),
      enterLanding(t),
      revalidate(t),
      admit(t),
      buildBatch,
      batchCiReport(ci2),
      memberCiReport(t, ci2),
      baseCiReport(ci2),
      splitBatch,
      diagnoseBatch,
      dissolveBatch,
      ciTimeout,
      pushCandidate,
      prMerge(t),
      returnUnfit(t),
      refusedPush,
      resolveUnmerged(t),
      writeTakesEffect,
      writeAnswer(ok),
      observeMerged(t),
      cleanup(t),
      claim(t),
      personPush(t),
      personToggleDraft(t),
      personMerge(t),
      personPushBase,
      rebuildBatch,
      personApprove(t),
      personRequestChanges(t),
      changeRules(native, unknown, pushOk, approvals),
      setGate(t, gate),
      setAccess(u, acc),
      advance,
      crash,
      restart,
      githubDown,
      githubUpAgain,
      staleRead,
      loseAnswer,
    }
  }

  // ---- Invariants ----

  /// RL-I1: every sha the dispatcher puts on the base has green evidence
  /// on that exact sha; for the queue the candidate was built on the base
  /// it is pushed onto.
  val landsOnlyCheckedCommit = s.landedBy.indices().forall(i => {
    val e = s.landedBy[i]
    e.who != "dispatcher" or and {
      ciOf(s, e.checked).result == "green",
      e.task != 0 or e.builtOn == e.baseAtPush,
    }
  })

  /// RL-I2: no PR is admitted, or merged or pushed by the dispatcher,
  /// while it is draft.
  val noDraftLands = and {
    s.admitLog.indices().forall(i => not(s.admitLog[i].draft)),
    s.landLog.indices().forall(i => not(s.landLog[i].draft)),
  }

  /// RL-I3: with CI off, the dispatcher sends no merge and no push to the
  /// base.
  val noCiNoLanding = s.landLog.indices().forall(i => s.landLog[i].ciOn)

  /// RL-I4: in command mode every dispatcher landing of t happens while a
  /// land request from a writer is in force.
  val commandModeNeedsRequest = s.landLog.indices().forall(i => {
    val e = s.landLog[i]
    s.settings.mode == "auto" or (e.request and e.writer != "")
  })

  /// RL-I5: no merge or enqueue write is sent while the base requires the
  /// native queue at that moment.
  val nativeQueueRefused = and {
    s.landLog.indices().forall(i => not(s.landLog[i].native)),
    s.nativeWrites == 0,
  }

  /// RL-I6: a review never changes a head or a branch.
  val reviewerDoesNotWrite = s.reviewLog.indices().forall(i => {
    val e = s.reviewLog[i]
    e.headBefore == e.headAfter and e.baseBefore == e.baseAfter
  })

  /// RL-I7: with review on, a head whose latest review is blocking does
  /// not land.
  val blockingReviewBlocks = s.landLog.indices().forall(i => {
    val e = s.landLog[i]
    not(reviewNeeded(s, e.task)) or e.review != "blocking"
  })

  /// RL-I8: a landing of sha s uses evidence and review for s only.
  val newHeadNeedsNewEvidence = s.landLog.indices().forall(i => {
    val e = s.landLog[i]
    and {
      e.evidenceSha == e.sha or not(e.ciOn),
      e.reviewSha == e.sha,
    }
  })

  /// RL-I9: while mergeSent[t] is unknown, no second merge or push is
  /// sent for t, and its worktree and issue are not cleaned up.
  val noSecondMerge = and {
    s.mergeLog.indices().forall(i => not(s.mergeLog[i].second)),
    s.cleanLog.indices().forall(i => not(s.cleanLog[i].whileUnknown)),
  }

  /// RL-I10: done[t] only when GitHub shows the PR merged, by anyone, or
  /// the candidate on the base.
  val doneNeedsProof = s.doneLog.indices().forall(i => s.doneLog[i].proved) and
    TASKS.forall(t =>
      not(isDone(s, t)) or prOf(s, t).state == "merged" or
        s.landedBy.indices().exists(i => s.landedBy[i].who == "dispatcher")
    )

  /// RL-I11: a candidate with failing evidence is never pushed.
  val failingCandidateNotPushed = s.pushLog.indices().forall(i =>
    s.pushLog[i].evidence != "red"
  )

  /// RL-I12: when a full batch fails and its members pass alone on the
  /// same base, no member alone is returned to its agent, and the base is
  /// not called broken while its run is green.
  val interactionNotBlamed = s.diagLog.indices().forall(i => {
    val e = s.diagLog[i]
    not(e.fullFail and e.allAlonePass and e.baseGreen) or (
      not(e.blamed) and not(e.calledBroken)
    )
  })

  /// RL-I13: a new commit does not end a land request; only landing or a
  /// withdrawal does.
  val requestSurvivesFixes = s.requestLog.indices().forall(i =>
    Set("land", "withdraw").contains(s.requestLog[i].endedBy)
  )

  /// RL-I14: nothing lands with approvals missing or changes requested.
  val requirementsChecked = s.landLog.indices().forall(i => {
    val e = s.landLog[i]
    and {
      not(s.rules.approvalsRequired) or e.approvalsMet,
      not(e.changesRequested),
    }
  })

  /// RL-I15: a push or merge by a person to the base never pauses claiming.
  val baseMoveDoesNotPauseClaiming = s.pauseLog.indices().forall(i =>
    not(s.pauseLog[i].paused)
  ) and (not(s.claimingPaused) or s.pauseLog.length() == 0)

  /// RL-I16: landing uses the policy chosen at entry to the landing
  /// phase, and evidence revalidated against it (SL-I6).
  val policyAtEntry = s.landLog.indices().forall(i => {
    val e = s.landLog[i]
    e.revalidated and e.policy == e.landingPolicy and e.landingPolicy >= 0
  })

  val allInvariants = and {
    landsOnlyCheckedCommit,
    noDraftLands,
    noCiNoLanding,
    commandModeNeedsRequest,
    nativeQueueRefused,
    reviewerDoesNotWrite,
    blockingReviewBlocks,
    newHeadNeedsNewEvidence,
    noSecondMerge,
    doneNeedsProof,
    failingCandidateNotPushed,
    interactionNotBlamed,
    requestSurvivesFixes,
    requirementsChecked,
    baseMoveDoesNotPauseClaiming,
    policyAtEntry,
  }

  // ---- Liveness ----
  // Checked by `tests/landing_live.qnt`.

  /// F1 and F2 together: again and again the service is up while GitHub
  /// answers. A service that is down in every such moment can do nothing.
  temporal upWithGitHub = always(eventually(s.up and s.githubUp))

  // Time passes while a batch waits for CI.
  action ciTimePasses: bool = all {
    s.queue.batch.state == "waitingCi",
    s.now - s.queue.batch.startedAt < CI_LIMIT,
    advance,
  }

  // The next step of the queue.
  action queueForward: bool = any {
    buildBatch,
    diagnoseBatch,
    dissolveBatch,
    ciTimeout,
    pushCandidate,
    rebuildBatch,
    refusedPush,
  }

  // The next step of one task that waits to land.
  action taskForward(t: int): bool = any {
    prMerge(t),
    returnUnfit(t),
    resolveUnmerged(t),
    all { prOf(s, t).state == "merged", observeMerged(t) },
  }

  /// F2 for landing: GitHub answers a write that was sent.
  temporal answerFairness = {
    nondet ok = Set(true, false).oneOf()
    writeAnswer(ok)
  }.strongFair(Set(s))

  temporal serviceFairness = and {
    upWithGitHub,
    restart.weakFair(Set(s)),
    githubUpAgain.weakFair(Set(s)),
  }

  /// RL-L1 (F1, F2, F4): every admitted entry eventually lands, returns to
  /// its owner, or is reported to the operator, so the queue goes on to the
  /// next entry. While the checks of the base branch fail, nothing lands.
  temporal queueNeverStuck = and {
    serviceFairness,
    answerFairness,
    ciTimePasses.weakFair(Set(s)),
    queueForward.strongFair(Set(s)),
    TASKS.forall(t => taskForward(t).strongFair(Set(s))),
  }.implies(TASKS.forall(t =>
    inLine(s, t) leadsTo (
      isDone(s, t) or not(inLine(s, t)) or s.operatorTold.contains(t) or s.baseCi != "green"
    )
  ))

  /// RL-L2 (F1, F2): a PR that a person merged eventually makes its task done.
  temporal personMergeCompletes = and {
    serviceFairness,
    TASKS.forall(t => taskForward(t).strongFair(Set(s))),
  }.implies(TASKS.forall(t => prOf(s, t).state == "merged" leadsTo isDone(s, t)))

  /// RL-L3 (F1, F2): an unknown merge answer is eventually resolved by
  /// reading GitHub.
  temporal uncertainMergeResolves = and {
    serviceFairness,
    answerFairness,
    TASKS.forall(t => taskForward(t).strongFair(Set(s))),
  }.implies(TASKS.forall(t => mergeUnknown(s, t) leadsTo not(mergeUnknown(s, t))))

  // ---- Witnesses ----
  // `quint run --invariant=<name>Never` must find a counterexample.

  /// RL-W1: a task lands through the queue after /land.
  val landsByQueue = TASKS.exists(t =>
    isDone(s, t) and s.landLog.indices().exists(i =>
      s.landLog[i].task == t and s.landLog[i].method == "queue" and s.landLog[i].request
    )
  )

  val landsByQueueNever = not(landsByQueue)

  /// RL-W2: a task lands through the PR method in a repository that
  /// forbids direct pushes.
  val landsByPullRequest = TASKS.exists(t =>
    isDone(s, t) and not(s.rules.directPushAllowed) and s.landLog.indices().exists(i =>
      s.landLog[i].task == t and s.landLog[i].method == "pullRequest"
    )
  )

  val landsByPullRequestNever = not(landsByPullRequest)

  /// RL-W3: a batch is rebuilt after a person merges and then lands.
  val rebuiltAfterPersonMerge = s.rebuilt and TASKS.exists(t => isDone(s, t))

  val rebuiltAfterPersonMergeNever = not(rebuiltAfterPersonMerge)
}

// Bounds from the plan, broken flags off. Used by `quint run` and `quint verify`.
module landingMain {
  import landing(
    TASKS = Set(1, 2, 3),
    USERS = Set("writer", "triage"),
    ACCESS = Map("writer" -> "Write", "triage" -> "Triage"),
    WRITER = "writer",
    TRIAGE = "triage",
    BATCH_SIZE = 3,
    MAX_ROUNDS = 2,
    QUEUE_ATTEMPTS = 2,
    CI_LIMIT = 6,
    MAX_TIME = 12,
    MAX_SHA = 80,
    MAX_POLICY = 3,
    CI_ENABLED = true,
    REVIEW_ENABLED = false,
    METHOD = "queue",
    MODE = "command",
    LAND_UNCHECKED = false,
    LAND_DRAFT = false,
    LAND_WITHOUT_CI = false,
    LAND_WITHOUT_REQUEST = false,
    IGNORE_NATIVE_QUEUE = false,
    REVIEWER_WRITES = false,
    LAND_BLOCKING_REVIEW = false,
    REUSE_OLD_EVIDENCE = false,
    SECOND_MERGE = false,
    DONE_WITHOUT_PROOF = false,
    PUSH_FAILING = false,
    BLAME_INTERACTION = false,
    REQUEST_ENDS_ON_COMMIT = false,
    IGNORE_REQUIREMENTS = false,
    PAUSE_ON_PERSON_PUSH = false,
    SKIP_POLICY_REVALIDATE = false,
  ).*
}

// Owned claims: docs/plans/20261223-owned-claims.md, section Model.
// Shared terms, failure model, and fairness: docs/plans/20261224-formal-model.md.
//
// Each action is `all { canX(s, ...), s' = ... }`, so tests can check that an
// action is refused with `expect(not(canX(s, ...)))` and go on.
//
// Liveness OC-L1 to OC-L3 is named here; checking it needs fairness and
// `quint verify --temporal`.
module claims {
  const INSTANCES: Set[str]
  const GENERAL: str
  // Labels each instance takes.
  const TAKES: str -> Set[str]
  const TASKS: Set[int]
  // Instance label of each ticket; "" when it has none.
  const LABEL: int -> str
  const USERS: Set[str]
  // Access of each user: Write, Triage, Read, or None.
  const ACCESS: str -> str
  const LIMIT: int
  const DAY: int
  const MAX_TIME: int
  const MAX_OPS: int
  const MAX_POLICY: int
  // Broken variants that the tests expect to violate an invariant.
  const SETTLE_BY_OBSERVATION: bool
  const NOTICE_WITHOUT_CAS: bool
  const LAND_WITHOUT_FULL_RESERVE: bool
  const LAND_WITHOUT_ROLE: bool
  const COLLECT_WITHOUT_ROLE: bool
  const ADOPT_WRONG_OWNER: bool
  const PROVISION_BEFORE_COMMIT: bool
  const RELEASE_TO_ABSENT: bool
  const COMMIT_SKIPS_GEN: bool
  const REGISTER_WITHOUT_OWNER: bool
  const SILENCE_STEALS: bool
  const COMMIT_DROPS_UNPUSHED: bool
  const COMMIT_RESELECTS_POLICY: bool
  const PROVISION_CHAT_HELD: bool
  const CLAIM_UNFIT: bool
  const RECLAIM_SAME_ATTEMPT: bool

  type Status = Absent | Active | Ended

  type HandoverRec = {
    from: str,
    to: str,
    gen: int,
    phase: int,
    policy: int,
    checkpointed: bool,
  }

  type Handover = NoHandover | Pending(HandoverRec)

  // The record in refs/fedor/claims/<task>.
  type Claim = {
    status: Status,
    owner: str,
    attempt: int,
    gen: int,
    phase: int,
    policy: int,
    handover: Handover,
    ops: Set[int],
    // The silence period last announced: the instance and its last activity.
    notice: (str, int),
    // Exact commit the owner marked ready to land; 0 when none.
    readySha: int,
    readyGen: int,
    readyAttempt: int,
  }

  // A registered dispatcher write. `conditional` writes carry the claim
  // version they expect, so GitHub rejects them once the claim changed (AS2).
  type Op = {
    task: int,
    owner: str,
    attempt: int,
    gen: int,
    conditional: bool,
    applied: bool,
    answered: bool,
    // publish, land, cleanup, or labels.
    kind: str,
  }

  type Held = { inst: str, task: int, attempt: int, gen: int }

  type Write = {
    task: int,
    owner: str,
    opAttempt: int,
    opGen: int,
    claimAttempt: int,
    claimGen: int,
  }

  type Start = {
    task: int,
    inst: str,
    attempt: int,
    gen: int,
    claimOwner: str,
    claimAttempt: int,
    claimGen: int,
    chatHeld: bool,
  }

  type Commit = {
    task: int,
    attempt: int,
    fromGen: int,
    toGen: int,
    requested: bool,
    phase: int,
    policy: int,
    snapPhase: int,
    snapPolicy: int,
  }

  type ClaimEvent = { task: int, inst: str, attempt: int, fits: bool }

  type Registration = {
    task: int,
    inst: str,
    attempt: int,
    gen: int,
    claimOwner: str,
    claimAttempt: int,
    claimGen: int,
    pending: bool,
  }

  type QueueEntry = { task: int, sha: int, gen: int, owner: str }

  type LandSend = {
    lander: str,
    roleHolder: str,
    members: Set[int],
    owners: Set[str],
    allReserved: bool,
  }

  type LandOk = { members: Set[int], owners: Set[str] }

  type State = {
    now: int,
    up: str -> bool,
    lastActive: str -> int,
    // Active SDLC policy version.
    policy: int,
    claims: int -> Claim,
    // Tickets with a start signal from a writer.
    ready: Set[int],
    needsInput: Set[int],
    chatHeld: Set[int],
    ops: int -> Op,
    // Tasks each instance believes it owns. Instance durable.
    held: Set[Held],
    // Live harness sessions; they can outlive their service (FM5).
    sessions: Set[(str, int)],
    // Work in a worktree that is not on GitHub yet.
    unpushed: Set[(str, int)],
    rescued: Set[(str, int)],
    // History, for the invariants only.
    announced: Set[(int, str, int)],
    notices: List[(int, str, int)],
    applied: List[Write],
    starts: List[Start],
    commits: List[Commit],
    claimLog: List[ClaimEvent],
    regs: List[Registration],
    // Holders of landing, general, and ingress.
    roles: str -> str,
    head: int -> int,
    draft: int -> bool,
    queued: Set[QueueEntry],
    batch: Set[int],
    batchSent: bool,
    // Task to the generation reserved for the current batch.
    reserved: int -> int,
    landSends: List[LandSend],
    landOks: List[LandOk],
    collectors: List[str],
    landed: Set[int],
    returned: Set[int],
    cmds: Set[int],
  }

  var s: State

  // ---- Helpers ----

  pure val emptyClaim: Claim = {
    status: Absent,
    owner: "",
    attempt: 0,
    gen: 0,
    phase: 0,
    policy: 0,
    handover: NoHandover,
    ops: Set(),
    notice: ("", -1),
    readySha: 0,
    readyGen: -1,
    readyAttempt: -1,
  }

  pure val noHandover: HandoverRec = {
    from: "",
    to: "",
    gen: -1,
    phase: 0,
    policy: 0,
    checkpointed: false,
  }

  pure val noOp: Op = {
    task: -1,
    owner: "",
    attempt: -1,
    gen: -1,
    conditional: false,
    applied: true,
    answered: true,
    kind: "publish",
  }

  pure def isPending(c: Claim): bool = c.handover != NoHandover

  pure def handoverOf(c: Claim): HandoverRec = match c.handover {
    | NoHandover => noHandover
    | Pending(h) => h
  }

  pure def opOf(st: State, n: int): Op =
    if (st.ops.keys().contains(n)) st.ops.get(n) else noOp

  pure def claimOf(st: State, t: int): Claim =
    if (st.claims.keys().contains(t)) st.claims.get(t) else emptyClaim

  pure def isUp(st: State, i: str): bool =
    st.up.keys().contains(i) and st.up.get(i)

  pure def silent(st: State, i: str): bool = st.now - st.lastActive.get(i) >= DAY

  pure def takers(l: str): Set[str] = INSTANCES.filter(i => TAKES.get(i).contains(l))

  pure def fits(st: State, i: str, t: int): bool = {
    val l = LABEL.get(t)
    val ts = takers(l)
    if (l == "" or ts.size() == 0) i == GENERAL
    else ts.contains(i) or (i == GENERAL and ts.forall(j => silent(st, j)))
  }

  // The claim lets `i` write for the attempt and generation it holds.
  pure def allowsWrite(c: Claim, i: str, attempt: int, gen: int): bool = and {
    c.status == Active,
    c.owner == i,
    c.attempt == attempt,
    c.gen == gen,
    not(isPending(c)),
  }

  pure def currentHold(st: State, i: str, t: int): Set[Held] = {
    val c = claimOf(st, t)
    st.held.filter(h => h.inst == i and h.task == t and h.attempt == c.attempt and h.gen == c.gen)
  }

  pure def holdsCurrent(st: State, i: str, t: int): bool = currentHold(st, i, t).size() > 0

  pure def holdsAny(st: State, i: str, t: int): bool =
    st.held.exists(h => h.inst == i and h.task == t)

  // `i` is up, holds the claim's attempt and generation, and may write.
  pure def ownerMayWrite(st: State, i: str, t: int): bool = {
    val c = claimOf(st, t)
    isUp(st, i) and holdsCurrent(st, i, t) and allowsWrite(c, i, c.attempt, c.gen)
  }

  pure def holdsRole(st: State, r: str, i: str): bool =
    st.roles.keys().contains(r) and st.roles.get(r) == i

  pure def hasWrite(u: str): bool =
    USERS.contains(u) and ACCESS.keys().contains(u) and ACCESS.get(u) == "Write"

  // A landing reservation is valid while the claim stays at that attempt
  // and generation and no handover is pending. The lander need not own it.
  pure def allowsLand(c: Claim, attempt: int, gen: int): bool = and {
    c.status == Active,
    c.attempt == attempt,
    c.gen == gen,
    not(isPending(c)),
  }

  pure def readyCurrent(st: State, t: int): bool = {
    val c = claimOf(st, t)
    and {
      c.status == Active,
      c.readySha > 0,
      c.readySha == st.head.get(t),
      c.readyGen == c.gen,
      c.readyAttempt == c.attempt,
      not(st.draft.get(t)),
    }
  }

  pure def reservedAtCurrent(st: State, t: int): bool = {
    val c = claimOf(st, t)
    and {
      st.reserved.keys().contains(t),
      st.reserved.get(t) == c.gen,
      allowsLand(c, c.attempt, c.gen),
      c.readySha == st.head.get(t),
      c.readyGen == c.gen,
    }
  }

  pure def batchReserved(st: State): bool =
    st.batch.size() > 0 and st.batch.forall(t => reservedAtCurrent(st, t))

  pure def batchOwners(st: State): Set[str] =
    st.batch.map(t => claimOf(st, t).owner)

  pure def landOpIds(st: State, t: int): Set[int] =
    claimOf(st, t).ops.filter(n => opOf(st, n).kind == "land")

  pure def clearLandOps(st: State, members: Set[int]): State = {
    val ids = members.fold(Set(), (acc, t) => acc.union(landOpIds(st, t)))
    val claims1 = members.fold(st.claims, (m, t) => {
      val c = if (m.keys().contains(t)) m.get(t) else emptyClaim
      m.set(t, c.with("ops", c.ops.exclude(landOpIds(st, t))))
    })
    val ops1 = ids.fold(st.ops, (m, n) =>
      if (m.keys().contains(n)) m.set(n, m.get(n).with("answered", true)) else m
    )
    st.with("claims", claims1).with("ops", ops1)
  }

  pure def staleHolds(st: State, i: str, t: int): Set[Held] = {
    val c = claimOf(st, t)
    st.held.filter(h => h.inst == i and h.task == t and (h.attempt != c.attempt or h.gen != c.gen))
  }

  pure def setClaim(st: State, t: int, c: Claim): State =
    st.with("claims", st.claims.set(t, c))

  pure def startRecord(st: State, i: str, t: int): Start = {
    val c = claimOf(st, t)
    {
      task: t,
      inst: i,
      attempt: c.attempt,
      gen: c.gen,
      claimOwner: c.owner,
      claimAttempt: c.attempt,
      claimGen: c.gen,
      chatHeld: st.chatHeld.contains(t),
    }
  }

  // ---- Initial state ----

  action init = s' = {
    now: 0,
    up: INSTANCES.mapBy(_ => true),
    lastActive: INSTANCES.mapBy(_ => 0),
    policy: 1,
    claims: TASKS.mapBy(_ => emptyClaim),
    ready: TASKS,
    needsInput: Set(),
    chatHeld: Set(),
    ops: Map(),
    held: Set(),
    sessions: Set(),
    unpushed: Set(),
    rescued: Set(),
    announced: Set(),
    notices: List(),
    applied: List(),
    starts: List(),
    commits: List(),
    claimLog: List(),
    regs: List(),
    roles: Map("landing" -> GENERAL, "general" -> GENERAL, "ingress" -> GENERAL),
    head: TASKS.mapBy(_ => 0),
    draft: TASKS.mapBy(_ => true),
    queued: Set(),
    batch: Set(),
    batchSent: false,
    reserved: Map(),
    landSends: List(),
    landOks: List(),
    collectors: List(),
    landed: Set(),
    returned: Set(),
    cmds: Set(),
  }

  // ---- Claiming ----

  // Claim step 2: create the ref (AS1), or update an `ended` record (AS2).
  // The update keeps the silence notice, so a release and a new claim within
  // one silence period do not produce a second notice. An instance whose own
  // record says it is silent writes its record first: otherwise a task claimed
  // again in that silence period would get no notice.
  pure def canClaim(st: State, i: str, t: int): bool = and {
    isUp(st, i),
    not(silent(st, i)),
    st.ready.contains(t),
    claimOf(st, t).status != Active,
    CLAIM_UNFIT or fits(st, i, t),
    st.held.filter(h => h.inst == i).size() < LIMIT,
  }

  action claim(i: str, t: int): bool = {
    val c = claimOf(s, t)
    val attempt = if (RECLAIM_SAME_ATTEMPT) c.attempt else c.attempt + 1
    all {
      canClaim(s, i, t),
      s' = setClaim(s, t, emptyClaim
          .with("status", Active)
          .with("owner", i)
          .with("attempt", attempt)
          .with("policy", s.policy)
          .with("notice", c.notice))
        .with("held", s.held.union(Set({ inst: i, task: t, attempt: attempt, gen: 0 })))
        .with("claimLog", s.claimLog.append({ task: t, inst: i, attempt: attempt, fits: fits(s, i, t) }))
        .with("head", s.head.set(t, 1))
        .with("draft", s.draft.set(t, true))
        .with("landed", s.landed.exclude(Set(t)))
        .with("returned", s.returned.exclude(Set(t))),
    }
  }

  // Claim step 3: the claim label, the start label removed, the comment.
  pure def canAnnounce(st: State, i: str, t: int): bool =
    ownerMayWrite(st, i, t) and not(st.announced.contains((t, i, claimOf(st, t).attempt)))

  action announce(i: str, t: int): bool = all {
    canAnnounce(s, i, t),
    s' = s
      .with("ready", s.ready.exclude(Set(t)))
      .with("announced", s.announced.union(Set((t, i, claimOf(s, t).attempt)))),
  }

  // Claim step 4, or a receiver starting after the commit.
  pure def canProvision(st: State, i: str, t: int): bool = {
    val c = claimOf(st, t)
    and {
      PROVISION_BEFORE_COMMIT or ownerMayWrite(st, i, t),
      PROVISION_BEFORE_COMMIT or c.gen > 0 or st.announced.contains((t, i, c.attempt)),
      PROVISION_CHAT_HELD or not(st.chatHeld.contains(t)),
      not(st.sessions.contains((i, t))),
    }
  }

  action provision(i: str, t: int): bool = all {
    canProvision(s, i, t),
    s' = s
      .with("sessions", s.sessions.union(Set((i, t))))
      .with("starts", s.starts.append(startRecord(s, i, t))),
  }

  // On start an instance continues only the tasks whose claim names it.
  pure def canAdopt(st: State, i: str, t: int): bool = {
    val c = claimOf(st, t)
    and {
      isUp(st, i),
      c.status == Active,
      ADOPT_WRONG_OWNER or c.owner == i,
      not(isPending(c)),
      not(holdsCurrent(st, i, t)),
    }
  }

  action adopt(i: str, t: int): bool = {
    val c = claimOf(s, t)
    all {
      canAdopt(s, i, t),
      s' = s.with("held", s.held.union(Set({ inst: i, task: t, attempt: c.attempt, gen: c.gen }))),
    }
  }

  // A session produces work in its worktree, whether its service is up or not.
  action work(i: str, t: int): bool = all {
    s.sessions.contains((i, t)),
    s' = s.with("unpushed", s.unpushed.union(Set((i, t)))),
  }

  action stopSession(i: str, t: int): bool = all {
    s.sessions.contains((i, t)),
    s' = s.with("sessions", s.sessions.exclude(Set((i, t)))),
  }

  // The task ends: mark the claim `ended` and keep the last attempt.
  pure def canRelease(st: State, i: str, t: int): bool = and {
    ownerMayWrite(st, i, t),
    claimOf(st, t).ops.size() == 0,
    not(st.unpushed.contains((i, t))),
    not(st.sessions.contains((i, t))),
  }

  action release(i: str, t: int): bool = all {
    canRelease(s, i, t),
    s' = setClaim(s, t, claimOf(s, t).with("status", if (RELEASE_TO_ABSENT) Absent else Ended))
      .with("held", s.held.exclude(currentHold(s, i, t)))
      .with("needsInput", s.needsInput.exclude(Set(t))),
  }

  // A writer gives a new start signal for a ticket that is not active.
  action startSignal(t: int): bool = all {
    claimOf(s, t).status != Active,
    not(s.ready.contains(t)),
    s' = s.with("ready", s.ready.union(Set(t))),
  }

  // Entry to the next phase saves the active policy version on the claim.
  pure def canEnterPhase(st: State, i: str, t: int): bool =
    ownerMayWrite(st, i, t) and claimOf(st, t).phase < 3

  action enterPhase(i: str, t: int): bool = {
    val c = claimOf(s, t)
    all {
      canEnterPhase(s, i, t),
      s' = setClaim(s, t, c.with("phase", c.phase + 1).with("policy", s.policy)),
    }
  }

  action policyChange: bool = all {
    s.policy < MAX_POLICY,
    s' = s.with("policy", s.policy + 1),
  }

  // ---- Shared writes (FM2) ----

  // Atomic handover step 2: register a write against the held generation.
  pure def canRegister(st: State, i: str, t: int): bool =
    st.ops.keys().size() < MAX_OPS and (REGISTER_WITHOUT_OWNER or ownerMayWrite(st, i, t))

  action register(i: str, t: int, conditional: bool): bool = {
    val c = claimOf(s, t)
    val n = s.ops.keys().size()
    all {
      canRegister(s, i, t),
      s' = setClaim(s, t, c.with("ops", c.ops.union(Set(n))))
        .with("ops", s.ops.put(n, {
          task: t,
          owner: i,
          attempt: c.attempt,
          gen: c.gen,
          conditional: conditional,
          applied: false,
          answered: false,
          kind: "publish",
        }))
        .with("regs", s.regs.append({
          task: t,
          inst: i,
          attempt: c.attempt,
          gen: c.gen,
          claimOwner: c.owner,
          claimAttempt: c.attempt,
          claimGen: c.gen,
          pending: isPending(c),
        })),
    }
  }

  // GitHub applies a write whose answer has not reached its sender. A plain
  // write can take effect at any later step; a conditional one only while
  // its expected claim version holds.
  pure def canApply(st: State, n: int): bool = {
    val op = opOf(st, n)
    and {
      st.ops.keys().contains(n),
      not(op.applied),
      not(op.answered),
      if (op.kind == "land") allowsLand(claimOf(st, op.task), op.attempt, op.gen)
      else (not(op.conditional) or allowsWrite(claimOf(st, op.task), op.owner, op.attempt, op.gen)),
    }
  }

  action apply(n: int): bool = {
    val op = opOf(s, n)
    val c = claimOf(s, op.task)
    all {
      canApply(s, n),
      s' = s
        .with("ops", s.ops.set(n, op.with("applied", true)))
        .with("unpushed", s.unpushed.exclude(Set((op.owner, op.task))))
        .with("head", if (op.kind == "publish") s.head.set(op.task, s.head.get(op.task) + 1) else s.head)
        .with("applied", s.applied.append({
          task: op.task,
          owner: op.owner,
          opAttempt: op.attempt,
          opGen: op.gen,
          claimAttempt: c.attempt,
          claimGen: c.gen,
        })),
    }
  }

  // The sender learns the result. After that the write cannot take effect.
  pure def canAnswer(st: State, n: int): bool = {
    val op = opOf(st, n)
    st.ops.keys().contains(n) and isUp(st, op.owner) and not(op.answered)
  }

  action answer(n: int): bool = all {
    canAnswer(s, n),
    s' = s.with("ops", s.ops.set(n, opOf(s, n).with("answered", true))),
  }

  // A registered write is settled by a definite answer, or when it is
  // conditional and its condition no longer holds.
  pure def canSettle(st: State, i: str, n: int): bool = {
    val op = opOf(st, n)
    val c = claimOf(st, op.task)
    val cannotApply = op.conditional and (
      if (op.kind == "land") not(allowsLand(c, op.attempt, op.gen))
      else not(allowsWrite(c, op.owner, op.attempt, op.gen))
    )
    val observedAbsent = SETTLE_BY_OBSERVATION and not(op.applied)
    and {
      isUp(st, i),
      st.ops.keys().contains(n),
      c.ops.contains(n),
      op.answered or cannotApply or observedAbsent,
    }
  }

  action settle(i: str, n: int): bool = {
    val op = opOf(s, n)
    val c = claimOf(s, op.task)
    all {
      canSettle(s, i, n),
      s' = setClaim(s, op.task, c.with("ops", c.ops.exclude(Set(n)))),
    }
  }

  // ---- Handover ----

  // Atomic handover step 1. A receiver without an instance record is refused.
  pure def canRequestTransfer(st: State, u: str, t: int, receiver: str, cmd: int): bool = {
    val c = claimOf(st, t)
    and {
      hasWrite(u),
      not(st.cmds.contains(cmd)),
      INSTANCES.contains(receiver),
      c.status == Active,
      not(isPending(c)),
      receiver != c.owner,
    }
  }

  action requestTransfer(u: str, t: int, receiver: str, cmd: int): bool = {
    val c = claimOf(s, t)
    all {
      canRequestTransfer(s, u, t, receiver, cmd),
      s' = setClaim(s, t, c.with("handover", Pending({
        from: c.owner,
        to: receiver,
        gen: c.gen,
        phase: c.phase,
        policy: c.policy,
        checkpointed: false,
      }))).with("cmds", s.cmds.union(Set(cmd))),
    }
  }

  // Step 3, reachable owner: stop the run and record the checkpoint.
  pure def canCheckpoint(st: State, t: int): bool = {
    val c = claimOf(st, t)
    isPending(c) and not(handoverOf(c).checkpointed) and isUp(st, handoverOf(c).from)
  }

  action checkpoint(t: int): bool = {
    val c = claimOf(s, t)
    val h = handoverOf(c)
    all {
      canCheckpoint(s, t),
      s' = setClaim(s, t, c.with("handover", Pending(h.with("checkpointed", true))))
        .with("sessions", s.sessions.exclude(Set((h.from, t)))),
    }
  }

  // Step 3, silent owner: the last confirmed checkpoint, only with no
  // unsettled write.
  pure def canCheckpointSilent(st: State, i: str, t: int): bool = {
    val c = claimOf(st, t)
    val h = handoverOf(c)
    and {
      isUp(st, i),
      isPending(c),
      not(h.checkpointed),
      not(isUp(st, h.from)),
      c.ops.size() == 0,
    }
  }

  action checkpointSilent(i: str, t: int): bool = {
    val c = claimOf(s, t)
    all {
      canCheckpointSilent(s, i, t),
      s' = setClaim(s, t, c.with("handover", Pending(handoverOf(c).with("checkpointed", true)))),
    }
  }

  // Step 4: the receiver commits the new owner and the next generation.
  pure def canCommit(st: State, t: int): bool = {
    val c = claimOf(st, t)
    val h = handoverOf(c)
    and {
      isPending(c),
      h.checkpointed,
      h.gen == c.gen,
      c.ops.size() == 0,
      isUp(st, h.to),
      not(silent(st, h.to)),
    }
  }

  action commit(t: int): bool = {
    val c = claimOf(s, t)
    val h = handoverOf(c)
    all {
      canCommit(s, t),
      s' = setClaim(s, t, c
          .with("owner", h.to)
          .with("gen", if (COMMIT_SKIPS_GEN) c.gen + 2 else c.gen + 1)
          .with("policy", if (COMMIT_RESELECTS_POLICY) s.policy else c.policy)
          .with("handover", NoHandover))
        .with("held", if (COMMIT_DROPS_UNPUSHED) s.held.exclude(s.held.filter(x => x.inst == h.from and x.task == t)) else s.held)
        .with("commits", s.commits.append({
          task: t,
          attempt: c.attempt,
          fromGen: c.gen,
          toGen: if (COMMIT_SKIPS_GEN) c.gen + 2 else c.gen + 1,
          requested: true,
          phase: c.phase,
          policy: if (COMMIT_RESELECTS_POLICY) s.policy else c.policy,
          snapPhase: h.phase,
          snapPolicy: h.policy,
        })),
    }
  }

  // A handover restores the old owner only before a commit. Its registered
  // writes stay as they are.
  pure def canAbort(st: State, t: int): bool =
    isPending(claimOf(st, t))

  action abort(t: int): bool = all {
    canAbort(s, t),
    s' = setClaim(s, t, claimOf(s, t).with("handover", NoHandover)),
  }

  // An old owner that reads a newer claim stops, and saves unsent work on a
  // separate branch without touching the new owner's head.
  pure def canStaleReturn(st: State, i: str, t: int): bool =
    isUp(st, i) and staleHolds(st, i, t).size() > 0

  action staleReturn(i: str, t: int): bool = {
    val hasWork = s.unpushed.contains((i, t))
    all {
      canStaleReturn(s, i, t),
      s' = s
        .with("held", s.held.exclude(staleHolds(s, i, t)))
        .with("sessions", s.sessions.exclude(Set((i, t))))
        .with("unpushed", s.unpushed.exclude(Set((i, t))))
        .with("rescued", if (hasWork) s.rescued.union(Set((i, t))) else s.rescued),
    }
  }

  // ---- Landing ----

  // The owner finished the landing checks and records the exact commit.
  pure def canPromote(st: State, i: str, t: int): bool =
    ownerMayWrite(st, i, t) and st.draft.get(t) and st.head.get(t) > 0

  action promote(i: str, t: int): bool = all {
    canPromote(s, i, t),
    s' = s.with("draft", s.draft.set(t, false)),
  }

  pure def canMarkReadyToLand(st: State, i: str, t: int, sha: int): bool =
    ownerMayWrite(st, i, t) and sha > 0 and sha == st.head.get(t) and claimOf(st, t).ops.size() == 0

  action markReadyToLand(i: str, t: int, sha: int): bool = {
    val c = claimOf(s, t)
    all {
      canMarkReadyToLand(s, i, t, sha),
      s' = setClaim(s, t, c.with("readySha", sha).with("readyGen", c.gen).with("readyAttempt", c.attempt))
        .with("draft", s.draft.set(t, false))
        .with("returned", s.returned.exclude(Set(t))),
    }
  }

  // The landing instance takes a current, non-draft ready claim into the queue.
  pure def canEnqueue(st: State, l: str, t: int): bool = and {
    isUp(st, l),
    LAND_WITHOUT_ROLE or holdsRole(st, "landing", l),
    readyCurrent(st, t),
    not(st.queued.exists(e => e.task == t)),
    not(st.batch.contains(t)),
    not(st.batchSent),
    not(st.landed.contains(t)),
  }

  action enqueue(l: str, t: int): bool = {
    val c = claimOf(s, t)
    all {
      canEnqueue(s, l, t),
      s' = s
        .with("queued", s.queued.union(Set({
          task: t,
          sha: c.readySha,
          gen: c.gen,
          owner: c.owner,
        })))
        .with("batch", s.batch.union(Set(t))),
    }
  }

  // One landing tick takes every current ready claim into the queue.
  pure def canEnqueueReady(st: State, l: str): bool =
    TASKS.exists(t => canEnqueue(st, l, t))

  action enqueueReady(l: str): bool = {
    val add = TASKS.filter(t => canEnqueue(s, l, t))
    all {
      canEnqueueReady(s, l),
      s' = s
        .with("queued", s.queued.union(add.map(t => {
          val c = claimOf(s, t)
          { task: t, sha: c.readySha, gen: c.gen, owner: c.owner }
        })))
        .with("batch", s.batch.union(add)),
    }
  }

  pure def canFormBatch(st: State, l: str): bool = and {
    isUp(st, l),
    LAND_WITHOUT_ROLE or holdsRole(st, "landing", l),
    st.batch.size() == 0,
    st.queued.size() > 0,
  }

  action formBatch(l: str): bool = all {
    canFormBatch(s, l),
    s' = s
      .with("batch", s.queued.map(e => e.task))
      .with("reserved", Map())
      .with("batchSent", false),
  }

  // One AS2 update per member: register a land op at the current generation.
  pure def canReserve(st: State, l: str, t: int): bool = {
    val c = claimOf(st, t)
    and {
      isUp(st, l),
      LAND_WITHOUT_ROLE or holdsRole(st, "landing", l),
      st.batch.contains(t),
      not(st.batchSent),
      not(st.reserved.keys().contains(t)),
      st.ops.keys().size() < MAX_OPS,
      allowsLand(c, c.attempt, c.gen),
      st.queued.exists(e => e.task == t and e.gen == c.gen and e.sha == c.readySha),
      c.readyGen == c.gen,
      c.readyAttempt == c.attempt,
      c.readySha == st.head.get(t),
    }
  }

  action reserve(l: str, t: int): bool = {
    val c = claimOf(s, t)
    val n = s.ops.keys().size()
    all {
      canReserve(s, l, t),
      s' = setClaim(s, t, c.with("ops", c.ops.union(Set(n))))
        .with("ops", s.ops.put(n, {
          task: t,
          owner: l,
          attempt: c.attempt,
          gen: c.gen,
          conditional: true,
          applied: false,
          answered: false,
          kind: "land",
        }))
        .with("reserved", s.reserved.put(t, c.gen)),
    }
  }

  pure def canLandWrite(st: State, l: str): bool = and {
    isUp(st, l),
    LAND_WITHOUT_ROLE or holdsRole(st, "landing", l),
    st.batch.size() > 0,
    not(st.batchSent),
    LAND_WITHOUT_FULL_RESERVE or batchReserved(st),
  }

  action landWrite(l: str): bool = {
    val members = s.batch
    val owners = batchOwners(s)
    val cleared = clearLandOps(s, members)
    all {
      canLandWrite(s, l),
      s' = cleared
        .with("batchSent", false)
        .with("landSends", s.landSends.append({
          lander: l,
          roleHolder: s.roles.get("landing"),
          members: members,
          owners: owners,
          allReserved: batchReserved(s),
        }))
        .with("landOks", s.landOks.append({ members: members, owners: owners }))
        .with("landed", s.landed.union(members))
        .with("queued", s.queued.filter(e => not(members.contains(e.task))))
        .with("batch", Set())
        .with("reserved", Map()),
    }
  }

  pure def canLandSucceed(st: State, l: str): bool = and {
    isUp(st, l),
    LAND_WITHOUT_ROLE or holdsRole(st, "landing", l),
    st.batchSent,
    st.batch.size() > 0,
  }

  action landSucceed(l: str): bool = {
    val members = s.batch
    val cleared = clearLandOps(s, members)
    all {
      canLandSucceed(s, l),
      s' = cleared
        .with("landOks", s.landOks.append({ members: members, owners: batchOwners(s) }))
        .with("landed", s.landed.union(members))
        .with("queued", s.queued.filter(e => not(members.contains(e.task))))
        .with("batch", Set())
        .with("reserved", Map())
        .with("batchSent", false),
    }
  }

  // A failed landing writes the reason on the current claim; the owner
  // gives the task back to its agent.
  pure def canLandFail(st: State, l: str, t: int): bool = and {
    isUp(st, l),
    LAND_WITHOUT_ROLE or holdsRole(st, "landing", l),
    st.batch.contains(t) or st.queued.exists(e => e.task == t),
  }

  action landFail(l: str, t: int): bool = {
    val c = claimOf(s, t)
    val members = if (s.batch.contains(t)) Set(t) else Set()
    val cleared = if (members.size() > 0) clearLandOps(s, members) else s
    all {
      canLandFail(s, l, t),
      s' = setClaim(cleared, t, claimOf(cleared, t)
          .with("readySha", 0)
          .with("readyGen", -1)
          .with("readyAttempt", -1))
        .with("queued", s.queued.filter(e => e.task != t))
        .with("batch", s.batch.exclude(Set(t)))
        .with("reserved", s.reserved.keys().exclude(Set(t)).mapBy(k => s.reserved.get(k)))
        .with("returned", s.returned.union(Set(t)))
        .with("needsInput", s.needsInput.union(Set(t)))
        .with("batchSent", if (s.batch.exclude(Set(t)).size() == 0) false else s.batchSent),
    }
  }

  // After a partial reservation, drop land ops that have not executed.
  pure def canClearBatch(st: State, l: str): bool = and {
    isUp(st, l),
    LAND_WITHOUT_ROLE or holdsRole(st, "landing", l),
    st.batch.size() > 0,
    not(st.batchSent),
  }

  action clearBatch(l: str): bool = {
    val cleared = clearLandOps(s, s.batch)
    all {
      canClearBatch(s, l),
      s' = cleared
        .with("batch", Set())
        .with("reserved", Map())
        .with("batchSent", false),
    }
  }

  // If the landing instance has been silent for a day, ready tasks get
  // needs-input. Nobody takes the role automatically.
  pure def canMarkLandingSilent(st: State, j: str, t: int): bool = {
    val lander = st.roles.get("landing")
    and {
      isUp(st, j),
      j != lander,
      silent(st, lander),
      readyCurrent(st, t) or claimOf(st, t).readySha > 0,
      claimOf(st, t).status == Active,
    }
  }

  action markLandingSilent(j: str, t: int): bool = all {
    canMarkLandingSilent(s, j, t),
    s' = s.with("needsInput", s.needsInput.union(Set(t))),
  }

  // ---- Ingress ----

  pure def canCollect(st: State, i: str): bool =
    isUp(st, i) and (COLLECT_WITHOUT_ROLE or holdsRole(st, "ingress", i))

  action collect(i: str): bool = all {
    canCollect(s, i),
    s' = s.with("collectors", s.collectors.append(i)),
  }

  // ---- Silence ----

  action heartbeat(i: str): bool = {
    val own = s.needsInput.filter(t => claimOf(s, t).owner == i)
    all {
      isUp(s, i),
      s' = s
        .with("lastActive", s.lastActive.set(i, s.now))
        .with("needsInput", s.needsInput.exclude(own)),
    }
  }

  // The general instance, or any other when it is silent, marks the tasks of
  // a silent owner. The notice is recorded on the claim first (AS2).
  pure def canMarkSilent(st: State, j: str, t: int): bool = {
    val c = claimOf(st, t)
    and {
      isUp(st, j),
      c.status == Active,
      j != c.owner,
      j == GENERAL or silent(st, GENERAL),
      silent(st, c.owner),
      NOTICE_WITHOUT_CAS or c.notice != (c.owner, st.lastActive.get(c.owner)),
    }
  }

  action markSilent(j: str, t: int): bool = {
    val c = claimOf(s, t)
    val period = (c.owner, s.lastActive.get(c.owner))
    all {
      canMarkSilent(s, j, t),
      s' = setClaim(s, t, c.with("notice", period))
        .with("needsInput", s.needsInput.union(Set(t)))
        .with("notices", s.notices.append((t, period._1, period._2)))
        .with("commits", if (SILENCE_STEALS) s.commits.append({
          task: t,
          attempt: c.attempt,
          fromGen: c.gen,
          toGen: c.gen,
          requested: false,
          phase: c.phase,
          policy: c.policy,
          snapPhase: c.phase,
          snapPolicy: c.policy,
        }) else s.commits),
    }
  }

  // ---- Environment ----

  action advance: bool = all {
    s.now < MAX_TIME,
    s' = s.with("now", s.now + 1),
  }

  action crash(i: str): bool = all {
    isUp(s, i),
    s' = s.with("up", s.up.set(i, false)),
  }

  action restart(i: str): bool = all {
    not(isUp(s, i)),
    s' = s.with("up", s.up.set(i, true)),
  }

  action handoff(t: int): bool = all {
    not(s.chatHeld.contains(t)),
    s' = s.with("chatHeld", s.chatHeld.union(Set(t))),
  }

  action releaseChat(t: int): bool = all {
    s.chatHeld.contains(t),
    s' = s.with("chatHeld", s.chatHeld.exclude(Set(t))),
  }

  action step = {
    nondet i = INSTANCES.oneOf()
    nondet j = INSTANCES.oneOf()
    nondet t = TASKS.oneOf()
    nondet n = 0.to(MAX_OPS - 1).oneOf()
    nondet conditional = Set(true, false).oneOf()
    nondet u = USERS.oneOf()
    nondet cmd = 0.to(7).oneOf()
    any {
      claim(i, t),
      announce(i, t),
      provision(i, t),
      adopt(i, t),
      work(i, t),
      stopSession(i, t),
      release(i, t),
      startSignal(t),
      enterPhase(i, t),
      policyChange,
      register(i, t, conditional),
      apply(n),
      answer(n),
      settle(i, n),
      requestTransfer(u, t, j, cmd),
      checkpoint(t),
      checkpointSilent(i, t),
      commit(t),
      abort(t),
      staleReturn(i, t),
      heartbeat(i),
      markSilent(j, t),
      promote(i, t),
      markReadyToLand(i, t, s.head.get(t)),
      enqueue(i, t),
      enqueueReady(i),
      formBatch(i),
      reserve(i, t),
      landWrite(i),
      landFail(i, t),
      clearBatch(i),
      markLandingSilent(j, t),
      collect(i),
      advance,
      crash(i),
      restart(i),
      handoff(t),
      releaseChat(t),
    }
  }

  // ---- Invariants ----

  /// OC-I1: an instance that holds the claim's attempt and generation is
  /// the owner the claim names.
  val ownerMatchesClaim = s.held.forall(h => {
    val c = claimOf(s, h.task)
    (c.status == Active and c.attempt == h.attempt and c.gen == h.gen) implies c.owner == h.inst
  })

  /// OC-I2: GitHub never applies a dispatcher write of an older attempt or
  /// generation than the claim's at that moment.
  val noStaleWrite = s.applied.indices().forall(k => {
    val w = s.applied[k]
    w.opAttempt == w.claimAttempt and w.opGen == w.claimGen
  })

  /// OC-I3: a session starts only for the owner the claim names, at the
  /// claim's current attempt and generation.
  val receiverWaitsForCommit = s.starts.indices().forall(k => {
    val st = s.starts[k]
    st.claimOwner == st.inst and st.claimAttempt == st.attempt and st.claimGen == st.gen
  })

  /// OC-I4: once a claim exists it is never absent.
  val noUnclaimedInterval = s.claimLog.indices().forall(k =>
    claimOf(s, s.claimLog[k].task).status != Absent
  )

  /// OC-I5: one commit per generation of an attempt, each raising it by one.
  val oneCommitPerGeneration = s.commits.indices().forall(x => and {
    s.commits[x].toGen == s.commits[x].fromGen + 1,
    s.commits.indices().forall(y =>
      x == y or not(and {
        s.commits[x].task == s.commits[y].task,
        s.commits[x].attempt == s.commits[y].attempt,
        s.commits[x].fromGen == s.commits[y].fromGen,
      })
    ),
  })

  /// OC-I6: an instance registers a write only when the claim names it at
  /// the generation it holds and no handover is pending.
  val labelNeverOwns = s.regs.indices().forall(k => {
    val r = s.regs[k]
    r.claimOwner == r.inst and r.claimAttempt == r.attempt and r.claimGen == r.gen and not(r.pending)
  })

  /// OC-I7: every owner change is a commit of a requested handover.
  val silenceNeverTransfers = s.commits.indices().forall(k => s.commits[k].requested)

  /// OC-I8: work that is not on GitHub stays with an instance that still
  /// holds the task; a stale owner moves it to a rescue branch.
  val staleOwnerKeepsWork = s.unpushed.forall(w => holdsAny(s, w._1, w._2))

  /// OC-I11: a commit keeps the phase and policy of the checkpoint.
  val checkpointCarriesPolicy = s.commits.indices().forall(k =>
    s.commits[k].phase == s.commits[k].snapPhase and s.commits[k].policy == s.commits[k].snapPolicy
  )

  /// OC-I12: no session starts for a chat-held task.
  val chatHeldNotLaunched = s.starts.indices().forall(k => not(s.starts[k].chatHeld))

  /// OC-I14: every claim went to an instance the ticket fits.
  val ticketsGoWhereTheyFit = s.claimLog.indices().forall(k => s.claimLog[k].fits)

  /// OC-I15: each new claim of an issue has a higher attempt number.
  val attemptsGrow = s.claimLog.indices().forall(x =>
    s.claimLog.indices().forall(y =>
      (x < y and s.claimLog[x].task == s.claimLog[y].task) implies s.claimLog[x].attempt < s.claimLog[y].attempt
    )
  )

  /// OC-I16: one silence notice per task and silence period.
  val oneSilenceNotice = s.notices.indices().forall(x =>
    s.notices.indices().forall(y => x == y or s.notices[x] != s.notices[y])
  )

  /// OC-I9: a landing write is sent only when every member holds a
  /// reservation at its current generation.
  val batchAllOrNothing = s.landSends.indices().forall(k => s.landSends[k].allReserved)

  /// OC-I10: only the holder of landing sends landing writes.
  val oneLander = s.landSends.indices().forall(k => s.landSends[k].lander == s.landSends[k].roleHolder)

  /// OC-I13: only the holder of ingress runs collectors.
  val oneIngress = s.collectors.indices().forall(k => s.collectors[k] == s.roles.get("ingress"))

  val allInvariants = and {
    ownerMatchesClaim,
    noStaleWrite,
    receiverWaitsForCommit,
    noUnclaimedInterval,
    oneCommitPerGeneration,
    labelNeverOwns,
    silenceNeverTransfers,
    staleOwnerKeepsWork,
    checkpointCarriesPolicy,
    chatHeldNotLaunched,
    ticketsGoWhereTheyFit,
    attemptsGrow,
    oneSilenceNotice,
    batchAllOrNothing,
    oneLander,
    oneIngress,
  }

  // ---- Witnesses ----
  // `quint run --invariant=<name>Never` must find a counterexample.

  /// OC-W1: a task changes owner and the receiver publishes.
  val transferCompletes = s.applied.indices().exists(x => s.applied[x].opGen > 0)

  val transferCompletesNever = not(transferCompletes)

  /// OC-W2: a batch with members of two owners lands.
  val batchLands = s.landOks.indices().exists(k => s.landOks[k].owners.size() >= 2)

  val batchLandsNever = not(batchLands)

  // ---- Liveness ----
  // Checked by `tests/claims_live.qnt`. F1 and F2 are fairness of the actions
  // that must get their turn, also in a service that crashes again and again.
  // A person's `/transfer` back to the owner, which is `abort`, is never fair.

  /// Some instance that is up may claim `t`, once its own record is current.
  def claimable(t: int): bool = INSTANCES.exists(i =>
    canClaim(s.with("lastActive", s.lastActive.set(i, s.now)), i, t)
  )

  /// OC-L1 (F1, F2): a ready ticket that fits an up instance with free
  /// capacity is eventually claimed, unless no such instance is left.
  temporal readyTicketClaimed = and {
    INSTANCES.forall(i => heartbeat(i).strongFair(Set(s))),
    TASKS.forall(t => { nondet i = INSTANCES.oneOf() claim(i, t) }.strongFair(Set(s))),
  }.implies(TASKS.forall(t =>
    claimable(t) leadsTo (claimOf(s, t).status == Active or not(claimable(t)))
  ))

  /// The handover of `t` can go on: the receiver is there, and the old owner
  /// is up or left no registered write.
  def handoverCanGoOn(t: int): bool = {
    val c = claimOf(s, t)
    val h = handoverOf(c)
    and {
      isPending(c),
      isUp(s, h.to),
      not(silent(s, h.to)),
      isUp(s, h.from) or c.ops.size() == 0,
    }
  }

  /// OC-L2 (F1, F2): a handover whose old owner is up, or left no unsettled
  /// write, eventually commits or aborts. It waits while the receiver is
  /// silent or down.
  temporal handoverResolves = and {
    0.to(MAX_OPS - 1).forall(n => answer(n).weakFair(Set(s))),
    0.to(MAX_OPS - 1).forall(n => { nondet i = INSTANCES.oneOf() settle(i, n) }.weakFair(Set(s))),
    TASKS.forall(t => {
      nondet i = INSTANCES.oneOf()
      any { checkpoint(t), checkpointSilent(i, t) }
    }.weakFair(Set(s))),
    TASKS.forall(t => commit(t).weakFair(Set(s))),
  }.implies(TASKS.forall(t => handoverCanGoOn(t) leadsTo not(handoverCanGoOn(t))))

  /// The owner of `t` is silent, and an instance that may say so is up.
  def silenceCanBeMarked(t: int): bool = {
    val c = claimOf(s, t)
    and {
      c.status == Active,
      silent(s, c.owner),
      INSTANCES.exists(j => and {
        isUp(s, j),
        j != c.owner,
        j == GENERAL or silent(s, GENERAL),
      }),
    }
  }

  /// OC-L3 (F1, F2): the open tasks of an instance silent for a day
  /// eventually have needs-input, while an instance that may mark them is up.
  temporal silentTasksMarked = and {
    INSTANCES.forall(i => heartbeat(i).strongFair(Set(s))),
    TASKS.forall(t => { nondet j = INSTANCES.oneOf() markSilent(j, t) }.strongFair(Set(s))),
  }.implies(TASKS.forall(t =>
    silenceCanBeMarked(t) leadsTo (s.needsInput.contains(t) or not(silenceCanBeMarked(t)))
  ))
}

// Bounds from the plan, broken flags off. Used by `quint run` and `quint verify`.
module claimsMain {
  import claims(
    INSTANCES = Set("a", "b", "c"),
    GENERAL = "a",
    TAKES = Map("a" -> Set(), "b" -> Set("ui"), "c" -> Set("ui")),
    TASKS = Set(1, 2, 3),
    LABEL = Map(1 -> "", 2 -> "ui", 3 -> ""),
    USERS = Set("w", "r"),
    ACCESS = Map("w" -> "Write", "r" -> "Triage"),
    LIMIT = 2,
    DAY = 3,
    MAX_TIME = 8,
    MAX_OPS = 6,
    MAX_POLICY = 3,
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
  ).*
}

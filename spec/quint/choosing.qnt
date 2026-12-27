// Choosing work: docs/plans/20261223-choosing-work.md, section Model.
// Shared terms, failure model, and fairness: docs/plans/20261224-formal-model.md.
//
// Each action is `all { canX(s, ...), s' = ... }`, so tests can check that an
// action is refused with `expect(not(canX(s, ...)))` and go on.
//
// Self-contained: claims follow the OC model in simplified form (one
// instance; a claim creates an attempt). Dependabot enqueue goes through a
// local `admit` that stands for RL `admit`. Later composition with
// landing.qnt and claims.qnt is required.
//
// Liveness CW-L1 to CW-L3 is named here; checking it needs fairness and
// `quint verify --temporal`.
//
// Tests instantiate the constants. `quint run` uses `choosingMain` below,
// which binds the plan bounds with every broken flag off.
module choosing {
  const TICKETS: Set[int]
  const PRS: Set[int]
  const PAGE_SIZE: int
  const LIMIT: int
  const USERS: Set[str]
  const ACCESS: str -> str
  const WRITER: str
  const OTHER: str
  const GH_ACCOUNT: str
  const INSTANCE: str
  const MAX_TIME: int
  const MAX_SHA: int
  const MAX_PAGES: int
  // Broken variants that the tests expect to violate an invariant.
  const CLAIM_UNFREE: bool
  const SKIP_WRITES_GITHUB: bool
  const STOP_ON_LATE_ASSIGN: bool
  const PASS_INCLUDES_LATER: bool
  const RERUN_CREATES_INVENTORY: bool
  const UNKNOWN_AS_UNLINKED: bool
  const RECOVER_NEW_ATTEMPT: bool
  const AFTER_PASS_WITHOUT_START: bool
  const TAKE_IGNORES_REFUSAL: bool
  const FORCE_OR_DELETE_BRANCH: bool
  const DIRECT_LAND_DEPENDABOT: bool

  type Authorization = Absent | Recorded | Consumed

  type Links = Unlinked | Linked | UnknownLinks

  type Disp = DispNone | Pending | Admitted | Skipped(str) | Unchecked

  type ClaimStatus = ClaimAbsent | ClaimActive | ClaimEnded

  type TicketRec = {
    open: bool,
    createdAt: int,
    startBy: str,
    startAt: int,
    assignees: Set[str],
    blockedBy: Set[int],
    readable: Set[int],
    text: int,
  }

  type ClaimRec = {
    status: ClaimStatus,
    attempt: int,
    storedText: int,
    fromPass: bool,
    fromTake: bool,
  }

  type InventoryRec = {
    exists: bool,
    cutoff: int,
    members: Set[int],
    disp: int -> Disp,
  }

  type TakeRec = {
    present: bool,
    author: str,
    fork: bool,
    closed: bool,
    otherBase: bool,
    owned: bool,
    text: int,
  }

  type BranchRec = {
    exists: bool,
    deleted: bool,
    forcePushed: bool,
    fetched: bool,
    shas: Set[int],
    authorShas: Set[int],
  }

  type DepRec = {
    present: bool,
    inQueue: bool,
    landed: bool,
    landRequest: bool,
    draft: bool,
  }

  type PrRec = {
    exists: bool,
    draft: bool,
    merged: bool,
    closed: bool,
    ciGreen: bool,
    head: int,
  }

  type ClaimEvent = {
    task: int,
    attempt: int,
    startOk: bool,
    assigneeOk: bool,
    blockerOk: bool,
    fits: bool,
    fromPass: bool,
    fromTake: bool,
    linksUnknown: bool,
    storedText: int,
    afterPassNew: bool,
    hadStart: bool,
  }

  type SkipEvent = { task: int, wroteGithub: bool }

  type StopEvent = { task: int, stopped: bool }

  type RecoverEvent = { task: int, before: int, after: int }

  type TakeEvent = {
    pr: int,
    claimed: bool,
    fork: bool,
    closed: bool,
    otherBase: bool,
    owned: bool,
    writer: bool,
    ranFork: bool,
  }

  type BranchEvent = {
    pr: int,
    deleted: bool,
    forcePushed: bool,
    authorKept: bool,
  }

  type DepLandEvent = {
    pr: int,
    byQueue: bool,
    ciOn: bool,
    commandMode: bool,
    hadRequest: bool,
    queueAvailable: bool,
  }

  type State = {
    now: int,
    up: bool,
    githubUp: bool,
    nextCreated: int,
    nextSha: int,
    nextText: int,
    ticket: int -> TicketRec,
    links: int -> Links,
    ghAccount: str,
    authorization: Authorization,
    inventory: InventoryRec,
    skipped: int -> str,
    takeReq: int -> TakeRec,
    prBranch: int -> BranchRec,
    dependabot: int -> DepRec,
    claim: int -> ClaimRec,
    held: Set[int],
    session: Set[int],
    pr: int -> PrRec,
    processPermitsPass: bool,
    ciEnabled: bool,
    landingMode: str,
    queueAvailable: bool,
    labelsCreated: bool,
    ciCreated: bool,
    githubWrites: int,
    githubLabels: Set[str],
    githubComments: int,
    inventoryCreates: int,
    observed: int -> TicketRec,
    pendingWrite: bool,
    claimLog: List[ClaimEvent],
    skipLog: List[SkipEvent],
    stopLog: List[StopEvent],
    recoverLog: List[RecoverEvent],
    takeLog: List[TakeEvent],
    branchLog: List[BranchEvent],
    depLandLog: List[DepLandEvent],
  }

  var s: State

  pure val TASKS: Set[int] = TICKETS.union(PRS)

  pure val emptyTicket: TicketRec = {
    open: false,
    createdAt: 0,
    startBy: "",
    startAt: -1,
    assignees: Set(),
    blockedBy: Set(),
    readable: Set(),
    text: 0,
  }

  pure val emptyClaim: ClaimRec = {
    status: ClaimAbsent,
    attempt: 0,
    storedText: 0,
    fromPass: false,
    fromTake: false,
  }

  pure val emptyTake: TakeRec = {
    present: false,
    author: "",
    fork: false,
    closed: false,
    otherBase: false,
    owned: false,
    text: 0,
  }

  pure val emptyBranch: BranchRec = {
    exists: false,
    deleted: false,
    forcePushed: false,
    fetched: false,
    shas: Set(),
    authorShas: Set(),
  }

  pure val emptyDep: DepRec = {
    present: false,
    inQueue: false,
    landed: false,
    landRequest: false,
    draft: false,
  }

  pure val emptyPr: PrRec = {
    exists: false,
    draft: true,
    merged: false,
    closed: false,
    ciGreen: false,
    head: 0,
  }

  pure val emptyInventory: InventoryRec = {
    exists: false,
    cutoff: 0,
    members: Set(),
    disp: TICKETS.mapBy(_ => DispNone),
  }

  // ---- Helpers ----

  pure def ticketOf(st: State, t: int): TicketRec =
    if (st.ticket.keys().contains(t)) st.ticket.get(t) else emptyTicket

  pure def observedOf(st: State, t: int): TicketRec =
    if (st.observed.keys().contains(t)) st.observed.get(t) else ticketOf(st, t)

  pure def claimOf(st: State, t: int): ClaimRec =
    if (st.claim.keys().contains(t)) st.claim.get(t) else emptyClaim

  pure def linksOf(st: State, t: int): Links =
    if (st.links.keys().contains(t)) st.links.get(t) else Unlinked

  pure def dispOf(st: State, t: int): Disp =
    if (st.inventory.disp.keys().contains(t)) st.inventory.disp.get(t) else DispNone

  pure def takeOf(st: State, p: int): TakeRec =
    if (st.takeReq.keys().contains(p)) st.takeReq.get(p) else emptyTake

  pure def branchOf(st: State, p: int): BranchRec =
    if (st.prBranch.keys().contains(p)) st.prBranch.get(p) else emptyBranch

  pure def depOf(st: State, p: int): DepRec =
    if (st.dependabot.keys().contains(p)) st.dependabot.get(p) else emptyDep

  pure def prOf(st: State, t: int): PrRec =
    if (st.pr.keys().contains(t)) st.pr.get(t) else emptyPr

  pure def skippedOf(st: State, t: int): str =
    if (st.skipped.keys().contains(t)) st.skipped.get(t) else ""

  pure def hasWrite(u: str): bool =
    USERS.contains(u) and ACCESS.keys().contains(u) and ACCESS.get(u) == "Write"

  pure def isClaimed(st: State, t: int): bool = claimOf(st, t).status == ClaimActive

  pure def startRule(st: State, t: int): bool = {
    val rec = ticketOf(st, t)
    rec.startBy != "" and hasWrite(rec.startBy) and rec.startAt >= 0
  }

  pure def assigneeOk(st: State, t: int): bool = {
    val a = ticketOf(st, t).assignees
    a.size() == 0 or a.contains(st.ghAccount)
  }

  pure def blockerReadable(st: State, t: int, b: int): bool =
    ticketOf(st, t).readable.contains(b)

  pure def blockerOpen(st: State, b: int): bool =
    TICKETS.contains(b) and ticketOf(st, b).open

  pure def blockerOk(st: State, t: int): bool =
    ticketOf(st, t).blockedBy.forall(b =>
      blockerReadable(st, t, b) and not(blockerOpen(st, b))
    )

  pure def fitsInstance(st: State, t: int): bool =
    st.held.contains(t) or st.held.size() < LIMIT

  pure def passMemberStart(st: State, t: int): bool = and {
    st.inventory.exists,
    st.inventory.members.contains(t),
    ticketOf(st, t).createdAt < st.inventory.cutoff,
    st.processPermitsPass,
  }

  pure def startHolds(st: State, t: int): bool =
    startRule(st, t) or passMemberStart(st, t)

  pure def eligibleTicket(st: State, t: int): bool = and {
    TICKETS.contains(t),
    ticketOf(st, t).open,
    assigneeOk(st, t),
    blockerOk(st, t),
    fitsInstance(st, t),
  }

  pure def freeForPick(st: State, t: int): bool = and {
    TICKETS.contains(t),
    ticketOf(st, t).open,
    not(isClaimed(st, t)),
    CLAIM_UNFREE or and {
      startRule(st, t) or AFTER_PASS_WITHOUT_START,
      assigneeOk(st, t),
      blockerOk(st, t),
      fitsInstance(st, t),
    },
  }

  pure def unlinkedOk(st: State, t: int): bool = match linksOf(st, t) {
    | Unlinked => true
    | Linked => false
    | UnknownLinks => UNKNOWN_AS_UNLINKED
  }

  pure def older(st: State, a: int, b: int): bool = or {
    ticketOf(st, a).createdAt < ticketOf(st, b).createdAt,
    and {
      ticketOf(st, a).createdAt == ticketOf(st, b).createdAt,
      a < b,
    },
  }

  pure def rank(st: State, t: int): int =
    TICKETS.filter(u => ticketOf(st, u).open and older(st, u, t)).size()

  pure def oldest(st: State, ts: Set[int]): int =
    ts.fold(-1, (acc, t) => if (acc < 0 or older(st, t, acc)) t else acc)

  pure def freeThrough(st: State, page: int): Set[int] =
    TICKETS.filter(t =>
      ticketOf(st, t).open
        and rank(st, t) < page * PAGE_SIZE
        and freeForPick(st, t)
    )

  pure def pickTarget(st: State): int = {
    val pages = 1.to(MAX_PAGES)
    pages.fold(-1, (acc, page) =>
      if (acc >= 0) acc
      else {
        val found = freeThrough(st, page)
        if (found.size() > 0) oldest(st, found) else -1
      }
    )
  }

  pure def pagesRead(st: State): int =
    1.to(MAX_PAGES).fold(0, (acc, page) =>
      if (acc > 0) acc
      else if (freeThrough(st, page).size() > 0) page
      else if (page == MAX_PAGES) page
      else 0
    )

  pure def setTicket(st: State, t: int, rec: TicketRec): State =
    st.with("ticket", st.ticket.set(t, rec))

  pure def setClaim(st: State, t: int, rec: ClaimRec): State =
    st.with("claim", st.claim.set(t, rec))

  pure def setDisp(st: State, t: int, d: Disp): State =
    st.with("inventory", st.inventory.with("disp", st.inventory.disp.set(t, d)))

  pure def setLinks(st: State, t: int, l: Links): State =
    st.with("links", st.links.set(t, l))

  pure def setTake(st: State, p: int, rec: TakeRec): State =
    st.with("takeReq", st.takeReq.set(p, rec))

  pure def setBranch(st: State, p: int, rec: BranchRec): State =
    st.with("prBranch", st.prBranch.set(p, rec))

  pure def setDep(st: State, p: int, rec: DepRec): State =
    st.with("dependabot", st.dependabot.set(p, rec))

  pure def setPr(st: State, t: int, rec: PrRec): State =
    st.with("pr", st.pr.set(t, rec))

  pure def afterPassNew(st: State, t: int): bool =
    st.authorization == Consumed and (
      not(st.inventory.members.contains(t))
        or ticketOf(st, t).createdAt >= st.inventory.cutoff
    )

  pure def skipReason(st: State, t: int): str =
    if (not(assigneeOk(st, t))) "assigned to another person"
    else if (not(blockerOk(st, t))) "blocked"
    else if (linksOf(st, t) == Linked) "linked"
    else if (linksOf(st, t) == UnknownLinks) "unknown links"
    else if (not(ticketOf(st, t).open)) "closed"
    else "not free"

  pure def finalDisp(d: Disp): bool = match d {
    | Admitted => true
    | Skipped(_) => true
    | DispNone => false
    | Pending => false
    | Unchecked => false
  }

  pure def applyClaim(st: State, t: int, text: int, fromPass: bool, fromTake: bool): State = {
    val prev = claimOf(st, t)
    val attempt = if (prev.status == ClaimEnded) prev.attempt + 1 else 1
    val rec = {
      status: ClaimActive,
      attempt: attempt,
      storedText: text,
      fromPass: fromPass,
      fromTake: fromTake,
    }
    val ev = {
      task: t,
      attempt: attempt,
      startOk: if (fromTake) true else startHolds(st, t),
      assigneeOk: if (fromTake) true else assigneeOk(st, t),
      blockerOk: if (fromTake) true else blockerOk(st, t),
      fits: fitsInstance(st, t),
      fromPass: fromPass,
      fromTake: fromTake,
      linksUnknown: linksOf(st, t) == UnknownLinks,
      storedText: text,
      afterPassNew: afterPassNew(st, t),
      hadStart: startRule(st, t),
    }
    setClaim(st, t, rec)
      .with("held", st.held.union(Set(t)))
      .with("session", st.session.union(Set(t)))
      .with("claimLog", st.claimLog.append(ev))
      .with("githubWrites", st.githubWrites + 1)
      .with("githubComments", st.githubComments + 1)
  }

  pure def snapshotMembers(st: State, cutoff: int): Set[int] =
    TICKETS.filter(t => ticketOf(st, t).open and ticketOf(st, t).createdAt < cutoff)

  pure def pendingDisp(members: Set[int]): int -> Disp =
    TICKETS.mapBy(t => if (members.contains(t)) Pending else DispNone)

  // Local stand-in for RL admit.
  pure def canAdmit(st: State, p: int): bool = {
    val d = depOf(st, p)
    and {
      st.ciEnabled,
      st.queueAvailable,
      d.present,
      not(d.inQueue),
      not(d.landed),
      not(d.draft),
      st.landingMode == "auto" or d.landRequest,
    }
  }

  // ---- Initial state ----

  action init = s' = {
    now: 0,
    up: true,
    githubUp: true,
    nextCreated: 2,
    nextSha: 1,
    nextText: 2,
    ticket: TICKETS.mapBy(t =>
      if (t == 1)
        emptyTicket.with("open", true).with("createdAt", 1).with("text", 1)
      else emptyTicket
    ),
    links: TICKETS.mapBy(_ => Unlinked),
    ghAccount: GH_ACCOUNT,
    authorization: Recorded,
    inventory: emptyInventory,
    skipped: TICKETS.mapBy(_ => ""),
    takeReq: PRS.mapBy(_ => emptyTake),
    prBranch: PRS.mapBy(_ => emptyBranch),
    dependabot: PRS.mapBy(_ => emptyDep),
    claim: TASKS.mapBy(_ => emptyClaim),
    held: Set(),
    session: Set(),
    pr: TASKS.mapBy(_ => emptyPr),
    processPermitsPass: true,
    ciEnabled: false,
    landingMode: "command",
    queueAvailable: true,
    labelsCreated: false,
    ciCreated: false,
    githubWrites: 0,
    githubLabels: Set(),
    githubComments: 0,
    inventoryCreates: 0,
    observed: TICKETS.mapBy(t =>
      if (t == 1)
        emptyTicket.with("open", true).with("createdAt", 1).with("text", 1)
      else emptyTicket
    ),
    pendingWrite: false,
    claimLog: List(),
    skipLog: List(),
    stopLog: List(),
    recoverLog: List(),
    takeLog: List(),
    branchLog: List(),
    depLandLog: List(),
  }

  // ---- Choosing tickets ----

  // Reads pages oldest first until it has enough free tickets or reaches
  // the end; claims through the OC claim.
  pure def canPick(st: State): bool = and {
    st.up,
    st.githubUp,
    pickTarget(st) >= 0,
  }

  action pick: bool = {
    val t = pickTarget(s)
    val text = ticketOf(s, t).text
    all {
      canPick(s),
      s' = applyClaim(s, t, text, false, false)
        .with("skipped", s.skipped.set(t, "")),
    }
  }

  // Records the reason in status only.
  pure def canSkip(st: State, t: int, reason: str): bool = and {
    st.up,
    TICKETS.contains(t),
    reason != "",
    skippedOf(st, t) != reason,
  }

  action skip(t: int, reason: str): bool = {
    val wrote = SKIP_WRITES_GITHUB
    all {
      canSkip(s, t, reason),
      s' = s
        .with("skipped", s.skipped.set(t, reason))
        .with("skipLog", s.skipLog.append({ task: t, wroteGithub: wrote }))
        .with("githubWrites", if (wrote) s.githubWrites + 1 else s.githubWrites)
        .with("githubComments", if (wrote) s.githubComments + 1 else s.githubComments)
        .with("githubLabels", if (wrote) s.githubLabels.union(Set("skipped")) else s.githubLabels),
    }
  }

  // ---- Minimal pass ----

  pure def canSetupMinimal(st: State, u: str): bool = and {
    hasWrite(u),
    st.authorization == Absent,
  }

  action setupMinimal(u: str): bool = all {
    canSetupMinimal(s, u),
    s' = s.with("authorization", Recorded),
  }

  action setupRerun: bool = {
    val again = RERUN_CREATES_INVENTORY
    val cutoff = s.nextCreated
    val members = snapshotMembers(s, cutoff)
    all {
      true,
      s' = if (again)
        s.with("inventory", {
            exists: true,
            cutoff: cutoff,
            members: members,
            disp: pendingDisp(members),
          })
          .with("inventoryCreates", s.inventoryCreates + 1)
          .with("authorization", Consumed)
      else s,
    }
  }

  // Consumes authorization once and sets the cutoff.
  pure def canStartPass(st: State): bool = and {
    st.up,
    st.githubUp,
    st.authorization == Recorded,
    not(st.inventory.exists),
    st.processPermitsPass,
  }

  action startPass: bool = {
    val cutoff = s.nextCreated
    val members = snapshotMembers(s, cutoff)
    all {
      canStartPass(s),
      s' = s
        .with("authorization", Consumed)
        .with("inventory", {
          exists: true,
          cutoff: cutoff,
          members: members,
          disp: pendingDisp(members),
        })
        .with("inventoryCreates", s.inventoryCreates + 1)
        .with("labelsCreated", false)
        .with("ciCreated", false),
    }
  }

  pure def canAdmitFromPass(st: State, t: int): bool = {
    val claimed = isClaimed(st, t)
    val recover = claimed and claimOf(st, t).fromPass and dispOf(st, t) == Pending
    and {
      st.up,
      st.githubUp,
      st.inventory.exists,
      st.inventory.members.contains(t),
      st.processPermitsPass,
      ticketOf(st, t).open,
      or {
        recover,
        and {
          dispOf(st, t) == Pending or dispOf(st, t) == Unchecked,
          unlinkedOk(st, t),
          eligibleTicket(st, t),
          not(claimed),
        },
      },
    }
  }

  action admitFromPass(t: int): bool = {
    val recover = isClaimed(s, t) and claimOf(s, t).fromPass
    val text = ticketOf(s, t).text
    val bumped = claimOf(s, t).with("attempt", claimOf(s, t).attempt + 1)
    all {
      canAdmitFromPass(s, t),
      s' = if (recover and RECOVER_NEW_ATTEMPT)
        setClaim(s, t, bumped)
          .with("recoverLog", s.recoverLog.append({
            task: t,
            before: claimOf(s, t).attempt,
            after: bumped.attempt,
          }))
          .with("claimLog", s.claimLog.append({
            task: t,
            attempt: bumped.attempt,
            startOk: true,
            assigneeOk: true,
            blockerOk: true,
            fits: true,
            fromPass: true,
            fromTake: false,
            linksUnknown: false,
            storedText: claimOf(s, t).storedText,
            afterPassNew: false,
            hadStart: startRule(s, t),
          }))
      else if (recover)
        s.with("recoverLog", s.recoverLog.append({
          task: t,
          before: claimOf(s, t).attempt,
          after: claimOf(s, t).attempt,
        }))
      else applyClaim(s, t, text, true, false),
    }
  }

  // Records the disposition. A separate step, so a crash can fall between
  // the claim and the record.
  pure def canAdvancePass(st: State, t: int): bool = and {
    st.up,
    st.inventory.exists,
    st.inventory.members.contains(t),
    dispOf(st, t) == Pending or dispOf(st, t) == Unchecked,
    or {
      isClaimed(st, t),
      linksOf(st, t) == UnknownLinks,
      linksOf(st, t) == Linked,
      not(ticketOf(st, t).open),
      not(eligibleTicket(st, t)),
      not(st.processPermitsPass),
    },
  }

  action advancePass(t: int): bool = {
    val d =
      if (isClaimed(s, t) and claimOf(s, t).fromPass) Admitted
      else if (isClaimed(s, t)) Skipped("claimed")
      else if (linksOf(s, t) == UnknownLinks) Unchecked
      else if (linksOf(s, t) == Linked) Skipped("linked")
      else if (not(s.processPermitsPass)) Skipped("process changed")
      else Skipped(skipReason(s, t))
    all {
      canAdvancePass(s, t),
      s' = setDisp(s, t, d),
    }
  }

  // The process no longer permits the pass; no new members are taken.
  pure def canProcessChanged(st: State): bool = st.processPermitsPass

  action processChanged: bool = all {
    canProcessChanged(s),
    s' = s.with("processPermitsPass", false),
  }

  // ---- /take ----

  pure def takeRefused(st: State, p: int): bool = {
    val r = takeOf(st, p)
    r.fork or r.closed or r.otherBase or r.owned or isClaimed(st, p)
  }

  pure def canCommentTake(st: State, u: str, p: int): bool = and {
    USERS.contains(u),
    PRS.contains(p),
    takeOf(st, p).present or prOf(st, p).exists,
  }

  action commentTake(u: str, p: int): bool = {
    val rec = takeOf(s, p)
    all {
      canCommentTake(s, u, p),
      s' = if (hasWrite(u))
        setTake(s, p, rec.with("present", true).with("author", u))
      else s,
    }
  }

  pure def canTake(st: State, u: str, p: int): bool = and {
    st.up,
    st.githubUp,
    hasWrite(u),
    PRS.contains(p),
    takeOf(st, p).present,
    takeOf(st, p).author == u or hasWrite(takeOf(st, p).author),
    TAKE_IGNORES_REFUSAL or not(takeRefused(st, p)),
    TAKE_IGNORES_REFUSAL or fitsInstance(st, p),
    prOf(st, p).exists,
    not(prOf(st, p).merged),
  }

  action take(u: str, p: int): bool = {
    val r = takeOf(s, p)
    val refused = takeRefused(s, p) or not(hasWrite(u))
    val claimed = not(refused) or TAKE_IGNORES_REFUSAL
    val ranFork = claimed and r.fork
    val text = r.text
    val taken = if (claimed) applyClaim(s, p, text, false, true) else s
    val ownedReq = takeOf(taken, p).with("owned", claimed or r.owned)
    val branch = {
      exists: true,
      deleted: false,
      forcePushed: false,
      fetched: false,
      shas: if (branchOf(s, p).shas.size() == 0) Set(1) else branchOf(s, p).shas,
      authorShas: if (branchOf(s, p).authorShas.size() == 0) Set(1) else branchOf(s, p).authorShas,
    }
    all {
      canTake(s, u, p) or (TAKE_IGNORES_REFUSAL and hasWrite(u) and takeOf(s, p).present),
      s' = setTake(taken, p, ownedReq)
        .with("prBranch", taken.prBranch.set(p, branch))
        .with("takeLog", taken.takeLog.append({
          pr: p,
          claimed: claimed,
          fork: r.fork,
          closed: r.closed,
          otherBase: r.otherBase,
          owned: r.owned,
          writer: hasWrite(u),
          ranFork: ranFork,
        }))
        .with("session", if (ranFork) taken.session.union(Set(p)) else taken.session),
    }
  }

  // Before every run the branch is fetched; the agent merges the author's commits.
  pure def canFetchAuthorBranch(st: State, p: int): bool = and {
    st.up,
    st.githubUp,
    PRS.contains(p),
    isClaimed(st, p),
    claimOf(st, p).fromTake,
    branchOf(st, p).exists,
    not(branchOf(st, p).deleted),
  }

  action fetchAuthorBranch(p: int): bool = {
    val b = branchOf(s, p)
    val merged = b.with("fetched", true).with("shas", b.shas.union(b.authorShas))
    all {
      canFetchAuthorBranch(s, p),
      s' = setBranch(s, p, merged),
    }
  }

  action authorPush(p: int): bool = {
    val b = branchOf(s, p)
    val sha = s.nextSha
    all {
      PRS.contains(p),
      b.exists,
      not(b.deleted),
      s.nextSha <= MAX_SHA,
      s' = setBranch(s, p, b
          .with("shas", b.shas.union(Set(sha)))
          .with("authorShas", b.authorShas.union(Set(sha)))
          .with("fetched", false))
        .with("nextSha", s.nextSha + 1),
    }
  }

  pure def canDispatcherPush(st: State, p: int): bool = and {
    st.up,
    isClaimed(st, p),
    claimOf(st, p).fromTake,
    branchOf(st, p).fetched,
    not(branchOf(st, p).deleted),
    st.nextSha <= MAX_SHA,
  }

  action dispatcherPush(p: int): bool = {
    val b = branchOf(s, p)
    val sha = s.nextSha
    val kept = b.authorShas.subseteq(b.shas.union(b.authorShas).union(Set(sha)))
    val nextB = if (FORCE_OR_DELETE_BRANCH)
      b.with("shas", Set(sha)).with("forcePushed", true).with("fetched", true)
    else
      b.with("shas", b.shas.union(b.authorShas).union(Set(sha)))
    all {
      canDispatcherPush(s, p),
      s' = setBranch(s, p, nextB)
        .with("nextSha", s.nextSha + 1)
        .with("branchLog", s.branchLog.append({
          pr: p,
          deleted: false,
          forcePushed: FORCE_OR_DELETE_BRANCH,
          authorKept: if (FORCE_OR_DELETE_BRANCH) false else kept,
        })),
    }
  }

  // ---- Dependabot ----

  pure def canEnqueueDependabot(st: State, p: int): bool = and {
    st.up,
    st.githubUp,
    PRS.contains(p),
    canAdmit(st, p) or (
      DIRECT_LAND_DEPENDABOT and depOf(st, p).present and not(depOf(st, p).landed)
    ),
  }

  action enqueueDependabot(p: int): bool = {
    val d = depOf(s, p)
    all {
      canEnqueueDependabot(s, p),
      s' = if (canAdmit(s, p))
        setDep(s, p, d.with("inQueue", true))
      else
        setDep(s, p, d.with("landed", true).with("inQueue", false))
          .with("depLandLog", s.depLandLog.append({
            pr: p,
            byQueue: false,
            ciOn: s.ciEnabled,
            commandMode: s.landingMode == "command",
            hadRequest: d.landRequest,
            queueAvailable: s.queueAvailable,
          })),
    }
  }

  pure def canLandDependabot(st: State, p: int): bool = and {
    st.up,
    st.githubUp,
    depOf(st, p).inQueue,
    not(depOf(st, p).landed),
    st.ciEnabled,
    st.queueAvailable,
    st.landingMode == "auto" or depOf(st, p).landRequest,
  }

  action landDependabot(p: int): bool = {
    val d = depOf(s, p)
    all {
      canLandDependabot(s, p),
      s' = setDep(s, p, d.with("landed", true).with("inQueue", false))
        .with("depLandLog", s.depLandLog.append({
          pr: p,
          byQueue: true,
          ciOn: s.ciEnabled,
          commandMode: s.landingMode == "command",
          hadRequest: d.landRequest,
          queueAvailable: s.queueAvailable,
        })),
    }
  }

  action requestLand(u: str, p: int): bool = all {
    hasWrite(u),
    PRS.contains(p),
    depOf(s, p).present,
    s' = setDep(s, p, depOf(s, p).with("landRequest", true)),
  }

  action openDependabot(p: int): bool = all {
    PRS.contains(p),
    not(depOf(s, p).present),
    s' = setDep(s, p, {
        present: true,
        inQueue: false,
        landed: false,
        landRequest: false,
        draft: false,
      })
      .with("pr", s.pr.set(p, emptyPr.with("exists", true).with("draft", false).with("ciGreen", true))),
  }

  // ---- Work on a claimed task ----

  pure def canPublishPr(st: State, t: int): bool = and {
    st.up,
    st.githubUp,
    isClaimed(st, t),
    not(prOf(st, t).exists) or prOf(st, t).draft,
  }

  // A task is published as a draft. Its promotion belongs to landing.qnt.
  action publishPr(t: int): bool = all {
    canPublishPr(s, t),
    s' = setPr(s, t, {
        exists: true,
        draft: true,
        merged: false,
        closed: false,
        ciGreen: s.ciEnabled and prOf(s, t).ciGreen,
        head: 1,
      })
      .with("githubWrites", s.githubWrites + 1),
  }

  action failCi(t: int): bool = all {
    TASKS.contains(t),
    prOf(s, t).exists,
    s' = setPr(s, t, prOf(s, t).with("ciGreen", false)),
  }

  pure def canFixCi(st: State, t: int): bool = and {
    st.up,
    isClaimed(st, t),
    st.session.contains(t),
    prOf(st, t).exists,
    if (claimOf(st, t).fromTake) branchOf(st, t).fetched else true,
  }

  action fixCi(t: int): bool = all {
    canFixCi(s, t),
    s' = setPr(s, t, prOf(s, t).with("ciGreen", true)),
  }

  action personMerge(t: int): bool = {
    val c = claimOf(s, t)
    all {
      TASKS.contains(t),
      prOf(s, t).exists,
      not(prOf(s, t).merged),
      s' = setPr(s, t, prOf(s, t).with("merged", true).with("draft", false).with("closed", true))
        .with("held", s.held.exclude(Set(t)))
        .with("session", s.session.exclude(Set(t)))
        .with("claim", s.claim.set(t, c.with("status", if (c.status == ClaimActive) ClaimEnded else c.status)))
        .with("prBranch", if (PRS.contains(t) and FORCE_OR_DELETE_BRANCH)
          s.prBranch.set(t, branchOf(s, t).with("deleted", true).with("exists", false))
        else s.prBranch)
        .with("branchLog", if (PRS.contains(t) and claimOf(s, t).fromTake)
          s.branchLog.append({
            pr: t,
            deleted: FORCE_OR_DELETE_BRANCH,
            forcePushed: branchOf(s, t).forcePushed,
            authorKept: branchOf(s, t).authorShas.subseteq(branchOf(s, t).shas) and not(FORCE_OR_DELETE_BRANCH),
          })
        else s.branchLog),
    }
  }

  // ---- People and the environment ----

  action openIssue(t: int): bool = {
    val rec = ticketOf(s, t)
    val firstOpen = rec.createdAt == 0
    val created = if (firstOpen) s.nextCreated else rec.createdAt
    val later = s.inventory.exists and PASS_INCLUDES_LATER
    val members1 = if (later) s.inventory.members.union(Set(t)) else s.inventory.members
    val disp1 = if (later) s.inventory.disp.set(t, Pending) else s.inventory.disp
    all {
      TICKETS.contains(t),
      not(rec.open),
      s' = setTicket(s, t, rec
          .with("open", true)
          .with("createdAt", created)
          .with("text", s.nextText)
          .with("readable", rec.blockedBy))
        .with("nextCreated", if (firstOpen) s.nextCreated + 1 else s.nextCreated)
        .with("nextText", s.nextText + 1)
        .with("observed", s.observed.set(t, ticketOf(s, t).with("open", true)))
        .with("inventory", s.inventory.with("members", members1).with("disp", disp1)),
    }
  }

  action closeIssue(t: int): bool = {
    val rec = ticketOf(s, t)
    val stop = isClaimed(s, t)
    all {
      TICKETS.contains(t),
      rec.open,
      s' = setTicket(s, t, rec.with("open", false))
        .with("held", s.held.exclude(Set(t)))
        .with("session", s.session.exclude(Set(t)))
        .with("claim", if (stop)
          s.claim.set(t, claimOf(s, t).with("status", ClaimEnded))
        else s.claim),
    }
  }

  action assignTicket(t: int, who: str): bool = {
    val rec = ticketOf(s, t)
    val late = isClaimed(s, t) and who != s.ghAccount
    val stop = STOP_ON_LATE_ASSIGN and late
    all {
      TICKETS.contains(t),
      rec.open,
      who != "",
      s' = setTicket(s, t, rec.with("assignees", rec.assignees.union(Set(who))))
        .with("held", if (stop) s.held.exclude(Set(t)) else s.held)
        .with("session", if (stop) s.session.exclude(Set(t)) else s.session)
        .with("stopLog", if (late)
          s.stopLog.append({ task: t, stopped: stop })
        else s.stopLog),
    }
  }

  action unassignTicket(t: int, who: str): bool = {
    val rec = ticketOf(s, t)
    all {
      TICKETS.contains(t),
      rec.assignees.contains(who),
      s' = setTicket(s, t, rec.with("assignees", rec.assignees.exclude(Set(who)))),
    }
  }

  action addBlocker(t: int, b: int): bool = {
    val rec = ticketOf(s, t)
    val late = isClaimed(s, t)
    val stop = STOP_ON_LATE_ASSIGN and late
    all {
      TICKETS.contains(t),
      TICKETS.contains(b),
      t != b,
      rec.open,
      s' = setTicket(s, t, rec
          .with("blockedBy", rec.blockedBy.union(Set(b)))
          .with("readable", rec.readable.union(Set(b))))
        .with("held", if (stop) s.held.exclude(Set(t)) else s.held)
        .with("session", if (stop) s.session.exclude(Set(t)) else s.session)
        .with("stopLog", if (late)
          s.stopLog.append({ task: t, stopped: stop })
        else s.stopLog),
    }
  }

  action addUnreadableBlocker(t: int, b: int): bool = {
    val rec = ticketOf(s, t)
    all {
      TICKETS.contains(t),
      TICKETS.contains(b),
      t != b,
      rec.open,
      s' = setTicket(s, t, rec.with("blockedBy", rec.blockedBy.union(Set(b)))),
    }
  }

  action go(u: str, t: int): bool = {
    val rec = ticketOf(s, t)
    all {
      hasWrite(u),
      TICKETS.contains(t),
      rec.open,
      s.githubUp,
      s' = setTicket(s, t, rec.with("startBy", u).with("startAt", s.now)),
    }
  }

  action setLinked(t: int): bool = all {
    TICKETS.contains(t),
    s' = setLinks(s, t, Linked),
  }

  action setLinksUnknown(t: int): bool = all {
    TICKETS.contains(t),
    s' = setLinks(s, t, UnknownLinks),
  }

  action setUnlinked(t: int): bool = all {
    TICKETS.contains(t),
    s' = setLinks(s, t, Unlinked),
  }

  action openTakePr(p: int, fork: bool, otherBase: bool): bool = all {
    PRS.contains(p),
    not(prOf(s, p).exists),
    s' = setPr(s, p, emptyPr.with("exists", true).with("draft", false).with("ciGreen", false))
      .with("takeReq", s.takeReq.set(p, emptyTake
        .with("fork", fork)
        .with("otherBase", otherBase)
        .with("text", s.nextText)))
      .with("prBranch", s.prBranch.set(p, {
        exists: true,
        deleted: false,
        forcePushed: false,
        fetched: false,
        shas: Set(1),
        authorShas: Set(1),
      }))
      .with("nextText", s.nextText + 1)
      .with("nextSha", if (s.nextSha < 2) 2 else s.nextSha),
  }

  action closePr(p: int): bool = all {
    PRS.contains(p),
    prOf(s, p).exists,
    s' = setPr(s, p, prOf(s, p).with("closed", true))
      .with("takeReq", s.takeReq.set(p, takeOf(s, p).with("closed", true))),
  }

  action enableCi: bool = s' = s.with("ciEnabled", true)

  action disableCi: bool = s' = s.with("ciEnabled", false)

  action setAutoMode: bool = s' = s.with("landingMode", "auto")

  action setCommandMode: bool = s' = s.with("landingMode", "command")

  action queueDown: bool = s' = s.with("queueAvailable", false)

  action queueUp: bool = s' = s.with("queueAvailable", true)

  action editText(t: int): bool = {
    val rec = ticketOf(s, t)
    all {
      TICKETS.contains(t),
      rec.open,
      s' = setTicket(s, t, rec.with("text", s.nextText)).with("nextText", s.nextText + 1),
    }
  }

  // FM3: an observation of GitHub can be older than the current state.
  action staleRead: bool = all {
    s.githubUp,
    s' = s.with("observed", s.ticket),
  }

  // FM2: a write is sent; it takes effect only when GitHub is reachable.
  action sendWrite: bool = all {
    s.up,
    not(s.pendingWrite),
    s' = s.with("pendingWrite", true),
  }

  action applyWrite: bool = all {
    s.pendingWrite,
    s.githubUp,
    s' = s.with("pendingWrite", false).with("githubWrites", s.githubWrites + 1),
  }

  action dropWrite: bool = all {
    s.pendingWrite,
    s' = s.with("pendingWrite", false),
  }

  action advance: bool = all {
    s.now < MAX_TIME,
    s' = s.with("now", s.now + 1),
  }

  // FM1: crash loses volatile skipped; durable inventory and claims survive.
  action crash: bool = all {
    s.up,
    s' = s
      .with("up", false)
      .with("skipped", TICKETS.mapBy(_ => ""))
      .with("session", Set()),
  }

  action restart: bool = all {
    not(s.up),
    s' = s.with("up", true).with("session", s.held),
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
    nondet t = TICKETS.oneOf()
    nondet b = TICKETS.oneOf()
    nondet p = PRS.oneOf()
    nondet u = USERS.oneOf()
    nondet who = USERS.union(Set(GH_ACCOUNT)).oneOf()
    nondet reason = Set(
      "assigned to another person",
      "blocked",
      "linked",
      "unknown links",
    ).oneOf()
    nondet fork = Set(true, false).oneOf()
    nondet otherBase = Set(true, false).oneOf()
    any {
      pick,
      skip(t, reason),
      setupMinimal(WRITER),
      setupRerun,
      startPass,
      startPass,
      admitFromPass(t),
      admitFromPass(1),
      admitFromPass(1),
      advancePass(t),
      advancePass(1),
      processChanged,
      commentTake(WRITER, p),
      take(WRITER, p),
      take(OTHER, p),
      fetchAuthorBranch(p),
      authorPush(p),
      dispatcherPush(p),
      enqueueDependabot(p),
      landDependabot(p),
      requestLand(WRITER, p),
      openDependabot(p),
      publishPr(1),
      publishPr(1),
      publishPr(t),
      personMerge(1),
      personMerge(1),
      personMerge(t),
      personMerge(p),
      openIssue(t),
      closeIssue(t),
      assignTicket(t, who),
      unassignTicket(t, who),
      addBlocker(t, b),
      addUnreadableBlocker(t, b),
      go(WRITER, t),
      setLinked(t),
      setLinksUnknown(t),
      setUnlinked(t),
      openTakePr(p, fork, otherBase),
      enableCi,
      disableCi,
      setAutoMode,
      setCommandMode,
      queueDown,
      queueUp,
      staleRead,
      sendWrite,
      applyWrite,
      dropWrite,
      crash,
      restart,
      githubDown,
      githubUpAgain,
    }
  }

  // ---- Invariants ----

  /// CW-I1: a ticket is claimed at start only when the start rule holds, it
  /// has no assignee or the gh account among them, no open or unreadable
  /// issue blocks it, and it fits the instance.
  val onlyFreeTickets = s.claimLog.indices().forall(k => {
    val e = s.claimLog[k]
    e.fromTake or (e.startOk and e.assigneeOk and e.blockerOk and e.fits)
  })

  /// CW-I2: a skip writes nothing to GitHub.
  val skipWritesNothing = s.skipLog.indices().forall(k => not(s.skipLog[k].wroteGithub))

  /// CW-I3: an assignment or a blocker added later never stops a claimed task.
  val startConditionsOnlyAtStart = s.stopLog.indices().forall(k => not(s.stopLog[k].stopped))

  /// CW-I4: every inventory member was open and created before the cutoff.
  val passIsBounded = (not(s.inventory.exists)) or s.inventory.members.forall(t =>
    ticketOf(s, t).createdAt > 0 and ticketOf(s, t).createdAt < s.inventory.cutoff
  )

  /// CW-I5: at most one inventory exists per repository identity; a rerun
  /// of setup creates none.
  val authorizationConsumedOnce = and {
    s.inventoryCreates <= 1,
    s.inventory.exists implies s.authorization == Consumed,
    s.inventoryCreates == 0 or s.inventory.exists,
  }

  /// CW-I6: a member whose link check is unknown is not claimed by the pass.
  val uncheckedNeverStarts = s.claimLog.indices().forall(k => {
    val e = s.claimLog[k]
    not(e.fromPass and e.linksUnknown)
  })

  /// CW-I7: a crash between the claim and the inventory record recovers the
  /// same attempt. A start racing the pass makes one attempt, and the
  /// winner's text is kept.
  val oneAttemptPerStart = and {
    s.claimLog.indices().forall(x =>
      s.claimLog.indices().forall(y =>
        (x < y and s.claimLog[x].task == s.claimLog[y].task) implies
          s.claimLog[x].attempt < s.claimLog[y].attempt
      )
    ),
    s.claimLog.indices().forall(k => {
      val e = s.claimLog[k]
      s.claimLog.indices().filter(j =>
        s.claimLog[j].task == e.task and s.claimLog[j].attempt == e.attempt
      ).size() <= 1
    }),
    s.recoverLog.indices().forall(k => s.recoverLog[k].before == s.recoverLog[k].after),
    TASKS.forall(t =>
      claimOf(s, t).status != ClaimActive
        or s.claimLog.indices().filter(k => s.claimLog[k].task == t).size() == 1
        or claimOf(s, t).attempt > 1
    ),
  }

  /// CW-I8: after the pass, a new issue is claimed only on the repository's
  /// start rule.
  val afterPassNeedsStart = s.claimLog.indices().forall(k => {
    val e = s.claimLog[k]
    (not(e.afterPassNew) or e.fromTake) or e.hadStart
  })

  /// CW-I9: /take on a fork, a closed PR, another base, or an owned PR
  /// claims nothing, and no session runs code from a fork.
  val takeRefusals = s.takeLog.indices().forall(k => {
    val e = s.takeLog[k]
    and {
      not(e.ranFork),
      (e.fork or e.closed or e.otherBase or e.owned or not(e.writer)) implies not(e.claimed),
    }
  })

  /// CW-I10: the dispatcher never force-pushes or deletes a taken branch,
  /// and the author's shas stay in its history.
  val authorBranchKept = and {
    s.branchLog.indices().forall(k => {
      val e = s.branchLog[k]
      not(e.deleted) and not(e.forcePushed) and e.authorKept
    }),
    PRS.forall(p =>
      (not(claimOf(s, p).fromTake) or claimOf(s, p).status == ClaimAbsent) or and {
        not(branchOf(s, p).deleted),
        not(branchOf(s, p).forcePushed),
        branchOf(s, p).authorShas.subseteq(branchOf(s, p).shas) or branchOf(s, p).deleted,
      }
    ),
  }

  /// CW-I11: a Dependabot PR lands only through the dispatcher's queue,
  /// under RL-I4 in command mode, and never with CI off.
  val dependabotThroughQueue = s.depLandLog.indices().forall(k => {
    val e = s.depLandLog[k]
    and {
      e.byQueue,
      e.ciOn,
      e.queueAvailable,
      (not(e.commandMode) or e.hadRequest),
    }
  })

  val allInvariants = and {
    onlyFreeTickets,
    skipWritesNothing,
    startConditionsOnlyAtStart,
    passIsBounded,
    authorizationConsumedOnce,
    uncheckedNeverStarts,
    oneAttemptPerStart,
    afterPassNeedsStart,
    takeRefusals,
    authorBranchKept,
    dependabotThroughQueue,
  }

  // ---- Witnesses ----
  // `quint run --invariant=passLandsNever` must find a counterexample.

  /// CW-W1: a member of the minimal pass becomes a PR that a person merges.
  val passLands = TICKETS.exists(t =>
    s.inventory.members.contains(t)
      and claimOf(s, t).fromPass
      and prOf(s, t).exists
      and prOf(s, t).merged
  )

  val passLandsNever = not(passLands)

  // ---- Liveness ----
  // Checked by `tests/choosing_live.qnt`.

  /// F1 and F2 together: again and again the service is up while GitHub
  /// answers. A service that is down in every such moment can do nothing.
  temporal upWithGitHub = always(eventually(s.up and s.githubUp))

  /// F1 and F2 for choosing: GitHub comes back, and the service picks when it
  /// can pick again and again.
  temporal pickFairness = and {
    upWithGitHub,
    githubUpAgain.weakFair(Set(s)),
    pick.strongFair(Set(s)),
  }

  /// CW-L1 (F1, F2): a free ticket is eventually claimed when capacity
  /// frees, however many skipped tickets come before it. `freeForPick` says
  /// that the instance has room.
  temporal freeTicketTaken = pickFairness.implies(TICKETS.forall(t =>
    (freeForPick(s, t) and s.up) leadsTo (
      isClaimed(s, t) or not(freeForPick(s, t)) or not(s.up)
    )
  ))

  /// CW-L2 (F1, F2): a ticket whose blockers are closed is eventually claimed
  /// without another command.
  temporal unblockedTicketTaken = pickFairness.implies(TICKETS.forall(t =>
    (freeForPick(s, t) and ticketOf(s, t).blockedBy.size() > 0 and s.up) leadsTo (
      isClaimed(s, t) or not(freeForPick(s, t)) or not(s.up)
    )
  ))

  // A read of the links that were unknown.
  action readLinks(t: int): bool = all {
    linksOf(s, t) == UnknownLinks,
    any { setLinked(t), setUnlinked(t) },
  }

  // A member of the pass gets its first claim.
  action takeMember(t: int): bool = all { not(isClaimed(s, t)), admitFromPass(t) }

  /// CW-L3 (F1, F2): every inventory member eventually has a final disposition.
  temporal passCompletes = and {
    upWithGitHub,
    restart.weakFair(Set(s)),
    githubUpAgain.weakFair(Set(s)),
    TICKETS.forall(t => readLinks(t).weakFair(Set(s))),
    TICKETS.forall(t => takeMember(t).strongFair(Set(s))),
    TICKETS.forall(t => advancePass(t).strongFair(Set(s))),
  }.implies(TICKETS.forall(t =>
    s.inventory.members.contains(t) leadsTo finalDisp(dispOf(s, t))
  ))
}

// Bounds from the plan, broken flags off. Used by `quint run`.
module choosingMain {
  import choosing(
    TICKETS = Set(1, 2, 3, 4, 5),
    PRS = Set(6, 7),
    PAGE_SIZE = 2,
    LIMIT = 1,
    USERS = Set("writer", "other"),
    ACCESS = Map("writer" -> "Write", "other" -> "Read"),
    WRITER = "writer",
    OTHER = "other",
    GH_ACCOUNT = "gh",
    INSTANCE = "inst",
    MAX_TIME = 12,
    MAX_SHA = 16,
    MAX_PAGES = 5,
    CLAIM_UNFREE = false,
    SKIP_WRITES_GITHUB = false,
    STOP_ON_LATE_ASSIGN = false,
    PASS_INCLUDES_LATER = false,
    RERUN_CREATES_INVENTORY = false,
    UNKNOWN_AS_UNLINKED = false,
    RECOVER_NEW_ATTEMPT = false,
    AFTER_PASS_WITHOUT_START = false,
    TAKE_IGNORES_REFUSAL = false,
    FORCE_OR_DELETE_BRANCH = false,
    DIRECT_LAND_DEPENDABOT = false,
  ).*
}

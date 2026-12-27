// Settings layers and service setup: docs/plans/20261222-settings-layers-and-setup.md,
// section Model. Shared terms, failure model, and fairness:
// docs/plans/20261224-formal-model.md.
//
// Each action is `all { canX(s, ...), s' = ... }`, so tests can check that an
// action is refused with `expect(not(canX(s, ...)))` and go on.
//
// This module is independent of claims.qnt. Policy versions are revision
// numbers of the process pair on the base branch.
module policy {
  const TASKS: Set[int]
  const CONFIGURED: Set[str]
  const WRITERS: Set[str]
  const USERS: Set[str]
  const MAX_EDITS: int
  const MAX_TIME: int
  // Broken variants that the tests expect to violate an invariant.
  const RETRY_RESELECTS: bool
  const FIRST_KEEPS_OLD: bool
  const ACTIVATE_UNVALIDATED: bool
  const LATE_RESULT_WINS: bool
  const DROP_REFERENCED: bool
  const SKIP_REVALIDATE: bool
  const LAUNCH_BEFORE_SAVE: bool
  const IGNORE_MISSING_LABEL: bool
  const AUTH_WITHOUT_CHOICE: bool

  type Phase = Idle | Plan | Implement | Review | Landing

  type MismatchRec = { sentence: str, setting: str }

  type Validation = Pending | Valid | Invalid | Mismatch(MismatchRec)

  type Labels = Observed(Set[str]) | Unknown

  type Authorization = Absent | Recorded | Consumed

  type TaskRec = {
    claimed: bool,
    phase: Phase,
    version: int,
    saved: bool,
    launched: bool,
    blocked: bool,
    reason: str,
    closed: bool,
    savedClosed: bool,
    session: bool,
    finishedPhase: bool,
    incompatible: bool,
    evidence: int,
  }

  type FirstEntry = { task: int, active: int, saved: int }

  type PhaseUse = { task: int, phase: Phase, version: int }

  type Activation = { rev: int, newest: int, laterActive: bool, result: Validation }

  type Launch = { task: int, phase: Phase, saved: bool, version: int }

  type Entry = {
    task: int,
    phase: Phase,
    active: int,
    evidence: int,
    blocked: bool,
    incompatible: bool,
    entered: bool,
  }

  type AuthEvent = { byChoice: bool, user: str }

  type State = {
    now: int,
    up: bool,
    githubUp: bool,
    pair: List[int],
    validation: int -> Validation,
    active: int,
    snapshots: Set[int],
    lastActivated: int,
    task: int -> TaskRec,
    onGitHub: Set[str],
    known: Set[str],
    labels: Labels,
    halted: bool,
    authorization: Authorization,
    // History, for the invariants only.
    firstEntries: List[FirstEntry],
    phaseUses: List[PhaseUse],
    activations: List[Activation],
    launches: List[Launch],
    entries: List[Entry],
    authLog: List[AuthEvent],
    claimsWhileMissing: int,
    phaseChangesWhileMissing: int,
    finishedWhileHalted: int,
    setupAttempts: int,
    haltedByFailure: bool,
  }

  var s: State

  // ---- Helpers ----

  pure val emptyTask: TaskRec = {
    claimed: false,
    phase: Idle,
    version: -1,
    saved: false,
    launched: false,
    blocked: false,
    reason: "",
    closed: false,
    savedClosed: false,
    session: false,
    finishedPhase: false,
    incompatible: false,
    evidence: -1,
  }

  pure def taskOf(st: State, t: int): TaskRec =
    if (st.task.keys().contains(t)) st.task.get(t) else emptyTask

  pure def valOf(st: State, r: int): Validation =
    if (st.validation.keys().contains(r)) st.validation.get(r) else Pending

  pure def setTask(st: State, t: int, rec: TaskRec): State =
    st.with("task", st.task.set(t, rec))

  pure def nextRev(st: State): int = st.pair.length()

  pure def newestWithResult(st: State): int =
    st.pair.foldl(-1, (acc, r) => if (valOf(st, r) != Pending and r > acc) r else acc)

  pure def laterActivated(st: State, r: int): bool =
    st.activations.indices().exists(i => st.activations[i].rev > r)

  pure def pairHas(st: State, r: int): bool =
    st.pair.indices().exists(i => st.pair[i] == r)

  // Missing only after a successful read. A failed request is Unknown and
  // does not by itself count as a missing label.
  pure def labelsMissing(st: State): bool = match st.labels {
    | Unknown => false
    | Observed(ls) => not(CONFIGURED.subseteq(ls))
  }

  pure def labelsReady(st: State): bool = CONFIGURED.subseteq(st.known)

  pure def advancingStopped(st: State): bool =
    not(IGNORE_MISSING_LABEL) and (st.halted or labelsMissing(st) or not(CONFIGURED.subseteq(st.known)))

  pure def nextPhase(p: Phase): Phase = match p {
    | Idle => Plan
    | Plan => Implement
    | Implement => Review
    | Review => Landing
    | Landing => Landing
  }

  pure def inPhase(rec: TaskRec): bool = rec.phase != Idle

  pure def referenced(st: State, v: int): bool =
    TASKS.exists(t => {
      val rec = taskOf(st, t)
      rec.saved and rec.version == v
    })

  // ---- Initial state ----

  action init = s' = {
    now: 0,
    up: true,
    githubUp: true,
    pair: List(0),
    validation: Map(0 -> Valid),
    active: 0,
    snapshots: Set(0),
    lastActivated: 0,
    task: TASKS.mapBy(_ => emptyTask),
    onGitHub: CONFIGURED,
    known: CONFIGURED,
    labels: Observed(CONFIGURED),
    halted: false,
    authorization: Absent,
    firstEntries: List(),
    phaseUses: List(),
    activations: List({ rev: 0, newest: 0, laterActive: false, result: Valid }),
    launches: List(),
    entries: List(),
    authLog: List(),
    claimsWhileMissing: 0,
    phaseChangesWhileMissing: 0,
    finishedWhileHalted: 0,
    setupAttempts: 0,
    haltedByFailure: false,
  }

  // ---- Process pair ----

  // A merge to the base branch changes the pair. The new revision starts pending.
  pure def canEdit(st: State): bool = and {
    st.githubUp,
    nextRev(st) <= MAX_EDITS,
  }

  action edit: bool = {
    val r = nextRev(s)
    all {
      canEdit(s),
      s' = s
        .with("pair", s.pair.append(r))
        .with("validation", s.validation.put(r, Pending)),
    }
  }

  // The script check and the agent comparison end with a result for exactly
  // revision r. Comparisons can finish in any order.
  pure def canValidate(st: State, r: int, result: Validation): bool = and {
    st.up,
    pairHas(st, r),
    valOf(st, r) == Pending,
    result != Pending,
  }

  action validate(r: int, result: Validation): bool = all {
    canValidate(s, r, result),
    s' = s.with("validation", s.validation.set(r, result)),
  }

  // r is valid, it is the newest revision with a result, and no later
  // revision was activated.
  pure def canActivate(st: State, r: int): bool = {
    val result = valOf(st, r)
    val newestOk = LATE_RESULT_WINS or r == newestWithResult(st)
    val laterOk = LATE_RESULT_WINS or not(laterActivated(st, r))
    val validOk = ACTIVATE_UNVALIDATED or result == Valid
    and {
      st.up,
      pairHas(st, r),
      validOk,
      newestOk,
      laterOk,
      r != st.active or ACTIVATE_UNVALIDATED,
    }
  }

  action activate(r: int): bool = all {
    canActivate(s, r),
    s' = s
      .with("active", r)
      .with("snapshots", s.snapshots.union(Set(r)))
      .with("lastActivated", r)
      .with("activations", s.activations.append({
        rev: r,
        newest: newestWithResult(s),
        laterActive: laterActivated(s, r),
        result: valOf(s, r),
      })),
  }

  // Drops a snapshot that no task references. The active version stays.
  pure def canRelease(st: State, v: int): bool = and {
    st.up,
    st.snapshots.contains(v),
    v != st.active,
    DROP_REFERENCED or not(referenced(st, v)),
  }

  action release(v: int): bool = all {
    canRelease(s, v),
    s' = s.with("snapshots", s.snapshots.exclude(Set(v))),
  }

  // ---- Tasks and phases ----

  pure def canClaim(st: State, t: int): bool = and {
    st.up,
    not(advancingStopped(st)),
    labelsReady(st) or IGNORE_MISSING_LABEL,
    not(taskOf(st, t).claimed),
    not(taskOf(st, t).closed),
  }

  action claim(t: int): bool = all {
    canClaim(s, t),
    s' = setTask(s, t, taskOf(s, t).with("claimed", true))
      .with("claimsWhileMissing",
        if (s.halted or labelsMissing(s) or not(CONFIGURED.subseteq(s.known))) s.claimsWhileMissing + 1
        else s.claimsWhileMissing),
  }

  // Saves active with the phase before launching work. If the new policy
  // requires moving incompatible work, the task keeps its state and reports why.
  pure def canEnterPhase(st: State, t: int, p: Phase): bool = {
    val rec = taskOf(st, t)
    and {
      st.up,
      rec.claimed,
      not(rec.closed),
      p == nextPhase(rec.phase),
      p != rec.phase,
      not(advancingStopped(st)),
    }
  }

  action enterPhase(t: int, p: Phase): bool = {
    val rec = taskOf(s, t)
    val blocked = rec.incompatible and not(SKIP_REVALIDATE)
    val savedVer = if (rec.phase == Idle and FIRST_KEEPS_OLD) 0 else s.active
    val entered = rec
      .with("phase", p)
      .with("version", savedVer)
      .with("saved", true)
      .with("launched", false)
      .with("session", false)
      .with("finishedPhase", false)
      .with("blocked", false)
      .with("reason", "")
      .with("evidence", s.active)
    val kept = rec.with("blocked", true).with("reason", "incompatible")
    val first = rec.phase == Idle
    all {
      canEnterPhase(s, t, p),
      s' = if (blocked)
        setTask(s, t, kept).with("entries", s.entries.append({
          task: t,
          phase: p,
          active: s.active,
          evidence: rec.evidence,
          blocked: true,
          incompatible: true,
          entered: false,
        }))
      else
        setTask(s, t, entered)
          .with("snapshots", s.snapshots.union(Set(savedVer)))
          .with("entries", s.entries.append({
            task: t,
            phase: p,
            active: s.active,
            evidence: s.active,
            blocked: false,
            incompatible: rec.incompatible,
            entered: true,
          }))
          .with("firstEntries", if (first)
            s.firstEntries.append({ task: t, active: s.active, saved: savedVer })
            else s.firstEntries)
          .with("phaseUses", s.phaseUses.append({ task: t, phase: p, version: savedVer }))
          .with("phaseChangesWhileMissing",
            if (s.halted or labelsMissing(s) or not(CONFIGURED.subseteq(s.known))) s.phaseChangesWhileMissing + 1
            else s.phaseChangesWhileMissing),
    }
  }

  pure def canLaunch(st: State, t: int): bool = {
    val rec = taskOf(st, t)
    and {
      st.up,
      rec.claimed,
      not(rec.launched),
      not(rec.closed),
      LAUNCH_BEFORE_SAVE or (inPhase(rec) and rec.saved),
    }
  }

  action launch(t: int): bool = {
    val rec = taskOf(s, t)
    all {
      canLaunch(s, t),
      s' = setTask(s, t, rec.with("launched", true).with("session", true))
        .with("launches", s.launches.append({
          task: t, phase: rec.phase, saved: rec.saved, version: rec.version,
        })),
    }
  }

  // Reads the saved version and never reselects it.
  pure def canRetry(st: State, t: int): bool = {
    val rec = taskOf(st, t)
    st.up and rec.claimed and inPhase(rec) and not(rec.closed)
  }

  action retry(t: int): bool = {
    val rec = taskOf(s, t)
    val ver = if (RETRY_RESELECTS) s.active else rec.version
    all {
      canRetry(s, t),
      s' = setTask(s, t, rec.with("version", ver).with("launched", false).with("session", false)),
    }
  }

  // A transfer keeps the phase and the version saved at entry.
  pure def canTransfer(st: State, t: int): bool = {
    val rec = taskOf(st, t)
    rec.claimed and inPhase(rec)
  }

  action transfer(t: int): bool = {
    val rec = taskOf(s, t)
    val ver = if (RETRY_RESELECTS) s.active else rec.version
    all {
      canTransfer(s, t),
      s' = setTask(s, t, rec.with("version", ver)),
    }
  }

  action finishPhase(t: int): bool = {
    val rec = taskOf(s, t)
    all {
      s.up,
      rec.session,
      inPhase(rec),
      s' = setTask(s, t, rec.with("session", false).with("finishedPhase", true).with("launched", true)),
    }
  }

  // Finishing and saving the work of a closed issue continue while halted.
  action closeIssue(t: int): bool = {
    val rec = taskOf(s, t)
    all {
      not(rec.closed),
      s' = setTask(s, t, rec.with("closed", true)),
    }
  }

  pure def canSaveClosed(st: State, t: int): bool = {
    val rec = taskOf(st, t)
    st.up and rec.closed and rec.claimed and not(rec.savedClosed)
  }

  action saveClosed(t: int): bool = all {
    canSaveClosed(s, t),
    s' = setTask(s, t, taskOf(s, t).with("savedClosed", true).with("session", false))
      .with("finishedWhileHalted", if (s.halted) s.finishedWhileHalted + 1 else s.finishedWhileHalted),
  }

  action markIncompatible(t: int): bool = all {
    taskOf(s, t).claimed,
    s' = setTask(s, t, taskOf(s, t).with("incompatible", true)),
  }

  action clearIncompatible(t: int): bool = all {
    taskOf(s, t).incompatible,
    s' = setTask(s, t, taskOf(s, t).with("incompatible", false).with("blocked", false).with("reason", "")),
  }

  // ---- Labels ----

  action labelDeleted(l: str): bool = all {
    CONFIGURED.contains(l),
    s.onGitHub.contains(l),
    s' = s.with("onGitHub", s.onGitHub.exclude(Set(l))),
  }

  action labelRestored(l: str): bool = all {
    CONFIGURED.contains(l),
    not(s.onGitHub.contains(l)),
    s' = s.with("onGitHub", s.onGitHub.union(Set(l))),
  }

  // A successful read observes GitHub. Heartbeat uses this.
  pure def canReadLabels(st: State): bool = st.up and st.githubUp

  action readLabels: bool = all {
    canReadLabels(s),
    s' = s.with("labels", Observed(s.onGitHub)).with("known", s.onGitHub),
  }

  // A failed request is not a missing label.
  action labelReadFails: bool = all {
    s.up,
    s' = s.with("labels", Unknown),
  }

  // Heartbeat: check configured labels. Missing ones halt claiming and
  // phase changes. A failed request alone does not halt. Restored labels
  // resume.
  pure def canHeartbeat(st: State): bool = st.up

  action heartbeat: bool = {
    val observed = if (s.githubUp) Observed(s.onGitHub) else Unknown
    val known = if (s.githubUp) s.onGitHub else s.known
    val missing = s.githubUp and not(CONFIGURED.subseteq(s.onGitHub))
    val haltNow = if (IGNORE_MISSING_LABEL) false
      else if (not(s.githubUp)) s.halted
      else missing
    all {
      canHeartbeat(s),
      s' = s
        .with("labels", observed)
        .with("known", known)
        .with("halted", haltNow)
        .with("haltedByFailure", s.haltedByFailure or (haltNow and not(s.halted) and not(s.githubUp))),
    }
  }

  // ---- Minimal setup authorization ----

  // An explicit choice by a writer records the authorization.
  pure def canSetupMinimal(st: State, u: str): bool = and {
    WRITERS.contains(u),
    st.authorization == Absent,
  }

  action setupMinimal(u: str): bool = all {
    canSetupMinimal(s, u),
    s' = s
      .with("authorization", Recorded)
      .with("authLog", s.authLog.append({ byChoice: true, user: u })),
  }

  // setupRerun and any other path record nothing, unless the broken variant
  // treats a missing label or a rerun as a choice.
  action setupRerun: bool = {
    val sneak = AUTH_WITHOUT_CHOICE and s.authorization == Absent
    all {
      true,
      s' = if (sneak)
        s.with("authorization", Recorded)
          .with("authLog", s.authLog.append({ byChoice: false, user: "" }))
          .with("setupAttempts", s.setupAttempts + 1)
      else s.with("setupAttempts", s.setupAttempts + 1),
    }
  }

  action observeMissingLabels: bool = {
    val sneak = AUTH_WITHOUT_CHOICE and s.authorization == Absent and labelsMissing(s)
    all {
      true,
      s' = if (sneak)
        s.with("authorization", Recorded)
          .with("authLog", s.authLog.append({ byChoice: false, user: "" }))
          .with("setupAttempts", s.setupAttempts + 1)
      else s.with("setupAttempts", s.setupAttempts + 1),
    }
  }

  action consumeAuthorization: bool = all {
    s.authorization == Recorded,
    s' = s.with("authorization", Consumed),
  }

  // ---- Environment ----

  action advance: bool = all {
    s.now < MAX_TIME,
    s' = s.with("now", s.now + 1),
  }

  action crash: bool = all {
    s.up,
    s' = s.with("up", false).with("halted", false),
  }

  // Restart reads the saved version and never reselects it. Halted is
  // volatile, so it is lost until the next heartbeat.
  action restart: bool = {
    val switched = if (RETRY_RESELECTS)
      TASKS.fold(s, (st, t) => {
        val rec = taskOf(st, t)
        if (inPhase(rec)) setTask(st, t, rec.with("version", st.active)) else st
      })
      else s
    all {
      not(s.up),
      s' = switched.with("up", true),
    }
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
    nondet t = TASKS.oneOf()
    nondet l = CONFIGURED.oneOf()
    nondet u = USERS.oneOf()
    nondet r = 0.to(MAX_EDITS).oneOf()
    nondet v = 0.to(MAX_EDITS).oneOf()
    nondet result = Set(Valid, Invalid, Mismatch({ sentence: "sentence", setting: "setting" })).oneOf()
    nondet p = Set(Plan, Implement, Review, Landing).oneOf()
    any {
      edit,
      validate(r, result),
      activate(r),
      release(v),
      claim(t),
      enterPhase(t, p),
      launch(t),
      retry(t),
      transfer(t),
      finishPhase(t),
      closeIssue(t),
      saveClosed(t),
      markIncompatible(t),
      clearIncompatible(t),
      labelDeleted(l),
      labelRestored(l),
      readLabels,
      labelReadFails,
      heartbeat,
      setupMinimal(u),
      setupRerun,
      observeMissingLabels,
      consumeAuthorization,
      advance,
      crash,
      restart,
      githubDown,
      githubUpAgain,
    }
  }

  // ---- Invariants ----

  /// SL-I1: a task in a phase uses the version saved at entry, through
  /// retries, restarts, transfers, and version switches.
  val phaseKeepsVersion = s.phaseUses.indices().forall(k => {
    val u = s.phaseUses[k]
    val rec = taskOf(s, u.task)
    (inPhase(rec) and rec.phase == u.phase) implies rec.version == u.version
  })

  /// SL-I2: a task entering its first phase saves the version active at
  /// that step.
  val newWorkGetsActive = s.firstEntries.indices().forall(k =>
    s.firstEntries[k].saved == s.firstEntries[k].active
  )

  /// SL-I3: active is always a valid pair. Pending, invalid, and mismatched
  /// revisions never become active.
  val onlyValidPairsActive = and {
    valOf(s, s.active) == Valid,
    s.activations.indices().forall(k => s.activations[k].result == Valid),
  }

  /// SL-I4: a result for revision r never activates r after a later
  /// revision was activated, and never activates a later revision.
  val lateResultCannotActivate = s.activations.indices().forall(k => {
    val a = s.activations[k]
    a.rev == a.newest and not(a.laterActive)
  })

  /// SL-I5: every version saved on a task is in snapshots.
  val referencedSnapshotKept = TASKS.forall(t => {
    val rec = taskOf(s, t)
    (not(rec.saved) or s.snapshots.contains(rec.version))
  })

  /// SL-I6: on entry to a phase, evidence is checked against the new
  /// version. Work that would have to move is kept with a reason and does
  /// not enter.
  val boundaryRevalidates = s.entries.indices().forall(k => {
    val e = s.entries[k]
    and {
      e.evidence == e.active or e.blocked,
      e.incompatible implies (e.blocked and not(e.entered)),
      e.entered implies e.evidence == e.active,
    }
  })

  /// SL-I7: no session of a phase starts before that phase's version is saved.
  val policySavedBeforeLaunch = s.launches.indices().forall(k => s.launches[k].saved)

  /// SL-I8: while a configured label is missing, no ticket is claimed and
  /// no task changes phase. A failed request alone does not halt.
  /// Finishing and saving the work of a closed issue are not halted.
  val missingLabelHalts = and {
    s.claimsWhileMissing == 0,
    s.phaseChangesWhileMissing == 0,
    not(s.haltedByFailure),
  }

  /// SL-I9: the authorization is recorded only by an explicit minimal
  /// choice, at most once per repository identity.
  val authorizationOnlyByChoice = and {
    s.authLog.indices().forall(k => s.authLog[k].byChoice and WRITERS.contains(s.authLog[k].user)),
    s.authLog.length() <= 1,
  }

  val allInvariants = and {
    phaseKeepsVersion,
    newWorkGetsActive,
    onlyValidPairsActive,
    lateResultCannotActivate,
    referencedSnapshotKept,
    boundaryRevalidates,
    policySavedBeforeLaunch,
    missingLabelHalts,
    authorizationOnlyByChoice,
  }

  // ---- Liveness ----
  // Checked by `tests/policy_live.qnt`. F1 and F2 are fairness of the actions
  // that must get their turn. People, crashes, and outages are never fair.

  /// F1 and F2 for labels: GitHub comes back, and a heartbeat reaches it.
  temporal labelFairness = and {
    githubUpAgain.weakFair(Set(s)),
    all { s.githubUp, heartbeat }.strongFair(Set(s)),
  }

  /// SL-L1 (F1, F2): after the labels are restored, claiming and phase changes
  /// resume, unless the service stops or a label goes missing again.
  temporal labelsBackResume = labelFairness.implies(
    (s.up and CONFIGURED.subseteq(s.onGitHub) and s.halted) leadsTo (
      not(s.halted) or not(s.up) or not(CONFIGURED.subseteq(s.onGitHub))
    )
  )

  /// SL-L2 (F1): the newest valid revision eventually becomes active, unless
  /// the service stops or a newer result arrives.
  temporal validPairActivates =
    0.to(MAX_EDITS).forall(r => activate(r).weakFair(Set(s))).implies(0.to(MAX_EDITS).forall(r =>
      (s.up and r > s.active and r == newestWithResult(s) and valOf(s, r) == Valid) leadsTo (
        s.active >= r or newestWithResult(s) > r or not(s.up)
      )
    ))

  // ---- Witnesses ----
  // `quint run --invariant=<name>Never` must find a counterexample.

  /// SL-W1: one task finishes a phase under the old version while a new
  /// task runs under the new one.
  val twoVersionsRunTogether = TASKS.exists(t1 => TASKS.exists(t2 => {
    val a = taskOf(s, t1)
    val b = taskOf(s, t2)
    and {
      t1 != t2,
      a.finishedPhase,
      a.saved,
      b.session,
      b.saved,
      a.version != b.version,
    }
  }))

  val twoVersionsRunTogetherNever = not(twoVersionsRunTogether)
}

// Bounds from the plan, broken flags off. Used by `quint run` and `quint verify`.
module policyMain {
  import policy(
    TASKS = Set(1, 2),
    CONFIGURED = Set("go", "claimed"),
    WRITERS = Set("writer"),
    USERS = Set("writer", "triage"),
    MAX_EDITS = 3,
    MAX_TIME = 8,
    RETRY_RESELECTS = false,
    FIRST_KEEPS_OLD = false,
    ACTIVATE_UNVALIDATED = false,
    LATE_RESULT_WINS = false,
    DROP_REFERENCED = false,
    SKIP_REVALIDATE = false,
    LAUNCH_BEFORE_SAVE = false,
    IGNORE_MISSING_LABEL = false,
    AUTH_WITHOUT_CHOICE = false,
  ).*
}

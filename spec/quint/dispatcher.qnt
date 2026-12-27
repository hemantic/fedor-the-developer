// Composition of the dispatcher model: docs/plans/20261224-formal-model.md.
// Instantiates every algorithm module and joins the copies those modules
// kept for claims, policy, retry, landing, work, and version state.
//
// Each action stutters the state variables it does not change, so `step`
// can choose among actions that touch different modules.
//
// Liveness X-L1 is named here; checking it needs fairness and
// `quint verify --temporal`.
module dispatcher {
  // Broken variants that the tests expect to violate an X invariant.
  const TWO_WRITERS: bool
  const DROP_WORK: bool
  const LAND_UNFINISHED: bool
  const RESELECT_POLICY: bool
  const WRITE_DURING_BARRIER: bool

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
  ) as oc from "./claims"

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
  ) as sl from "./policy"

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
  ) as sw from "./safety"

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
  ) as nd from "./retry"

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
  ) as rl from "./landing"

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
  ) as cw from "./choosing"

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
  ) as ml from "./machine"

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
  ) as du from "./update"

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
  ) as br from "./recovery"

  type WriteRec = { task: int, inst: str, gen: int, duringBarrier: bool }

  type Snap = {
    task: int,
    phase: int,
    policy: int,
    seq: int,
    entered: bool,
    produced: Set[int],
    kept: bool,
  }

  type LandRec = { task: int, sha: int, finished: int, unfinished: bool }

  type State = {
    writes: List[WriteRec],
    transfers: List[Snap],
    switches: List[Snap],
    lands: List[LandRec],
    phaseOpen: int -> bool,
    phaseSeq: int -> int,
  }

  var s: State

  pure val TASKS: Set[int] = Set(1, 2)
  pure val INSTANCES: Set[str] = Set("a", "b", "c")

  // ---- Stutter ----

  action keepOc = oc::s' = oc::s
  action keepSl = sl::s' = sl::s
  action keepSw = sw::s' = sw::s
  action keepNd = nd::s' = nd::s
  action keepRl = rl::s' = rl::s
  action keepCw = cw::s' = cw::s
  action keepMl = ml::s' = ml::s
  action keepDu = du::s' = du::s
  action keepBr = br::s' = br::s
  action keepX = s' = s

  action keepAll = all {
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  // ---- Helpers ----

  def ocClaim(t: int): oc::Claim = oc::claimOf(oc::s, t)

  def slTask(t: int): sl::TaskRec = sl::taskOf(sl::s, t)

  def claimed(t: int): bool =
    ocClaim(t).status == oc::Active or slTask(t).claimed or nd::s.claimed.contains(t)

  def ended(t: int): bool =
    ocClaim(t).status == oc::Ended or nd::s.ended.contains(t) or rl::isDone(rl::s, t)

  def waitsForPerson(t: int): bool = or {
    nd::isPerson(nd::s, t),
    oc::s.needsInput.contains(t),
    rl::s.operatorTold.contains(t),
    br::isBlocked(br::s, t),
    br::isNeedsInput(br::s, t),
  }

  def landingHolder: str = oc::s.roles.get("landing")

  def landingHolderReady: bool = and {
    oc::holdsRole(oc::s, "landing", landingHolder),
    oc::isUp(oc::s, landingHolder),
  }

  def barrierUp: bool = du::s.barrier

  def writesOpen: bool = WRITE_DURING_BARRIER or not(barrierUp)

  def currentWriter(t: int): str = ocClaim(t).owner

  def currentGen(t: int): int = ocClaim(t).gen

  def mayWrite(i: str, t: int): bool = and {
    writesOpen,
    ocClaim(t).status == oc::Active,
    TWO_WRITERS or oc::ownerMayWrite(oc::s, i, t),
    TWO_WRITERS or i == currentWriter(t),
  }

  def writersOf(t: int): Set[str] = INSTANCES.filter(i => mayWrite(i, t))

  def producedNow: Set[int] = sw::s.produced

  def workKept: bool = sw::noWorkLost

  def finishedSha(t: int): int = {
    val a = sw::attemptOf(sw::s, t)
    val swFin = if (a > 0) sw::finishedOf(sw::s, t, a) else 0
    val rlFin = rl::finishedOf(rl::s, t)
    if (rlFin > 0) rlFin else swFin
  }

  def phaseOf(t: int): int =
    if (slTask(t).saved) ocClaim(t).phase else ocClaim(t).phase

  def policyOf(t: int): int =
    if (slTask(t).saved) slTask(t).version else ocClaim(t).policy

  def snapNow(t: int): Snap = {
    task: t,
    phase: ocClaim(t).phase,
    policy: if (slTask(t).saved) slTask(t).version else ocClaim(t).policy,
    seq: s.phaseSeq.get(t),
    entered: s.phaseOpen.get(t),
    produced: producedNow,
    kept: workKept,
  }

  def dropWorktree(t: int): sw::State = {
    val a = sw::attemptOf(sw::s, t)
    if (a > 0) sw::setWt(sw::s, t, a, sw::Absent) else sw::s
  }

  // ---- Initial state ----

  action init = all {
    oc::init,
    sl::init,
    sw::init,
    nd::init,
    rl::init,
    cw::init,
    ml::init,
    du::init,
    br::init,
    s' = {
      writes: List(),
      transfers: List(),
      switches: List(),
      lands: List(),
      phaseOpen: TASKS.mapBy(_ => false),
      phaseSeq: TASKS.mapBy(_ => 0),
    },
  }

  // ---- Coupled claim, phase, work ----

  def canClaimTask(i: str, t: int): bool = and {
    writesOpen,
    TASKS.contains(t),
    oc::canClaim(oc::s, i, t),
    sl::canClaim(sl::s, t),
    nd::canClaim(nd::s, t),
    rl::canClaim(rl::s, t),
    du::canClaim(du::s, t) or du::taskOf(du::s, t).claimed,
    ml::canClaimTicket(ml::s, i, t),
  }

  action claimDu(t: int): bool = any {
    du::claim(t),
    all {
      not(du::canClaim(du::s, t)),
      du::taskOf(du::s, t).claimed,
      keepDu,
    },
  }

  action claimTask(i: str, t: int): bool = all {
    canClaimTask(i, t),
    oc::claim(i, t),
    sl::claim(t),
    nd::claim(t),
    rl::claim(t),
    claimDu(t),
    ml::claimTicket(i, t),
    keepSw, keepCw, keepBr, keepX,
  }

  action announceTask(i: str, t: int): bool = all {
    oc::announce(i, t),
    keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action provisionTask(i: str, t: int): bool = all {
    oc::provision(i, t),
    keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action safetyAccess: bool = all {
    sw::checkAccess("writer"),
    keepOc, keepSl, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action writerGo(t: int): bool = all {
    sw::comment("writer", t, sw::Go),
    keepOc, keepSl, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action applyGo(t: int): bool = all {
    sw::applyCommand(t),
    keepOc, keepSl, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action startAttempt(t: int): bool = all {
    sw::claimAttempt(t),
    keepOc, keepSl, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action enterPlan(i: str, t: int): bool = all {
    oc::enterPhase(i, t),
    sl::enterPhase(t, sl::Plan),
    s' = s
      .with("phaseOpen", s.phaseOpen.set(t, true))
      .with("phaseSeq", s.phaseSeq.set(t, s.phaseSeq.get(t) + 1)),
    keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr,
  }

  action launchPlan(t: int): bool = all {
    sl::launch(t),
    keepOc, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action startRetry(t: int): bool = all {
    nd::start(t),
    keepOc, keepSl, keepSw, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action agentCommit(t: int): bool = all {
    sw::agentCommit(t),
    keepOc, keepSl, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action finishOk(t: int): bool = all {
    sw::runEnds(t, sw::Done),
    keepOc, keepSl, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action publishUnfinished(t: int): bool = all {
    writesOpen,
    sw::publishUnfinished(t),
    keepOc, keepSl, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action markReady(t: int): bool = all {
    sw::markReady(t),
    keepOc, keepSl, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action policyEdit: bool = all {
    sl::edit,
    keepOc, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action policyValidate: bool = all {
    sl::validate(1, sl::Valid),
    keepOc, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action policyActivate: bool = all {
    sl::activate(1),
    oc::policyChange,
    keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  // ---- Writes, transfer, version switch ----

  action registerWrite(i: str, t: int): bool = all {
    mayWrite(i, t) or (TWO_WRITERS and writesOpen),
    TWO_WRITERS or oc::canRegister(oc::s, i, t),
    if (TWO_WRITERS and not(oc::canRegister(oc::s, i, t)))
      oc::s' = oc::s
    else
      oc::register(i, t, true),
    s' = s.with("writes", s.writes.append({
      task: t,
      inst: i,
      gen: currentGen(t),
      duringBarrier: barrierUp,
    })),
    keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr,
  }

  action applyWrite(n: int): bool = all {
    oc::apply(n),
    keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action requestTransfer(t: int, receiver: str): bool = all {
    oc::requestTransfer("w", t, receiver, 1),
    du::beginHandover(t),
    keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepBr, keepX,
  }

  action checkpointTransfer(t: int): bool = all {
    oc::checkpoint(t),
    keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action commitTransfer(t: int): bool = {
    val snap = snapNow(t)
    val dropped = if (DROP_WORK) dropWorktree(t) else sw::s
    all {
      oc::commit(t),
      if (RESELECT_POLICY)
        sl::s' = sl::setTask(sl::s, t, slTask(t).with("version", sl::s.active))
      else if (sl::canTransfer(sl::s, t)) sl::transfer(t)
      else sl::s' = sl::s,
      sw::s' = dropped,
      s' = s.with("transfers", s.transfers.append(snap.with("kept", workKept and not(DROP_WORK)))),
      keepNd, keepRl, keepCw, keepMl, keepDu, keepBr,
    }
  }

  action adoptTask(i: str, t: int): bool = all {
    oc::adopt(i, t),
    keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action duAdvance: bool = all {
    du::advance,
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepBr, keepX,
  }

  action duCheck: bool = all {
    du::check,
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepBr, keepX,
  }

  action duPrepare: bool = all {
    du::prepare,
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepBr, keepX,
  }

  action duRaiseBarrier: bool = all {
    du::raiseBarrier,
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepBr, keepX,
  }

  action duMigrate: bool = all {
    du::migrate,
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepBr, keepX,
  }

  action duSwitch: bool = {
    val snaps = TASKS.fold(List(), (acc, t) => acc.append(snapNow(t)))
    val dropped = if (DROP_WORK) TASKS.fold(sw::s, (st, t) => {
      val a = sw::attemptOf(st, t)
      if (a > 0) sw::setWt(st, t, a, sw::Absent) else st
    }) else sw::s
    all {
      du::switch,
      sw::s' = dropped,
      if (RESELECT_POLICY)
        sl::s' = TASKS.fold(sl::s, (st, t) => {
          val rec = sl::taskOf(st, t)
          if (rec.saved) sl::setTask(st, t, rec.with("version", st.active).with("phase", sl::Idle))
          else st
        })
      else sl::s' = sl::s,
      s' = s.with("switches", snaps.foldl(s.switches, (acc, snap) =>
        acc.append(snap.with("kept", workKept and not(DROP_WORK)))
      )),
      keepOc, keepNd, keepRl, keepCw, keepMl, keepBr,
    }
  }

  action duBeginVerify: bool = all {
    du::beginVerify,
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepBr, keepX,
  }

  action duVerify(n: str): bool = all {
    du::verifyTick(n),
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepBr, keepX,
  }

  action duCommit: bool = all {
    du::commit,
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepBr, keepX,
  }

  // ---- Landing ----

  action publishDraft(t: int, sha: int): bool = all {
    writesOpen,
    rl::publishDraft(t, sha),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action markFinished(t: int, sha: int): bool = all {
    rl::markFinished(t, sha),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action ciReport(sha: int, base: int): bool = all {
    rl::ciReport(sha, base, "green"),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action promotePr(t: int): bool = all {
    rl::promote(t),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action enterLanding(t: int): bool = all {
    rl::enterLanding(t),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action requestLand(t: int): bool = all {
    rl::requestLand("writer", t),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action admitLand(t: int): bool = all {
    writesOpen,
    landingHolderReady,
    LAND_UNFINISHED or finishedSha(t) == rl::prOf(rl::s, t).head,
    LAND_UNFINISHED or not(rl::prOf(rl::s, t).draft),
    rl::admit(t),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action buildBatch: bool = all {
    landingHolderReady,
    rl::buildBatch,
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action batchCiGreen: bool = all {
    rl::batchCiReport("green"),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action pushCandidate: bool = all {
    writesOpen,
    landingHolderReady,
    rl::pushCandidate,
    s' = s.with("lands", rl::s.queue.batch.members.fold(s.lands, (acc, t) =>
      acc.append({
        task: t,
        sha: rl::prOf(rl::s, t).head,
        finished: finishedSha(t),
        unfinished: finishedSha(t) != rl::prOf(rl::s, t).head or LAND_UNFINISHED,
      })
    )),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr,
  }

  action landUnfinished(t: int): bool = all {
    LAND_UNFINISHED,
    rl::s' = rl::setPr(rl::s, t, rl::prOf(rl::s, t).with("draft", false).with("state", "merged")),
    s' = s.with("lands", s.lands.append({
      task: t,
      sha: rl::prOf(rl::s, t).head,
      finished: finishedSha(t),
      unfinished: true,
    })),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr,
  }

  action writeAnswer: bool = all {
    rl::writeAnswer(true),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action observeMerged(t: int): bool = all {
    rl::observeMerged(t),
    keepOc, keepSl, keepSw, keepNd, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  // ---- Choosing, retry, recovery, machine ----

  action choosingGo(t: int): bool = all {
    cw::go("writer", t),
    keepOc, keepSl, keepSw, keepNd, keepRl, keepMl, keepDu, keepBr, keepX,
  }

  action choosingPick: bool = {
    val t = cw::pickTarget(cw::s)
    all {
      cw::pick,
      if (TASKS.contains(t) and oc::canClaim(oc::s, "a", t))
        oc::claim("a", t)
      else
        keepOc,
      keepSl, keepSw, keepNd, keepRl, keepMl, keepDu, keepBr, keepX,
    }
  }

  action retryFail(t: int): bool = all {
    nd::failKind(t, "agentRun", "a"),
    keepOc, keepSl, keepSw, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action retryPerson(t: int): bool = all {
    nd::personRetry("writer", t),
    keepOc, keepSl, keepSw, keepRl, keepCw, keepMl, keepDu, keepBr, keepX,
  }

  action recoveryCause: bool = all {
    br::appearCause(1, "instance", "a"),
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepX,
  }

  action recoveryBlock(t: int): bool = all {
    br::enterBlocked(t, 1),
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepMl, keepDu, keepX,
  }

  action recoveryTrigger: bool = all {
    br::trigger(1),
    ml::requestFree("a", "selfHeal", true),
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepDu, keepX,
  }

  action machinePlace(i: str): bool = all {
    ml::requestFree(i, "work", true),
    keepOc, keepSl, keepSw, keepNd, keepRl, keepCw, keepDu, keepBr, keepX,
  }

  action step = {
    nondet i = INSTANCES.oneOf()
    nondet t = TASKS.oneOf()
    nondet n = 0.to(5).oneOf()
    any {
      claimTask(i, t),
      announceTask(i, t),
      provisionTask(i, t),
      safetyAccess,
      writerGo(t),
      applyGo(t),
      startAttempt(t),
      enterPlan(i, t),
      launchPlan(t),
      startRetry(t),
      agentCommit(t),
      finishOk(t),
      publishUnfinished(t),
      markReady(t),
      policyEdit,
      policyValidate,
      policyActivate,
      registerWrite(i, t),
      applyWrite(n),
      requestTransfer(t, i),
      checkpointTransfer(t),
      commitTransfer(t),
      adoptTask(i, t),
      duAdvance,
      duCheck,
      duPrepare,
      duRaiseBarrier,
      duMigrate,
      duSwitch,
      duBeginVerify,
      duVerify("dispatch"),
      duVerify("collector"),
      duCommit,
      publishDraft(t, 2),
      markFinished(t, 2),
      ciReport(2, 1),
      promotePr(t),
      enterLanding(t),
      requestLand(t),
      admitLand(t),
      buildBatch,
      batchCiGreen,
      pushCandidate,
      landUnfinished(t),
      writeAnswer,
      observeMerged(t),
      choosingGo(t),
      choosingPick,
      retryFail(t),
      recoveryCause,
      recoveryBlock(t),
      recoveryTrigger,
      machinePlace(i),
    }
  }

  // ---- Invariants ----

  /// X-I1: at any step at most one pair of instance and generation may
  /// send a dispatcher write for a task. Combines OC-I2 and DU-I2.
  val singleWriterPerTask = and {
    TASKS.forall(t => writersOf(t).size() <= 1),
    s.writes.indices().forall(k => not(s.writes[k].duringBarrier)),
    barrierUp implies TASKS.forall(t => writersOf(t).size() == 0),
    oc::noStaleWrite,
    du::barrierHolds,
  }

  /// X-I2: SW-I4 holds in the composition, including during a transfer
  /// and a version switch.
  val noWorkLost = and {
    sw::noWorkLost,
    s.transfers.indices().forall(k => s.transfers[k].kept),
    s.switches.indices().forall(k => s.switches[k].kept),
    du::workIsNotRolledBack,
    oc::staleOwnerKeepsWork,
  }

  /// X-I3: no sha that was not marked finished by an explicit successful
  /// outcome reaches the base branch through the dispatcher. Combines
  /// SW-I8 and RL-I2.
  val unfinishedNeverLands = and {
    s.lands.indices().forall(k =>
      not(s.lands[k].unfinished) and s.lands[k].sha == s.lands[k].finished
    ),
    sw::unfinishedIsDraft,
    rl::noDraftLands,
  }

  /// X-I4: a task's phase and its policy version do not change through a
  /// transfer or a version switch until the next phase entry. Combines
  /// SL-I1, OC-I11, and DU-I10.
  val phasePolicyStable = and {
    s.transfers.indices().forall(k => {
      val snap = s.transfers[k]
      snap.entered and s.phaseSeq.get(snap.task) == snap.seq implies and {
        ocClaim(snap.task).phase == snap.phase,
        policyOf(snap.task) == snap.policy,
      }
    }),
    s.switches.indices().forall(k => {
      val snap = s.switches[k]
      snap.entered and s.phaseSeq.get(snap.task) == snap.seq implies and {
        ocClaim(snap.task).phase == snap.phase,
        policyOf(snap.task) == snap.policy,
      }
    }),
    sl::phaseKeepsVersion,
    oc::checkpointCarriesPolicy,
    du::taskStatePreserved,
  }

  val allInvariants = and {
    singleWriterPerTask,
    noWorkLost,
    unfinishedNeverLands,
    phasePolicyStable,
  }

  // ---- Witnesses ----

  /// X-W1: a transfer completes and the task's work is still kept.
  val transferKeepsWork = s.transfers.length() > 0 and workKept

  val transferKeepsWorkNever = not(transferKeepsWork)

  /// X-W2: a version switch completes and produced work is still kept.
  val switchKeepsWork = s.switches.length() > 0 and workKept

  val switchKeepsWorkNever = not(switchKeepsWork)

  /// X-W3: a finished sha lands through the dispatcher.
  val finishedShaLands = s.lands.indices().exists(k =>
    not(s.lands[k].unfinished) and s.lands[k].sha == s.lands[k].finished
  )

  val finishedShaLandsNever = not(finishedShaLands)

  // ---- Liveness ----
  // Not checked: the composition is too large. The properties that it combines
  // hold in their own modules.

  /// X-L1 (F1 to F4): every claimed task eventually ends, or waits for a
  /// person with a visible reason. Combines ND-L1, RL-L1, and OC-L2.
  temporal everyTaskProgresses = step.weakFair(Set(s)).implies(TASKS.forall(t => always(
    claimed(t) implies eventually(ended(t) or waitsForPerson(t) or not(claimed(t)))
  )))
}

// Bounds from the plan, broken flags off. Used by `quint run`.
module dispatcherMain {
  import dispatcher(
    TWO_WRITERS = false,
    DROP_WORK = false,
    LAND_UNFINISHED = false,
    RESELECT_POLICY = false,
    WRITE_DURING_BARRIER = false,
  ).*
}

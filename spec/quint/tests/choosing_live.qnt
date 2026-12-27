// Liveness of CW on small bounds, checked with
// `quint verify --backend tlc --temporal`. The step leaves out `/take`,
// Dependabot, and pull requests, which no property here needs. `disturb`
// limits what would repeat without an end.
module choosing_live {
  import choosing(
    TICKETS = Set(1, 2),
    PRS = Set(6),
    PAGE_SIZE = 1,
    LIMIT = 1,
    USERS = Set("writer", "other"),
    ACCESS = Map("writer" -> "Write", "other" -> "Read"),
    WRITER = "writer",
    OTHER = "other",
    GH_ACCOUNT = "gh",
    INSTANCE = "inst",
    MAX_TIME = 0,
    MAX_SHA = 1,
    MAX_PAGES = 2,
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
  ).* from "../choosing"


  var left: int

  action liveInit = all { init, left' = 4 }

  action free = {
    nondet t = TICKETS.oneOf()
    any {
      pick,
      startPass,
      takeMember(t),
      advancePass(t),
      readLinks(t),
      crash,
      restart,
      githubDown,
      githubUpAgain,
    }
  }

  action disturb = {
    nondet t = TICKETS.oneOf()
    any {
      openIssue(t),
      closeIssue(t),
      go(WRITER, t),
      addBlocker(t, 3 - t),
      assignTicket(t, OTHER),
      setLinked(t),
      setLinksUnknown(t),
      processChanged,
    }
  }

  action liveStep = any {
    all { free, left' = left },
    all { left > 0, disturb, left' = left - 1 },
  }
}

// Broken variants of the choosing-work model. Each test reaches a state
// that violates an invariant, which shows the invariant is not vacuous.
module choosing_broken_test {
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
    CLAIM_UNFREE = true,
    SKIP_WRITES_GITHUB = true,
    STOP_ON_LATE_ASSIGN = true,
    PASS_INCLUDES_LATER = true,
    RERUN_CREATES_INVENTORY = true,
    UNKNOWN_AS_UNLINKED = true,
    RECOVER_NEW_ATTEMPT = true,
    AFTER_PASS_WITHOUT_START = true,
    TAKE_IGNORES_REFUSAL = true,
    FORCE_OR_DELETE_BRANCH = true,
    DIRECT_LAND_DEPENDABOT = true,
  ).* from "../choosing"

  /// CW-I1 breaks when a ticket assigned to another person is claimed.
  run claimUnfreeTest =
    init
      .then(assignTicket(1, "other"))
      .then(go("writer", 1))
      .then(pick)
      .expect(not(onlyFreeTickets))

  /// CW-I2 breaks when a skip writes to GitHub.
  run skipWritesGithubTest =
    init
      .then(skip(1, "assigned to another person"))
      .expect(not(skipWritesNothing))

  /// CW-I3 breaks when a later assignment stops a claimed task.
  run stopOnLateAssignTest =
    init
      .then(go("writer", 1))
      .then(pick)
      .then(assignTicket(1, "other"))
      .expect(not(startConditionsOnlyAtStart))

  /// CW-I4 breaks when a later issue enters the inventory.
  run passIncludesLaterTest =
    init
      .then(startPass)
      .then(openIssue(2))
      .expect(not(passIsBounded))

  /// CW-I5 breaks when a setup rerun creates another inventory.
  run rerunCreatesInventoryTest =
    init
      .then(startPass)
      .then(setupRerun)
      .expect(not(authorizationConsumedOnce))

  /// CW-I6 breaks when an unknown link check is treated as unlinked.
  run unknownAsUnlinkedTest =
    init
      .then(setLinksUnknown(1))
      .then(startPass)
      .then(admitFromPass(1))
      .expect(not(uncheckedNeverStarts))

  /// CW-I7 breaks when recovery after a crash creates a new attempt.
  run recoverNewAttemptTest =
    init
      .then(startPass)
      .then(admitFromPass(1))
      .then(crash)
      .then(restart)
      .then(admitFromPass(1))
      .expect(not(oneAttemptPerStart))

  /// CW-I8 breaks when a new issue after the pass is claimed without /go.
  run afterPassWithoutStartTest =
    init
      .then(startPass)
      .then(admitFromPass(1))
      .then(advancePass(1))
      .then(publishPr(1))
      .then(personMerge(1))
      .then(closeIssue(1))
      .then(openIssue(2))
      .then(pick)
      .expect(not(afterPassNeedsStart))

  /// CW-I9 breaks when /take claims a fork.
  run takeIgnoresRefusalTest =
    init
      .then(openTakePr(6, true, false))
      .then(commentTake("writer", 6))
      .then(take("writer", 6))
      .expect(not(takeRefusals))

  /// CW-I10 breaks when landing deletes a taken branch.
  run forceOrDeleteBranchTest =
    init
      .then(openTakePr(6, false, false))
      .then(commentTake("writer", 6))
      .then(take("writer", 6))
      .then(fetchAuthorBranch(6))
      .then(personMerge(6))
      .expect(not(authorBranchKept))

  /// CW-I11 breaks when Dependabot lands without the queue.
  run directLandDependabotTest =
    init
      .then(openDependabot(7))
      .then(enqueueDependabot(7))
      .expect(not(dependabotThroughQueue))
}

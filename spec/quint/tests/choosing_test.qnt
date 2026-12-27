// Scenarios of docs/plans/20261223-choosing-work.md, section Model.
module choosing_test {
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
  ).* from "../choosing"

  /// CW-S1: a ticket assigned to another person is skipped, then taken
  /// after unassignment.
  run cwS1Test =
    init
      .then(assignTicket(1, "other"))
      .then(go("writer", 1))
      .expect(not(canPick(s)))
      .then(skip(1, "assigned to another person"))
      .expect(skippedOf(s, 1) == "assigned to another person" and skipWritesNothing)
      .then(unassignTicket(1, "other"))
      .then(pick)
      .expect(isClaimed(s, 1) and onlyFreeTickets and allInvariants)

  /// CW-S2: a ticket assigned to the gh account is taken.
  run cwS2Test =
    init
      .then(assignTicket(1, "gh"))
      .then(go("writer", 1))
      .then(pick)
      .expect(isClaimed(s, 1) and allInvariants)

  /// CW-S3, CW-I1: a writer can start a ticket assigned to the account,
  /// not one assigned only to another person.
  run cwS3Test =
    init
      .then(openIssue(2))
      .then(assignTicket(1, "gh"))
      .then(assignTicket(2, "other"))
      .then(go("writer", 1))
      .then(go("writer", 2))
      .expect(freeForPick(s, 1) and not(freeForPick(s, 2)))
      .then(pick)
      .expect(isClaimed(s, 1) and not(isClaimed(s, 2)) and onlyFreeTickets and allInvariants)

  /// CW-S4, CW-L2: a blocked ticket is taken after its blocker closes.
  run cwS4Test =
    init
      .then(openIssue(2))
      .then(addBlocker(2, 1))
      .then(go("writer", 2))
      .expect(not(canPick(s)))
      .then(skip(2, "blocked"))
      .then(closeIssue(1))
      .then(pick)
      .expect(isClaimed(s, 2) and allInvariants)

  /// CW-S5, CW-L1: many skipped tickets in front; the next free one is
  /// taken. Page size 2.
  run cwS5Test =
    init
      .then(openIssue(2))
      .then(openIssue(3))
      .then(openIssue(4))
      .then(assignTicket(1, "other"))
      .then(assignTicket(2, "other"))
      .then(assignTicket(3, "other"))
      .then(go("writer", 1))
      .then(go("writer", 2))
      .then(go("writer", 3))
      .then(go("writer", 4))
      .then(skip(1, "assigned to another person"))
      .then(skip(2, "assigned to another person"))
      .then(skip(3, "assigned to another person"))
      .expect(pagesRead(s) >= 2 and pickTarget(s) == 4)
      .then(pick)
      .expect(isClaimed(s, 4) and not(isClaimed(s, 1)) and allInvariants)

  /// CW-S6, CW-W1: the minimal pass takes eligible unlinked issues, skips
  /// linked ones, creates no labels or CI.
  run cwS6Test =
    init
      .then(openIssue(2))
      .then(setLinked(2))
      .then(startPass)
      .expect(not(s.labelsCreated) and not(s.ciCreated) and s.inventory.members.contains(1))
      .then(admitFromPass(1))
      .then(advancePass(1))
      .then(advancePass(2))
      .expect(dispOf(s, 1) == Admitted and dispOf(s, 2) == Skipped("linked"))
      .then(publishPr(1))
      .then(personMerge(1))
      .expect(passLands and allInvariants)

  /// CW-S7, CW-I4, CW-I5, CW-I6: a crash during the pass duplicates
  /// nothing; later issues stay out; no authorization or an unknown link
  /// starts nothing.
  run cwS7Test =
    init
      .expect(s.authorization == Recorded and not(canSetupMinimal(s, "writer")))
      .then(setLinksUnknown(1))
      .then(startPass)
      .expect(s.authorization == Consumed and not(canStartPass(s)) and not(canAdmitFromPass(s, 1)))
      .then(advancePass(1))
      .expect(dispOf(s, 1) == Unchecked and uncheckedNeverStarts)
      .then(crash)
      .then(restart)
      .expect(s.inventory.exists and s.inventoryCreates == 1)
      .then(setupRerun)
      .expect(s.inventoryCreates == 1 and authorizationConsumedOnce)
      .then(openIssue(2))
      .expect(not(s.inventory.members.contains(2)) and passIsBounded)
      .then(setUnlinked(1))
      .then(admitFromPass(1))
      .then(advancePass(1))
      .expect(isClaimed(s, 1) and claimOf(s, 1).attempt == 1 and allInvariants)

  /// CW-S8, CW-I7: a crash after the claim recovers the same attempt; a
  /// racing start makes one attempt.
  run cwS8Test =
    init
      .then(startPass)
      .then(admitFromPass(1))
      .expect(claimOf(s, 1).attempt == 1 and dispOf(s, 1) == Pending)
      .then(crash)
      .then(restart)
      .then(admitFromPass(1))
      .then(advancePass(1))
      .expect(claimOf(s, 1).attempt == 1 and dispOf(s, 1) == Admitted and oneAttemptPerStart)
      .then(publishPr(1))
      .then(personMerge(1))
      .then(openIssue(2))
      .then(go("writer", 2))
      .then(pick)
      .expect(claimOf(s, 2).attempt == 1)
      .then(setupRerun)
      .expect(claimOf(s, 2).storedText == ticketOf(s, 2).text and allInvariants)

  /// CW-S8 racing start: an explicit start racing the pass makes one attempt.
  run cwS8RaceTest =
    init
      .then(startPass)
      .then(go("writer", 1))
      .then(pick)
      .expect(isClaimed(s, 1) and not(canAdmitFromPass(s, 1)))
      .then(advancePass(1))
      .expect(claimOf(s, 1).attempt == 1 and oneAttemptPerStart and allInvariants)

  /// CW-S9, CW-I10: after /take, failing CI turns green and the author's
  /// commits stay.
  run cwS9Test =
    init
      .then(openTakePr(6, false, false))
      .then(commentTake("writer", 6))
      .then(take("writer", 6))
      .then(failCi(6))
      .then(authorPush(6))
      .then(fetchAuthorBranch(6))
      .then(fixCi(6))
      .expect(and {
        prOf(s, 6).ciGreen,
        branchOf(s, 6).authorShas.subseteq(branchOf(s, 6).shas),
        authorBranchKept,
        allInvariants,
      })

  /// CW-S10, SW-I1, CW-I9: /take without write access does nothing; on a
  /// fork it is refused.
  run cwS10Test =
    init
      .then(openTakePr(6, false, false))
      .then(commentTake("other", 6))
      .expect(not(takeOf(s, 6).present) and not(canTake(s, "other", 6)))
      .then(openTakePr(7, true, false))
      .then(commentTake("writer", 7))
      .expect(not(canTake(s, "writer", 7)) and takeRefusals and allInvariants)

  /// CW-S11, CW-I10: a taken branch is not deleted after landing.
  run cwS11Test =
    init
      .then(openTakePr(6, false, false))
      .then(commentTake("writer", 6))
      .then(take("writer", 6))
      .then(fetchAuthorBranch(6))
      .then(personMerge(6))
      .expect(not(branchOf(s, 6).deleted) and branchOf(s, 6).exists and authorBranchKept and allInvariants)

  /// CW-S12, CW-I11: Dependabot lands only through the queue, by command
  /// when auto is off.
  run cwS12Test =
    init
      .then(enableCi)
      .then(openDependabot(7))
      .expect(not(canEnqueueDependabot(s, 7)))
      .then(requestLand("writer", 7))
      .then(enqueueDependabot(7))
      .expect(depOf(s, 7).inQueue)
      .then(landDependabot(7))
      .expect(depOf(s, 7).landed and dependabotThroughQueue and allInvariants)
      .then(disableCi)
      .then(openDependabot(6))
      .then(requestLand("writer", 6))
      .expect(not(canEnqueueDependabot(s, 6)))
      .then(queueDown)
      .then(enableCi)
      .expect(not(canEnqueueDependabot(s, 6)) and allInvariants)

  /// CW-S13, CW-I8: after the pass a new issue waits for /go.
  run cwS13Test =
    init
      .then(startPass)
      .then(admitFromPass(1))
      .then(advancePass(1))
      .then(publishPr(1))
      .then(personMerge(1))
      .then(openIssue(2))
      .expect(not(canPick(s)) and not(canAdmitFromPass(s, 2)))
      .then(go("writer", 2))
      .then(pick)
      .expect(isClaimed(s, 2) and afterPassNeedsStart and allInvariants)

  /// CW-I3: assignment after the claim does not stop the task.
  run lateAssignKeepsTaskTest =
    init
      .then(go("writer", 1))
      .then(pick)
      .then(assignTicket(1, "other"))
      .expect(isClaimed(s, 1) and s.held.contains(1) and startConditionsOnlyAtStart and allInvariants)

  /// An unreadable blocker keeps the ticket from starting.
  run unreadableBlockerStaysTest =
    init
      .then(openIssue(2))
      .then(addUnreadableBlocker(2, 1))
      .then(go("writer", 2))
      .expect(not(canPick(s)) and allInvariants)
}

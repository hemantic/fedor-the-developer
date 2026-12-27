// Scenarios of docs/plans/20261223-machine-level.md, section Model.
module machine_test {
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
  ).* from "../machine"

  run aHolds =
    init
      .then(requestPlace("a", "work", 1, true))
      .then(startSession("a", 1))

  run twoHold =
    aHolds
      .then(requestPlace("b", "planning", 2, true))
      .then(startSession("b", 2))

  /// ML-S1: three instances with many tickets never exceed the limit;
  /// each gets places.
  run mlS1Test =
    init
      .then(claimTicket("a", 1))
      .then(claimTicket("b", 2))
      .then(claimTicket("c", 3))
      .then(claimTicket("a", 4))
      .then(requestPlace("a", "work", 1, true))
      .then(startSession("a", 1))
      .then(requestPlace("b", "work", 2, true))
      .then(startSession("b", 2))
      .expect(placeCount(s) == 2 and machineLimit and instanceLimit)
      .then(requestPlace("c", "work", 3, true))
      .expect(isWaiting(s, "c") and placeCount(s) == 2 and not(canStartSession(s, "c", 3)))
      .then(endSession(1))
      .then(freePlace(1))
      .expect(hasLaunch(s, "c", 3) and not(isWaiting(s, "c")) and oldestWaiterFirst)
      .then(startSession("c", 3))
      .expect(allInstancesServed and machineLimit and allInvariants)

  /// ML-S2: after a forced stop a live session still counts; ended ones
  /// free places.
  run mlS2Test =
    twoHold
      .then(serviceCrash("a"))
      .expect(and {
        placeCount(s) == 2,
        hasLaunch(s, "a", 1),
        sessionById(s, 1).state == "live",
        not(canStartSession(s, "c", 3)),
        placeFollowsSession,
        allInvariants,
      })
      .then(serviceRestart("a"))
      .expect(placeCount(s) == 2 and hasLaunch(s, "a", 1) and placeFollowsSession)
      .then(endSession(1))
      .then(freePlace(1))
      .expect(placeCount(s) == 1 and not(hasLaunch(s, "a", 1)))
      .then(requestPlace("c", "review", 3, true))
      .then(startSession("c", 3))
      .expect(placeCount(s) == 2 and sessionById(s, 3).state == "live" and allInvariants)

  /// ML-S3: below the reserve nothing is claimed; started tasks finish.
  run mlS3Test =
    init
      .then(claimTicket("a", 1))
      .then(requestPlace("a", "work", 1, true))
      .then(startSession("a", 1))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .expect(knownOf(s, ACCOUNT, "graphql") == 1 and belowReserve(s))
      .expect(not(canClaimTicket(s, "b", 2)) and reserveStopsClaims)
      .then(continueStarted("a", 1))
      .then(endSession(1))
      .then(freePlace(1))
      .expect(sessionById(s, 1).state == "ended" and placeCount(s) == 0 and allInvariants)

  /// ML-S4: one instance meets exhaustion; the others send nothing until reset.
  run mlS4Test =
    init
      .then(ghRequest("a", "graphql"))
      .then(rateLimited("a", "graphql"))
      .expect(and {
        isExhausted(s, ACCOUNT, "graphql"),
        not(canGhRequest(s, "b", "graphql")),
        not(canGhRequest(s, "c", "graphql")),
        canGhRequest(s, "b", "rest"),
        exhaustionIsShared,
        allInvariants,
      })
      .then(advance)
      .then(advance)
      .then(advance)
      .expect(not(isExhausted(s, ACCOUNT, "graphql")) and canGhRequest(s, "b", "graphql") and allInvariants)

  /// ML-I2: an instance stays within its own limit.
  run instanceLimitTest =
    init
      .then(requestPlace("a", "work", 1, true))
      .then(requestPlace("a", "planning", 2, true))
      .expect(instancePlaces(s, "a") == 2 and not(canRequestPlace(s, "a", "review", 3, true)) and instanceLimit)

  /// ML-I4: a freed place goes to the waiter that got one longest ago.
  run oldestWaiterTest =
    init
      .then(requestPlace("a", "work", 1, true))
      .then(startSession("a", 1))
      .then(requestPlace("a", "planning", 2, true))
      .then(startSession("a", 2))
      .then(advance)
      .then(requestPlace("b", "review", 3, true))
      .then(advance)
      .then(requestPlace("c", "selfHeal", 4, true))
      .expect(isWaiting(s, "b") and isWaiting(s, "c"))
      .then(endSession(1))
      .then(freePlace(1))
      .expect(hasLaunch(s, "b", 3) and isWaiting(s, "c") and oldestWaiterFirst and allInvariants)

  /// ML-I5: a damaged file blocks starts and stops until it is rebuilt.
  run damagedFileTest =
    aHolds
      .then(damageFile)
      .then(rebuild)
      .expect(and {
        s.fileState == "rebuilding",
        not(canStartSession(s, "b", 2)),
        not(canStopSession(s, 1)),
        sessionById(s, 1).state == "live",
      })
      .then(finishRebuild)
      .expect(s.fileState == "ok" and hasLaunch(s, "a", 1) and allInvariants)

  /// ML-I9: a chat session takes no place.
  run chatNotCountedTest =
    twoHold
      .then(startChat("c"))
      .expect(placeCount(s) == 2 and sessionById(s, 3).chat and chatNotCounted and allInvariants)

  /// ML-I10: every counted kind takes a place.
  run everyKindCountsTest =
    init
      .then(requestPlace("a", "queueRepair", 1, true))
      .then(startSession("a", 1))
      .then(requestPlace("b", "selfImprovement", 2, true))
      .then(startSession("b", 2))
      .expect(everyKindCounts and placeCount(s) == 2 and allInvariants)

  /// Started tasks of an instance go before its new tickets.
  run startedBeforeNewTest =
    init
      .then(claimTicket("a", 1))
      .expect(startedNeedsPlace(s, "a") and not(canRequestPlace(s, "a", "work", 2, false)))
      .then(requestPlace("a", "work", 1, true))
      .expect(hasLaunch(s, "a", 1) and allInvariants)

  /// An unknown session keeps its place until the outcome is checked.
  run unknownKeepsPlaceTest =
    aHolds
      .then(loseOutcome(1))
      .expect(sessionById(s, 1).state == "unknown" and hasLaunch(s, "a", 1) and not(canFreePlace(s, 1)))
      .then(checkOutcome(1))
      .then(freePlace(1))
      .expect(placeCount(s) == 0 and allInvariants)

  /// Lowering the limit stops no session.
  run lowerLimitTest =
    twoHold
      .then(lowerLimit(1))
      .expect(s.limit == 1 and placeCount(s) == 2 and sessionById(s, 1).state == "live" and allInvariants)
      .then(endSession(1))
      .then(freePlace(1))
      .expect(placeCount(s) == 1 and s.limit == 1)
      .then(requestPlace("c", "work", 3, true))
      .expect(isWaiting(s, "c") and placeCount(s) == 1)
      .then(endSession(2))
      .then(freePlace(2))
      .expect(hasLaunch(s, "c", 3) and not(isWaiting(s, "c")) and allInvariants)

  /// ML-W1: each of three instances runs a session.
  run allInstancesServedTest =
    mlS1Witness

  run mlS1Witness =
    init
      .then(requestPlace("a", "work", 1, true))
      .then(startSession("a", 1))
      .then(requestPlace("b", "planning", 2, true))
      .then(startSession("b", 2))
      .then(endSession(1))
      .then(freePlace(1))
      .then(requestPlace("c", "review", 3, true))
      .then(startSession("c", 3))
      .expect(allInstancesServed and allInvariants)
}

// Broken variants of the machine-level model. Each test reaches a state that
// violates one invariant.
module machine_broken_test {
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
    GRANT_OVER_LIMIT = true,
    IGNORE_INSTANCE_LIMIT = true,
    FREE_ON_CRASH = true,
    NEWEST_WAITER_FIRST = true,
    START_WHILE_DAMAGED = true,
    CLAIM_BELOW_RESERVE = true,
    IGNORE_SHARED_EXHAUSTION = true,
    CHAT_TAKES_PLACE = true,
    KIND_WITHOUT_PLACE = true,
  ).* from "../machine"

  /// ML-I1 breaks when a place is given at or above the machine limit.
  run grantOverLimitTest =
    init
      .then(requestPlace("a", "work", 1, true))
      .then(requestPlace("b", "planning", 2, true))
      .then(requestPlace("c", "review", 3, true))
      .expect(not(machineLimit))

  /// ML-I2 breaks when an instance holds more places than its own limit.
  run ignoreInstanceLimitTest =
    init
      .then(requestPlace("a", "work", 1, true))
      .then(requestPlace("a", "planning", 2, true))
      .then(requestPlace("a", "review", 3, true))
      .expect(not(instanceLimit))

  /// ML-I3 breaks when a service crash frees a live session's place.
  run freeOnCrashTest =
    init
      .then(requestPlace("a", "work", 1, true))
      .then(startSession("a", 1))
      .then(serviceCrash("a"))
      .expect(not(placeFollowsSession))

  /// ML-I4 breaks when a freed place goes to the newest waiter.
  run newestWaiterFirstTest =
    init
      .then(requestPlace("a", "work", 1, true))
      .then(startSession("a", 1))
      .then(requestPlace("a", "planning", 2, true))
      .then(startSession("a", 2))
      .then(advance)
      .then(waitForPlace("b", "review", 3, true))
      .then(advance)
      .then(waitForPlace("c", "selfHeal", 4, true))
      .then(endSession(1))
      .then(freePlace(1))
      .expect(not(oldestWaiterFirst))

  /// ML-I5 breaks when a session starts while the file is damaged.
  run startWhileDamagedTest =
    init
      .then(requestPlace("a", "work", 1, true))
      .then(damageFile)
      .then(startSession("a", 1))
      .expect(not(damagedFileBlocksStarts))

  /// ML-I6 breaks when a ticket is claimed below the reserve.
  run claimBelowReserveTest =
    init
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(ghRequest("a", "graphql"))
      .then(claimTicket("b", 2))
      .expect(not(reserveStopsClaims))

  /// ML-I7 breaks when another instance sends a request after exhaustion.
  run ignoreSharedExhaustionTest =
    init
      .then(rateLimited("a", "graphql"))
      .then(ghRequest("b", "graphql"))
      .expect(not(exhaustionIsShared))

  /// ML-I9 breaks when a chat session takes a place.
  run chatTakesPlaceTest =
    init
      .then(startChat("a"))
      .expect(not(chatNotCounted))

  /// ML-I10 breaks when a counted kind starts with no place.
  run kindWithoutPlaceTest =
    init
      .then(startWithoutPlace("a", "work", 1))
      .expect(not(everyKindCounts))
}

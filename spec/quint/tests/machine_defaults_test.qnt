// ML-S6: with no override, five per machine and per instance.
// The main module uses the plan bounds (machine limit 2). This module
// instantiates the default constants.
module machine_defaults_test {
  import machine(
    INSTANCES = Set("a", "b", "c"),
    TASKS = Set(1, 2, 3, 4),
    ACCOUNTS = Set("acct"),
    ACCOUNT = "acct",
    APIS = Set("graphql", "rest"),
    KINDS = Set("work", "planning", "review", "queueRepair", "selfHeal", "selfImprovement"),
    MACHINE_LIMIT = 5,
    INSTANCE_LIMIT = 5,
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

  /// ML-S6: with no override, five places per machine and per instance.
  run mlS6Test =
    init
      .expect(s.limit == 5)
      .then(requestPlace("a", "work", 1, true))
      .then(requestPlace("a", "planning", 2, true))
      .then(requestPlace("a", "review", 3, true))
      .then(requestPlace("a", "queueRepair", 4, true))
      .then(requestPlace("a", "selfHeal", 5, true))
      .expect(and {
        s.limit == 5,
        instancePlaces(s, "a") == 5,
        placeCount(s) == 5,
        not(canRequestPlace(s, "a", "selfImprovement", 6, true)),
        canRequestPlace(s, "b", "work", 7, true),
        machineLimit,
        instanceLimit,
        allInvariants,
      })
      .then(requestPlace("b", "work", 7, true))
      .expect(isWaiting(s, "b") and placeCount(s) == 5 and allInvariants)
}

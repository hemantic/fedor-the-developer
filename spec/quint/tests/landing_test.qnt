module landing_test {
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
  ).* from "../landing"

  run ready1 =
    init
      .then(claim(1))
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(enterLanding(1))

  run queued1 =
    ready1
      .then(requestLand("writer", 1))
      .then(admit(1))
      .then(buildBatch)
      .then(batchCiReport("green"))

  /// RL-S1, RL-I4: default settings, nothing lands without a command.
  run rlS1Test =
    ready1
      .expect(and {
        not(canAdmit(s, 1)),
        not(canRequestLand(s, "triage", 1)),
        s.settings.mode == "command",
        s.settings.method == "queue",
        not(s.settings.reviewEnabled),
        allInvariants,
      })
      .then(requestLand("writer", 1))
      .expect(canAdmit(s, 1) and allInvariants)

  /// RL-S2: fedor land, /land, and the label are one request; land goes
  /// after merge. A ticket or pull request names the same task.
  run rlS2Test =
    queued1
      .then(pushCandidate)
      .then(writeAnswer(true))
      .then(observeMerged(1))
      .expect(and {
        isDone(s, 1),
        not(reqOf(s, 1).inForce),
        requestSurvivesFixes,
        allInvariants,
      })

  /// RL-S3, RL-I2: a draft never lands, even with /land; a PR switched to
  /// draft in the queue does not land.
  run rlS3Test =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(requestLand("writer", 1))
      .then(enterLanding(1))
      .expect(prOf(s, 1).draft and not(canAdmit(s, 1)) and noDraftLands)
      .then(promote(1))
      .then(admit(1))
      .then(buildBatch)
      .then(batchCiReport("green"))
      .then(personToggleDraft(1))
      .expect(prOf(s, 1).draft and not(canPushCandidate(s)) and allInvariants)

  /// RL-S4, RL-I14: a draft runs CI and review and is promoted for the
  /// same head; approvals are still checked.
  run rlS4Test =
    init
      .then(changeRules(false, false, true, true))
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .expect(prOf(s, 1).draft and ciGreenFor(s, 2))
      .then(promote(1))
      .then(requestLand("writer", 1))
      .then(enterLanding(1))
      .expect(not(prOf(s, 1).draft) and not(canAdmit(s, 1)))
      .then(personApprove(1))
      .expect(canAdmit(s, 1) and requirementsChecked and allInvariants)

  /// RL-S5, RL-W3, RL-I15: a person merges during a batch; it is rebuilt,
  /// claiming goes on, all finish.
  run rlS5Test =
    init
      .then(claim(1))
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(enterLanding(1))
      .then(requestLand("writer", 1))
      .then(admit(1))
      .then(claim(2))
      .then(publishDraft(2, 3))
      .then(markFinished(2, 3))
      .then(ciReport(3, 1, "green"))
      .then(promote(2))
      .then(enterLanding(2))
      .then(requestLand("writer", 2))
      .then(admit(2))
      .then(buildBatch)
      .then(personMerge(1))
      .expect(and {
        not(s.claimingPaused),
        canClaim(s, 3),
        baseMoveDoesNotPauseClaiming,
        canRebuildBatch(s),
      })
      .then(rebuildBatch)
      .then(observeMerged(1))
      .expect(isDone(s, 1) and s.rebuilt)
      .then(ciReport(3, s.base, "green"))
      .then(revalidate(2))
      .then(buildBatch)
      .then(batchCiReport("green"))
      .then(pushCandidate)
      .then(writeAnswer(true))
      .then(observeMerged(2))
      .expect(isDone(s, 2) and rebuiltAfterPersonMerge and allInvariants)

  /// RL-S6, RL-I8: a commit after the checks does not land without them.
  run rlS6Test =
    ready1
      .then(requestLand("writer", 1))
      .then(admit(1))
      .then(personPush(1))
      .expect(and {
        prOf(s, 1).head != 2,
        reqOf(s, 1).inForce,
        not(canPushCandidate(s)),
        requestSurvivesFixes,
        allInvariants,
      })

  /// RL-S7, RL-I9: the base changes during PR landing is covered by the
  /// queue AS5 path; a lost answer to a merge does not send a second write
  /// or clean up.
  run rlS7Test =
    queued1
      .then(pushCandidate)
      .expect(mergeUnknown(s, 1) and not(canPushCandidate(s)) and not(canCleanup(s, 1)))
      .then(loseAnswer)
      .then(writeTakesEffect)
      .expect(mergeUnknown(s, 1) and prOf(s, 1).state == "merged" and noSecondMerge)
      .then(observeMerged(1))
      .expect(isDone(s, 1) and not(mergeUnknown(s, 1)) and allInvariants)

  /// RL-S8, RL-L1: a queue failure ends with a landing or a notice.
  run rlS8failTest =
    ready1
      .then(requestLand("writer", 1))
      .then(admit(1))
      .then(buildBatch)
      .then(batchCiReport("red"))
      .then(splitBatch)
      .then(memberCiReport(1, "red"))
      .then(baseCiReport("green"))
      .then(diagnoseBatch)
      .expect(and {
        s.returnedToOwner.contains(1) or s.operatorTold.contains(1),
        not(canPushCandidate(s)),
        allInvariants,
      })

  /// RL-S9, RL-I5, RL-L2: native queue required, also after setup: no
  /// merge or enqueue; a manual merge completes.
  run rlS9Test =
    ready1
      .then(requestLand("writer", 1))
      .then(changeRules(true, false, true, false))
      .expect(not(canAdmit(s, 1)) and nativeQueueRefused)
      .then(personMerge(1))
      .then(observeMerged(1))
      .expect(isDone(s, 1) and allInvariants)

  /// RL-S10, RL-I12, RL-I11: green base and red subsets; a failing
  /// combination of passing members is not blamed, and the red candidate
  /// is not pushed.
  run rlS10Test =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(enterLanding(1))
      .then(requestLand("writer", 1))
      .then(admit(1))
      .then(publishDraft(2, 3))
      .then(markFinished(2, 3))
      .then(ciReport(3, 1, "green"))
      .then(promote(2))
      .then(enterLanding(2))
      .then(requestLand("writer", 2))
      .then(admit(2))
      .then(buildBatch)
      .then(batchCiReport("red"))
      .expect(not(canPushCandidate(s)) and failingCandidateNotPushed)
      .then(splitBatch)
      .then(memberCiReport(1, "green"))
      .then(memberCiReport(2, "green"))
      .then(baseCiReport("green"))
      .then(diagnoseBatch)
      .expect(and {
        s.diagnosis == "interaction",
        not(s.returnedToOwner.contains(1)),
        not(s.returnedToOwner.contains(2)),
        not(s.baseCalledBroken),
        s.operatorTold.contains(1),
        interactionNotBlamed,
        allInvariants,
      })

  /// RL-S11, RL-I16: a new SDLC requirement at landing entry forces
  /// revalidation.
  run rlS11Test =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(promote(1))
      .then(changePolicy(true, true))
      .then(enterLanding(1))
      .expect(and {
        not(s.inLanding.contains(1)),
        reasonOf(s, 1) == "revalidate",
        not(canAdmit(s, 1)),
        allInvariants,
      })
      .then(reviewFinding(1, 2, "clear"))
      .then(revalidate(1))
      .then(enterLanding(1))
      .expect(s.inLanding.contains(1) and s.revalidated.get(1))

  /// RL-S12, RL-L1: no CI on merge-queue gives a notice and the queue
  /// goes on.
  run rlS12Test =
    ready1
      .then(requestLand("writer", 1))
      .then(admit(1))
      .then(buildBatch)
      .then(advance)
      .then(advance)
      .then(advance)
      .then(advance)
      .then(advance)
      .then(advance)
      .then(ciTimeout)
      .expect(and {
        s.operatorTold.contains(1),
        batchIdle(s),
        s.diagnosis == "timeout",
        allInvariants,
      })
      .then(claim(2))
      .expect(canClaim(s, 2) or s.claimed.contains(2))

  /// RL-S13, RL-I6, RL-I7: a review leaves no commits; a blocking finding
  /// prevents landing.
  run rlS13Test =
    init
      .then(changePolicy(true, true))
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .then(reviewFinding(1, 2, "blocking"))
      .expect(and {
        prOf(s, 1).head == 2,
        reviewerDoesNotWrite,
        not(canPromote(s, 1)),
      })
      .then(reviewFinding(1, 2, "clear"))
      .then(markFinished(1, 2))
      .then(promote(1))
      .then(enterLanding(1))
      .then(requestLand("writer", 1))
      .then(reviewFinding(1, 2, "blocking"))
      .expect(not(canAdmit(s, 1)) and blockingReviewBlocks and allInvariants)

  /// RL-S14: review off: no review, no wait for one.
  run rlS14Test =
    init
      .then(publishDraft(1, 2))
      .then(markFinished(1, 2))
      .then(ciReport(2, 1, "green"))
      .expect(not(canRunReview(s, 1, 2)) and canPromote(s, 1))
      .then(promote(1))
      .then(enterLanding(1))
      .then(requestLand("writer", 1))
      .expect(canAdmit(s, 1) and allInvariants)

  /// RL-S15, RL-I3, RL-L2: CI off is a separate instantiation; this run
  /// checks that a person merge still completes when the dispatcher has
  /// not landed.
  run rlS15personTest =
    ready1
      .then(requestLand("writer", 1))
      .then(personMerge(1))
      .then(observeMerged(1))
      .expect(isDone(s, 1) and allInvariants)

  /// RL-S16, RL-I14: a PR without a required approval does not land.
  run rlS16Test =
    ready1
      .then(changeRules(false, false, true, true))
      .then(requestLand("writer", 1))
      .expect(not(prOf(s, 1).approvalsMet) and not(canAdmit(s, 1)) and requirementsChecked)
      .then(personRequestChanges(1))
      .then(personApprove(1))
      .expect(canAdmit(s, 1) and allInvariants)

  /// RL-W1: a task lands through the queue after /land.
  run rlW1Test =
    queued1
      .then(pushCandidate)
      .then(writeAnswer(true))
      .then(observeMerged(1))
      .expect(landsByQueue and allInvariants)

  /// Withdrawal ends the request; a triage user cannot withdraw.
  run withdrawTest =
    ready1
      .then(requestLand("writer", 1))
      .expect(not(canWithdrawLand(s, "triage", 1)))
      .then(withdrawLand("writer", 1))
      .expect(not(reqOf(s, 1).inForce) and not(canAdmit(s, 1)) and requestSurvivesFixes)

  /// A new commit keeps the land request.
  run requestSurvivesCommitTest =
    ready1
      .then(requestLand("writer", 1))
      .then(personPush(1))
      .expect(reqOf(s, 1).inForce and requestSurvivesFixes)
}

// Scenarios of docs/plans/20261223-safety-and-work-retention.md, section Model.
module safety_test {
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
  ).* from "../safety"

  run started =
    init
      .then(checkAccess("writer"))
      .then(comment("writer", 1, Go))
      .then(applyCommand(1))
      .then(claimAttempt(1))

  /// SW-S1, SW-I1: /land, /approve, or text from a user without write access
  /// do nothing.
  run strangerCommandsDoNothingTest =
    started
      .then(checkAccess("stranger"))
      .then(comment("stranger", 1, Land))
      .expect(not(canApplyCommand(s, 1)))
      .then(comment("stranger", 1, Approve))
      .expect(not(canApplyCommand(s, 1)))
      .then(comment("stranger", 1, Remark))
      .expect(not(canPassRemark(s, 1)) and allInvariants)

  /// SW-S2: a writer's remark on the PR, also inline, continues the same attempt.
  run writerRemarkContinuesTest =
    started
      .then(comment("writer", 1, Remark))
      .then(passRemark(1))
      .expect(attemptOf(s, 1) == 1 and sessionLive(s, 1))
      .then(comment("writer", 1, Inline))
      .then(passRemark(1))
      .expect(attemptOf(s, 1) == 1 and allInvariants)

  /// SW-S3, SW-I1: go set by a triage user starts nothing.
  run triageGoStartsNothingTest =
    init
      .then(checkAccess("triage"))
      .then(setLabel("triage", 1, "go"))
      .expect(not(canApplyLabel(s, 1, "go")) and not(canClaimAttempt(s, 1)) and allInvariants)

  /// SW-S4: a writer who is not the installer or assignee starts a ticket.
  run writerStartsTicketTest =
    init
      .then(checkAccess("writer"))
      .then(setLabel("writer", 1, "go"))
      .then(applyLabel(1, "go"))
      .then(claimAttempt(1))
      .expect(attemptOf(s, 1) == 1 and allInvariants)

  /// SW-S5, SW-I2, SW-I3: a stranger's edit after go does not reach the
  /// agent and blocks nothing.
  run strangerEditIgnoredTest =
    started
      .then(editText("stranger", 1))
      .then(prompt(1))
      .expect(and {
        storedOf(s, 1, 1) == 1,
        textOf(s, 1).body == 2,
        not(s.blocked.get(1)),
        canClaimAttempt(s, 2) == false,
        allInvariants,
      })
      .then(editText("writer", 1))
      .then(prompt(1))
      .expect(storedOf(s, 1, 1) == 3 and allInvariants)

  /// SW-S6, SW-I11: reopening starts nothing until the start rule is met.
  run reopenNeedsStartTest =
    started
      .then(runEnds(1, Done))
      .then(closeIssue("writer", 1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .then(finishPush(1))
      .then(finishRemove(1))
      .then(finishKeepBranch(1))
      .then(reopen("writer", 1))
      .expect(not(canClaimAttempt(s, 1)))
      .then(checkAccess("writer"))
      .then(comment("writer", 1, Go))
      .then(applyCommand(1))
      .then(claimAttempt(1))
      .expect(attemptOf(s, 1) == 2 and allInvariants)

  /// SW-S7, SW-I13: closing during work leaves no running agent and all
  /// changes on GitHub.
  run closeSavesWorkTest =
    started
      .then(agentCommit(1))
      .then(closeIssue("writer", 1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .then(finishPush(1))
      .then(finishRemove(1))
      .then(finishKeepBranch(1))
      .expect(and {
        not(sessionLive(s, 1)),
        onGitHub(s, 1),
        allInvariants,
      })

  /// SW-S8, SW-I5: with GitHub unreachable, closing does not remove the worktree.
  run closeWhileUnreachableKeepsWorktreeTest =
    started
      .then(agentCommit(1))
      .then(githubDown)
      .then(closeIssue("writer", 1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .expect(and {
        not(canFinishPush(s, 1)),
        not(canFinishRemove(s, 1)),
        present(wtOf(s, 1, 1)),
        allInvariants,
      })

  /// SW-S9, SW-W1, SW-I6: a squash-merged task is cleaned up; a commit
  /// after the merge is kept.
  run squashCleanupTest =
    started
      .then(agentCommit(1))
      .then(runEnds(1, Done))
      .then(publishUnfinished(1))
      .then(markReady(1))
      .then(squashMerge(1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .then(finishPush(1))
      .then(finishRemove(1))
      .then(finishDelete(1))
      .expect(squashMergeCleansUp and allInvariants)

  run commitAfterMergeKeptTest =
    started
      .then(agentCommit(1))
      .then(runEnds(1, Done))
      .then(publishUnfinished(1))
      .then(markReady(1))
      .then(squashMerge(1))
      .then(commitAfterMerge(1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .then(finishPush(1))
      .then(finishRemove(1))
      .expect(not(canFinishDelete(s, 1)) and allInvariants)

  /// SW-S10, SW-W2, SW-I10: a reopened issue with a merged PR gets a new
  /// branch and a second PR.
  run secondAttemptLandsTest =
    started
      .then(agentCommit(1))
      .then(runEnds(1, Done))
      .then(publishUnfinished(1))
      .then(markReady(1))
      .then(mergePr(1))
      .then(completeAttempt(1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .then(finishPush(1))
      .then(finishRemove(1))
      .then(finishDelete(1))
      .then(closeIssue("writer", 1))
      .then(reopen("writer", 1))
      .then(checkAccess("writer"))
      .then(comment("writer", 1, Go))
      .then(applyCommand(1))
      .then(claimAttempt(1))
      .expect(not(canCompleteAttempt(s, 1)) and attemptOf(s, 1) == 2)
      .then(agentCommit(1))
      .then(runEnds(1, Done))
      .then(publishUnfinished(1))
      .then(markReady(1))
      .then(mergePr(1))
      .expect(secondAttemptLands and allInvariants)

  /// SW-S11, SW-I12: a run stopped halfway makes a draft; a repeat updates
  /// it; no diff opens nothing.
  run unfinishedDraftTest =
    started
      .expect(not(canPublishUnfinished(s, 1)))
      .then(agentCommit(1))
      .then(runEnds(1, Other))
      .then(publishUnfinished(1))
      .expect(prDraft(prOf(s, 1, 1)) and s.openPrs.get(1).get(1) == 1)
      .then(publishUnfinished(1))
      .expect(s.openPrs.get(1).get(1) == 1 and allInvariants)

  /// SW-S12, SW-I8: a failed run cannot move a ready PR's head before it is draft.
  run readyHeadStaysTest =
    started
      .then(agentCommit(1))
      .then(runEnds(1, Done))
      .then(publishUnfinished(1))
      .then(markReady(1))
      .then(convertFails)
      .then(restartSession(1))
      .then(agentCommit(1))
      .then(runEnds(1, Other))
      .then(publishUnfinished(1))
      .expect(and {
        not(prDraft(prOf(s, 1, 1))) or prHead(prOf(s, 1, 1)) == finishedOf(s, 1, 1),
        prHead(prOf(s, 1, 1)) == 1,
        savedOf(s, 1, 1).size() > 0,
        allInvariants,
      })

  /// SW-I7: unknown git status is treated as dirty.
  run unknownStatusIsDirtyTest =
    started
      .then(gitStatusFails(1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .expect(s.produced.size() > 0 and allInvariants)

  /// SW-I9: a missing or invalid outcome never sets finished.
  run noOutcomeIsNotReadyTest =
    started
      .then(agentCommit(1))
      .then(runEnds(1, NoOutcome))
      .expect(finishedOf(s, 1, 1) == 0)
      .then(restartSession(1))
      .then(runEnds(1, Invalid))
      .expect(finishedOf(s, 1, 1) == 0 and allInvariants)

  /// SW-I4: produced shas stay in the worktree until they reach GitHub.
  run noWorkLostTest =
    started
      .then(agentCommit(1))
      .expect(inWorktree(s, 1) and allInvariants)
      .then(damageWorktree(1))
      .expect(aside(wtOf(s, 1, 1)) and allInvariants)
}

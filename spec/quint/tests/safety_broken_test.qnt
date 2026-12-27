// Broken variants of the safety model. Each test reaches a state that
// violates an invariant, which shows the invariant is not vacuous.
module safety_broken_test {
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
    STRANGER_DIRECTS = true,
    PROMPT_LIVE_TEXT = true,
    STRANGER_EDIT_BLOCKS = true,
    DROP_UNPUSHED = true,
    REMOVE_LIVE_WORKTREE = true,
    DELETE_UNMERGED = true,
    UNKNOWN_AS_CLEAN = true,
    READY_UNFINISHED = true,
    OUTCOME_MARKS_READY = true,
    EARLIER_PR_COMPLETES = true,
    REOPEN_WITHOUT_START = true,
    SECOND_PR = true,
    SESSION_AFTER_CLOSE = true,
  ).* from "../safety"

  run started =
    init
      .then(checkAccess("writer"))
      .then(comment("writer", 1, Go))
      .then(applyCommand(1))
      .then(claimAttempt(1))

  /// SW-I1 breaks when a stranger's command has effect.
  run strangerDirectsTest =
    started
      .then(checkAccess("stranger"))
      .then(comment("stranger", 1, Land))
      .then(applyCommand(1))
      .expect(not(onlyWritersDirect))

  /// SW-I2 breaks when a prompt carries live issue text.
  run promptLiveTextTest =
    started
      .then(editText("stranger", 1))
      .then(prompt(1))
      .expect(not(agentSeesApprovedText))

  /// SW-I3 breaks when a stranger edit blocks the task.
  run strangerEditBlocksTest =
    started
      .then(editText("stranger", 1))
      .expect(not(strangerEditDoesNotBlock))

  /// SW-I4 breaks when unpushed work is dropped with the worktree.
  run dropUnpushedTest =
    started
      .then(agentCommit(1))
      .then(finishRemove(1))
      .expect(not(noWorkLost))

  /// SW-I5 breaks when the worktree is removed while the session is live.
  run removeLiveWorktreeTest =
    started
      .then(agentCommit(1))
      .then(finishRemove(1))
      .expect(not(worktreeOutlivesSession))

  /// SW-I6 breaks when an unmerged branch is deleted.
  run deleteUnmergedTest =
    started
      .then(agentCommit(1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .then(finishPush(1))
      .then(finishRemove(1))
      .then(finishDelete(1))
      .expect(not(branchDeletedOnlyWhenMerged))

  /// SW-I7 breaks when unknown git status is treated as clean.
  run unknownAsCleanTest =
    started
      .then(gitStatusFails(1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .expect(not(unknownStatusIsDirty))

  /// SW-I8 breaks when a ready PR head moves to unfinished work.
  run readyUnfinishedTest =
    started
      .then(agentCommit(1))
      .then(runEnds(1, Done))
      .then(publishUnfinished(1))
      .then(markReady(1))
      .then(restartSession(1))
      .then(agentCommit(1))
      .then(runEnds(1, Other))
      .then(publishUnfinished(1))
      .expect(not(unfinishedIsDraft))

  /// SW-I9 breaks when a missing outcome marks work finished.
  run outcomeMarksReadyTest =
    started
      .then(agentCommit(1))
      .then(runEnds(1, NoOutcome))
      .expect(not(noOutcomeIsNotReady))

  /// SW-I10 breaks when an earlier merged PR completes the current attempt.
  run earlierPrCompletesTest =
    started
      .then(agentCommit(1))
      .then(runEnds(1, Done))
      .then(publishUnfinished(1))
      .then(markReady(1))
      .then(mergePr(1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .then(finishPush(1))
      .then(finishRemove(1))
      .then(finishDelete(1))
      .then(closeIssue("writer", 1))
      .then(reopen("writer", 1))
      .then(claimAttempt(1))
      .then(completeAttempt(1))
      .expect(not(currentAttemptOnly))

  /// SW-I11 breaks when a reopened issue is claimed without a new start.
  run reopenWithoutStartTest =
    started
      .then(runEnds(1, Done))
      .then(closeIssue("writer", 1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .then(finishPush(1))
      .then(finishRemove(1))
      .then(finishKeepBranch(1))
      .then(reopen("writer", 1))
      .then(claimAttempt(1))
      .expect(not(reopenNeedsStart))

  /// SW-I12 breaks when a repeat publish opens a second PR.
  run secondPrTest =
    started
      .then(agentCommit(1))
      .then(runEnds(1, Other))
      .then(publishUnfinished(1))
      .then(publishUnfinished(1))
      .expect(not(onePrPerAttempt))

  /// SW-I13 breaks when a session starts after close and finish.
  run sessionAfterCloseTest =
    started
      .then(closeIssue("writer", 1))
      .then(finishStop(1))
      .then(finishCommit(1))
      .then(finishPush(1))
      .then(finishRemove(1))
      .then(finishKeepBranch(1))
      .then(restartSession(1))
      .expect(not(closedIssueStopsSession))
}

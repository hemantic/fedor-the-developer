---
title: Work is kept, and a reopened issue starts a new attempt
summary: Save unmerged work to a branch on GitHub before removing a worktree, delete a branch only when its work is in the base branch, never publish unfinished work as a pull request, and give a reopened issue a new branch and worktree.
status: superseded
kind: product
updated: 2026-12-23
superseded_by: 20261223-draft-publication-and-work-retention.md
---

# Work is kept, and a reopened issue starts a new attempt

## Context

Closing an issue deletes its worktree and branches even when the work was not merged,
and leaves the agent running. A reopened issue with an old merged pull request is
cleaned up at once. Work from a failed run can be published as if it were finished.
The operator settled these cases on 2026-12-23.

## Decision

1. **Closed issue, unmerged work.** The dispatcher stops the agent, commits what is
   uncommitted, pushes the branch to GitHub, and only then removes the worktree. It
   deletes a branch only when the branch's work is already in the base branch.
2. **Reopened issue.** This is a new attempt, with a new branch from the current base
   branch and a new worktree. The agent gets the earlier pull request as context.
3. **Failed run.** Unfinished work is saved to the branch and the run is repeated. When
   the attempts are used up, the operator is called. No pull request is opened for
   unfinished work.

## Alternatives

- Deleting everything when an issue is closed, as today. Work can be lost.
- Continuing a reopened issue on its old branch.

## Consequences

- If the push fails, the worktree stays.
- Saved branches remain on GitHub until a person deletes them.
- `finishSlot`, `cleanupOrphans`, `removeWorktreeAndBranch`, `resolvePullRequestState`,
  and `decideFromOutcome` in `packages/dispatch/lib/` do not follow this yet.

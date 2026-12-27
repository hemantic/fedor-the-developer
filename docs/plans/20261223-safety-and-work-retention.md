---
title: Safety and work retention
summary: Only people with write access can direct an agent, and no action of the dispatcher loses work or passes unfinished work off as finished.
status: done
updated: 2026-12-27
part_of: 20261222-dispatcher-target-architecture.md
requires: []
decisions:
  - 20261223-commands-need-repository-access.md
  - 20261223-agents-may-write-to-github.md
  - 20261223-starting-work-and-stored-text.md
  - 20261223-write-access-for-start-and-transfer.md
  - 20261223-draft-publication-and-work-retention.md
  - 20261223-instance-identity-and-limits.md
  - 20261223-tools-and-deployment-belong-to-the-repository.md
---

# Safety and work retention

## Goal

A GitHub user with repository write access can start and direct work. Closing,
reopening, or a failure does not destroy work, and work that is not ready to ship
is published as a draft pull request, never as ready.

## Current state

Checked on 2026-12-25 in this checkout. The dispatcher loop applies the
access check to comments and command labels, stores approved text for
sessions, publishes unfinished diffs as drafts, and finishes worktrees
through `retain.Finish`. Landing remains stage 9. This repository has no
deploy train. No dispatcher instance is configured under `~/.fedor/`.

The notes below are the comparison from 2026-12-22 and 2026-12-23, before
the previous implementation was removed. Items marked (run) were confirmed
by calling the functions.

Who can direct an agent:

- `isOperatorComment` accepts any author who is not a bot (run).
- tick checks only whether the labels `go`, `land`, and `approved` are present,
  not who set them.
- Prompts use the current title and text of the issue, so an edit made after `go`
  reaches the agent.
- Agents post with the operator's account. Only the marker tells their comments apart.

Losing work:

- `finishSlot` removes the worktree with `--force` and deletes the local
  and remote branch, with no check for unmerged work and without stopping the agent.
- `cleanupOrphans` does the same for worktrees of closed issues that have no slot.
- `repairHollowSlotWorktree` deletes a damaged worktree with its files.
- `worktreeHasUncommittedChanges` answers "no" when `git status` fails.
- The deploy train runs `git reset --hard` in the
  operator's checkout.

Reopened issues:

- `resolvePullRequestState` treats any merged pull request linked to the issue as the
  result of the current work, so the slot goes to cleanup even with a new pull request
  open (run).
- `remoteIssueBranch` picks any remote branch that starts with the issue
  number, so a kept branch would be used again.
- When an unmerged issue is closed, `1. claimed` stays on it. After reopening, the
  dispatcher adopts it without a new `go`.

Unfinished work:

- With no `outcome.json`, `decideFromOutcome` publishes whatever is in the worktree
  (run). `decide` has a second path that does the same when there is no pull request.

## Scope

Included: the points above, for comments, labels, issue text, cleanup, reopening,
failed runs, and draft publication.

Left out: the permissions of agent sessions (stages 0 and 8), landing (stage 9),
waiting states without a limit (stage 2), and who owns a claim (stage 3).

## Design

### Who can direct an agent

One function answers whether a GitHub user has write access. It asks GitHub and keeps
the answer for a time set in the instance settings. Within that time, a command from
a user whose access was just removed can still have effect; this is accepted. When
GitHub does not answer, the command waits for the next tick.

- **Start and instructions.** Any user with write access may use the configured
  start command or label, or direct the task, including after a transfer. They do
  not have to be the operator, assignee, or original requester. Start still needs
  to meet the repository's other eligibility rules.
- **Comments.** Commands and free text from people without write access are ignored.
  Free text from a person with write access on the issue, on the pull request, or
  as an inline review comment is passed to the agent of the current attempt. The
  agent continues that attempt and updates the same pull request. `/retry` is not
  used for remarks. A comment from a person without write access reaches the agent
  only after a person with write access restates it.
- **Labels.** For `go`, `land`, and `approved`, the dispatcher finds who set the label
  last. Without write access the label does nothing, and the dispatcher says so once in
  a comment.
- **Agent comments.** Every prompt that lets an agent write to GitHub requires the
  marker and forbids commands. This lowers the risk but does not remove it, as the
  decision accepts.

### Approved text

When an issue is claimed, the dispatcher stores its title and text as they were when
the issue was marked ready. All prompts use the stored text, and it needs no further
confirmation.

An edit by a person with write access updates the stored text, and the agent is told
what changed. Any other edit is not used. The dispatcher says so once in a comment, and
a person with write access can pass the change on by commenting or editing.

### Finishing and saving

One function removes worktrees, and every path uses it:

1. Stop the agent and wait until it has ended.
2. If there are uncommitted changes, commit them with a subject that marks them as
   unfinished. If `git` cannot tell, treat the worktree as changed.
3. Push the branch, unless its work is already in the base branch or on GitHub. When
   somebody else added commits to the branch, push only the rest, to a separate saved
   branch.
4. Remove the worktree, and the phase labels from the issue.
5. Delete the branch only when its last commit is in the base branch or is the head
   of a merged pull request. The second case covers squash merges.

If saving the work to GitHub fails, the worktree stays and the operator is told.
An open pull request of a closed issue stays open. If closing the issue saves
unfinished changes, apply the draft publication rule before updating the pull
request. Link the draft or saved branch in the issue.

A damaged worktree is moved aside instead of deleted, and the operator is told where.

### Attempts

A reopened issue starts by the same rule as a new one: the repository's start label, or
a command when the repository uses no labels. Labels left from the earlier attempt start
nothing.

Each claim of an issue after an earlier one ended is a new attempt with its own number,
branch, and worktree, for example `12-fix-login-2`. The dispatcher looks only at pull
requests of the current attempt. Earlier pull requests and saved branches are listed in
the first prompt.

A branch pushed for the issue before the first claim is still used. The dispatcher does
not copy files from the operator's checkout
([Work starts from an issue](../decisions/20261224-work-starts-from-an-issue.md)).

### Draft publication and failed runs

When there is a publishable diff but the work is not ready to ship, save it and
open or update the draft pull request for the current attempt. This includes
partial work when a run fails, needs input, or stops on issue closure. A missing
or invalid `outcome.json` is never evidence of readiness. A run with no
publishable diff creates no new pull request.

If a pull request already exists, confirm that it is draft before moving its head
to unfinished changes. If GitHub cannot confirm or set draft status, leave that
head alone, preserve the changes on a separate saved branch (or keep the
worktree if the push fails), and report what is missing. On retry, find the
current attempt's pull request before creating anything; do not make a duplicate.

A failed run still follows the existing retry limit. When exhausted, call the
operator with a link to the draft or saved branch. Promotion and the new
landing flow belong to [stage 9](20261223-review-and-landing.md). Until then,
the existing completed-work path can mark the attempt's PR ready after an
explicit successful outcome and its publication checks. No existing landing
path may act on a draft.

### Deploy train

It is removed, together with the rollback that Grafana alerts can start, because
[deployment belongs to the repository](../decisions/20261223-tools-and-deployment-belong-to-the-repository.md).

## Model

Quint module: `spec/quint/safety.qnt`. Prefix: `SW`. Bounds: two tasks,
two attempts each, one writer, one triage user, one user without access.

### State

| Variable            | Meaning                                                                      | Owner             |
| ------------------- | ---------------------------------------------------------------------------- | ----------------- |
| `access[u]`         | Current access of each user; can change at any time                          | GitHub            |
| `accessCache[u]`    | The last answer and its time; valid for `accessTtl`, the instance setting    | Instance volatile |
| `labelSetter[t][l]` | Who set `go`, `land`, or `approved` last                                     | GitHub            |
| `comments[t]`       | Comments and inline review comments: author, kind (command or free text), id | GitHub            |
| `issueText[t]`      | Current title and text, with the author of each edit                         | GitHub            |
| `storedText[t][a]`  | The approved text of attempt `a`                                             | Instance durable  |
| `attempt[t]`        | Current attempt number; each has its own branch, worktree, and PR            | Instance durable  |
| `worktree[t][a]`    | `absent`, `present(dirty, localShas)`, or `asideDamaged`                     | Machine           |
| `remote`            | Branches and their reachable shas                                            | GitHub            |
| `pr[t][a]`          | Head, draft, state                                                           | GitHub            |
| `finished[t][a]`    | Sha marked finished by an explicit success, or none                          | Instance durable  |
| `session[t]`        | Live or ended                                                                | Session           |
| `produced`          | History: every sha any session created                                       | Model only        |
| `prompts`           | History: every prompt with the text it carried                               | Model only        |

### Actions

- `comment(u, t, c)`, `setLabel(u, t, l)`, `editText(u, t)`: people (FM6).
- `checkAccess(u)`: asks GitHub, or uses the cache within `accessTtl`. With
  GitHub unreachable it gives no answer and the command waits.
- `applyCommand(t, c)`, `applyLabel(t, l)`, `passRemark(t, c)`: only when
  the author or setter has write access by `checkAccess`.
- `claimAttempt(t)`: a new attempt with its own branch and worktree, and
  the issue text as it was at the start signal.
- `agentCommit(t)`: adds a sha to the worktree.
- `runEnds(t, outcome)`: outcome is `done`, other, none, or invalid.
- `publishUnfinished(t)`: if a PR exists, confirm or set draft first; if
  that fails, push to a separate saved branch, or keep the worktree.
- `closeIssue(u, t)`, `reopen(u, t)`: people.
- `finish(t)`: the one function, as five separate steps: stop and wait for
  the session; commit uncommitted changes, treating an unknown git status as
  dirty; push unless already in the base or on GitHub, to a separate saved
  branch when others added commits; remove the worktree and phase
  labels; delete the branch only when merged.
- `damageWorktree(t)`, `moveAside(t)`: the environment and the repair.

### Environment

FM1, FM2, FM4, FM5, FM6, AS6.

### Invariants

- **SW-I1 `onlyWritersDirect`.** Every command, label, or remark that has
  an effect came from a user whose write access was confirmed within
  `accessTtl`.
- **SW-I2 `agentSeesApprovedText`.** Every prompt carries `storedText` of
  its attempt, and `storedText` changes only by an edit of a writer.
- **SW-I3 `strangerEditDoesNotBlock`.** An edit by a user without write
  access changes no prompt and stops no task.
- **SW-I4 `noWorkLost`.** Every sha in `produced` is reachable from a
  branch on GitHub, or is in a worktree that is present or moved aside.
- **SW-I5 `worktreeOutlivesSession`.** A worktree is removed only after its
  session ended and its shas reached GitHub or the base.
- **SW-I6 `branchDeletedOnlyWhenMerged`.** A branch is deleted only when its
  head is in the base or is the head of a merged PR.
- **SW-I7 `unknownStatusIsDirty`.** When git status fails, the worktree is
  treated as changed.
- **SW-I8 `unfinishedIsDraft`.** A PR whose head is not `finished` is draft.
  A ready PR's head is never moved to an unfinished sha.
- **SW-I9 `noOutcomeIsNotReady`.** A missing or invalid outcome never sets
  `finished`.
- **SW-I10 `currentAttemptOnly`.** A merged PR of an earlier attempt never
  completes the current one.
- **SW-I11 `reopenNeedsStart`.** A reopened issue is claimed only after a
  start signal from a writer given after the reopening.
- **SW-I12 `onePrPerAttempt`.** At most one open PR per attempt.
- **SW-I13 `closedIssueStopsSession`.** After an issue is closed and
  `finish` completed, no session of it is live.

### Liveness

- **SW-L1 `closedWorkReachesGitHub`** (F1, F2, F3). The work of a closed
  issue eventually is on GitHub, and its session has ended, unless the issue
  is opened again before that. The files of a damaged worktree are kept aside
  instead, and the operator is told where.

### Witnesses

- **SW-W1 `squashMergeCleansUp`.** A squash-merged task leaves no branch
  and no worktree.
- **SW-W2 `secondAttemptLands`.** A reopened issue gets a second PR that
  merges.

### Scenarios

| ID     | Acceptance item                                                                 | Checked by    |
| ------ | ------------------------------------------------------------------------------- | ------------- |
| SW-S1  | `/land`, `/approve`, or text from a user without write access do nothing        | SW-I1         |
| SW-S2  | A writer's remark on the PR, also inline, continues the same attempt            | Test          |
| SW-S3  | `go` set by a triage user starts nothing                                        | SW-I1         |
| SW-S4  | A writer who is not the installer or assignee starts a ticket                   | Test          |
| SW-S5  | A stranger's edit after `go` does not reach the agent and blocks nothing        | SW-I2, SW-I3  |
| SW-S6  | Reopening starts nothing until the start rule is met                            | SW-I11        |
| SW-S7  | Closing during work leaves no running agent and all changes on GitHub           | SW-I13, SW-L1 |
| SW-S8  | With GitHub unreachable, closing does not remove the worktree                   | SW-I5         |
| SW-S9  | A squash-merged task is cleaned up; a commit after the merge is kept            | SW-W1, SW-I6  |
| SW-S10 | A reopened issue with a merged PR gets a new branch and a second PR             | SW-W2, SW-I10 |
| SW-S11 | A run stopped halfway makes a draft; a repeat updates it; no diff opens nothing | Test; SW-I12  |
| SW-S12 | A failed run cannot move a ready PR's head before it is draft                   | SW-I8         |

### Not modeled

What the GitHub requests for access and edit history return (the plan's
first step), the marker in agent comments, and the removal of the deploy
train.

## Steps

- [x] Try the GitHub requests for access, label authors, and the edit history of an
      issue, and record the real answers.
- [x] Add the access check, and apply it to comments.
- [x] Apply it to command labels.
- [x] Store the approved text, use it in all prompts, and handle later edits.
- [x] Require the marker and forbid commands in every prompt that allows comments, and
      in `skills/issue-worker` and `defaults/prompts/base-agents.md`.
- [x] Add the one function that saves and removes a worktree, and use it in
      `finishSlot`, `cleanupOrphans`, and the repair of damaged worktrees.
- [x] Add attempts, and limit pull requests to the current one.
- [x] Publish unfinished diffs as drafts, including existing PRs and failed runs.
      Keep their heads unchanged if conversion fails, and make all existing
      landing paths reject drafts.
- [x] Check that no connected repository uses the deploy train, then remove it with its
      settings and the rollback from Grafana alerts. This repository has no
      deploy train. No instance is configured under `~/.fedor/`.
- [x] Update `docs/architecture.md` and `skills/dispatch-loop`.

## Acceptance

- [x] A comment with `/land`, `/approve`, or free text from a person without write
      access has no effect.
- [x] A remark from a person with write access on the pull request, including an
      inline review comment, continues the same attempt and updates the same pull
      request. `/retry` is not required for that.
- [x] `go` set by a person with triage access does not start work.
- [x] A writer who is neither the installer nor the assignee can start an
      otherwise eligible ticket.
- [x] A stranger's edit after `go` does not reach the agent, and work does not wait
      because of it.
- [x] Reopening an issue starts nothing until the start rule is met.
- [x] Closing an issue while its agent works leaves no running agent, and all of its
      changes are in a branch on GitHub.
- [x] With GitHub unreachable, closing an issue does not remove the worktree.
- [x] A squash-merged task leaves no branch or worktree. A commit added after the merge
      is kept.
- [x] A reopened issue with a merged pull request gets a new branch and worktree, and
      ends with a second pull request.
- [x] A run stopped halfway with changes creates a draft; a repeat updates that
      draft, and a run with no publishable diff opens nothing.
- [x] A failed run cannot replace the head of a ready pull request with
      unfinished changes before the PR is draft. If conversion fails,
      the ready head is untouched and the unfinished changes are preserved.
- [x] Nothing in the dispatcher deploys, or resets the operator's checkout.

## Progress

- 2026-12-23: Draft written after the operator settled the five cases.
- 2026-12-23: The operator answered W1 and W2: reopened issues follow the start rule of
  new ones, and the stored text is itself the confirmation. No open questions remain.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: The operator moved deployment to CI. The deploy train is removed instead of
  getting its own worktree. The plan stays approved.
- 2026-12-23: Recorded write access as sufficient to start and direct work, and
  replaced the ban on unfinished pull requests with draft publication.
- 2026-12-23: User documentation says remarks on finished work are a GitHub
  comment from a person with write access, preferably on the pull request, and
  that the same attempt continues. This plan now states that path.
- 2026-12-24: The operator dropped `ensure-triple` and `--carry`. A branch
  prepared before the first claim is one pushed for the issue. The plan
  stays approved.
- 2026-12-24: Added the Model section for the Quint model. Goal and scope
  are unchanged. The operator accepted that an answer about write access
  is reused for a time set in the instance settings, and SW-I1 is stated
  with that bound. The plan stays approved.
- 2026-12-25: Work started. GitHub answers recorded below. Access,
  stored-text, attempt, draft, and worktree-retention rules have types and
  unit tests. `internal/retain.Finish` is the one save-and-remove
  function. The dispatcher loop does not exist yet, so comments, labels,
  prompts, cleanup paths, and landing are not wired. Marker rules are in
  the skills and base prompts. The previous deploy train is gone with the
  JavaScript implementation; leftover template deploy settings were
  removed. Connected consumer repositories were not inspected, because no
  instance is running. Architecture and dispatch-loop describe the
  retention rules.
  Acceptance items stay open until the loop applies them.
- 2026-12-25: Combined verification. Kernel rules remain unwired. The
  plan stays in progress.
- 2026-12-25: The loop now applies the access check, stored text, attempt
  branches, draft publication, and `retain.Finish` on close, orphans, and
  damaged worktrees. A draft never enters a landing path. The deploy-train
  inspection of connected repositories is still open, because no installed
  instance is running. Acceptance that needs a live GitHub repository stays
  open. The plan stays in progress.
- 2026-12-25: Combined verification. Drafts still never land. The
  dispatcher still does not deploy. Live GitHub acceptance stays open.
  The plan stays in progress.
- 2026-12-25: Live GitHub answers on `hemantic/fedor-the-developer`:
  `hemantic` is admin with push; `octocat` is read with no triage or
  push. Issue 7 labeled event actor is `hemantic`. GraphQL
  `userContentEdits` returned editor `hemantic`. The repository has only
  GitHub default labels, not the nine dispatcher labels. `gh` is
  authenticated as one account, so a stranger comment, a live close or
  reopen through a running loop, and live draft publication were not
  tried. This repository has no deploy train. `~/.fedor/` has leftover
  worktrees and no `instance.json`. The plan stays in progress.

  GitHub trial on `hemantic/fedor-the-developer`:
  - `GET /repos/{owner}/{repo}/collaborators/{user}/permission` for
    `hemantic` returned `permission: admin`, `role_name: admin`, and
    `user.permissions.push: true`.
  - The same request for `octocat` on this public repository returned
    `permission: read`, `push: false`, `triage: false`. Write access is
    not inferred from read.
  - A missing user returned HTTP 404 `is not a user`.
  - Issue 7 events and timeline both returned
    `{event: labeled, actor: hemantic, label: enhancement}`.
  - REST issue events did not include body edits. GraphQL
    `userContentEdits` returned `editor.login`, `editedAt`, and the body
    at that edit.
- 2026-12-25: Combined verification of the third wave. Drafts still never
  land. Live GitHub acceptance that needs a second account or a running
  instance stays open. The plan stays in progress.
- 2026-12-25: Live GitHub on `hemantic/fedor-the-developer`: `hemantic`
  is admin with push. The repository still has only GitHub default
  labels. `gh` is authenticated as one account. `~/.fedor/` has leftover
  worktrees and no `instance.json`. A stranger comment, a live close or
  reopen through a running loop, and live draft publication were not
  tried. The plan stays in progress.
- 2026-12-25: The loop that applied these rules was rewritten, because end
  to end it did not publish, resume, or clean up. The acceptance cases now
  have scenario tests over the built program or the loop.
  Checked with fake GitHub and harness programs only. No instance was
  connected to a live repository, and no real harness session was started.
  A stranger's comment needs a second account. Acceptance items stay open
  until a live trial. The plan stays in progress.
- 2026-12-25: In the live trial on `hemantic/fedor-live-trial`, a pull request
  remark from a writer continued the same attempt without `/retry`, and a
  squash merge left no branch or worktree. Comments by a stranger, an issue
  closed during work, and a reopened issue were not tried live.
- 2026-12-25: Second live trial on `hemantic/fedor-live-trial` with Cursor
  CLI. An issue closed while its agent waited in a command kept its
  unfinished file in a branch on GitHub, and the worktree was removed. A
  defect was found: the command that the agent had started kept running,
  because the harness runs commands in process groups of their own. Stopping
  now ends the whole process tree, and a second close during work left no
  process. A reopened issue did not start without `go`. After `go` it got a
  new attempt with its own branch, also when its first pull request had been
  merged, and ended with a second pull request. A stranger's comment, a
  stranger's edit, and an unreachable GitHub were not tried live.
- 2026-12-25: Closed at the operator's request, with exceptions. Every
  acceptance criterion was checked by a test. A defect found while checking:
  a `go` label set by a person without write access also kept a writer's
  `/go` from starting the task. It is fixed. These criteria were shown only
  with stand-ins for GitHub, and not on a live repository:
  - comments, `/land`, `/approve`, an edit, and a `go` label from a person
    without write access, and a start by a writer other than the installer.
    They need a second GitHub account;
  - an issue closed while GitHub is unreachable;
  - a commit added after a squash merge;
  - an unfinished draft, its update by a repeat, and a refused conversion of
    a ready pull request to a draft.
- 2026-12-27: A review of the code found places that did not follow this plan,
  and they are repaired. The stored text is the one at the start signal and not
  at the claim, and a changed title is judged by who changed the title. A closed
  task ends when a person added commits to its branch: those commits stay, and
  the rest goes to a saved branch. A git that works nowhere on the machine
  damages no worktree, and a question that GitHub did not take is sent again.
  Checked by tests with stand-ins.

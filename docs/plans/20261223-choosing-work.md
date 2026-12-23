---
title: Choosing work
summary: The dispatcher takes only tickets that are free to take, can finish a person's pull request on request, and lands Dependabot through the queue.
status: approved
updated: 2026-12-23
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
  - 20261223-safety-and-work-retention.md
  - 20261223-no-dead-ends.md
  - 20261223-owned-claims.md
  - 20261223-review-and-landing.md
decisions:
  - 20261223-which-work-is-taken.md
  - 20261223-commands-need-repository-access.md
  - 20261223-write-access-for-start-and-transfer.md
  - 20261223-draft-publication-and-work-retention.md
  - 20261223-minimal-first-start-without-labels-or-ci.md
---

# Choosing work

## Goal

The dispatcher does not take a ticket that a person is working on or that cannot be
started yet. People can hand it a pull request that has no issue.

## Current state

From the code read on 2026-12-23. Nothing was run.

- `claimGoIssues` in `packages/dispatch/lib/tick.js` takes tickets with `go`, oldest
  first. It reads neither assignees nor dependencies.
- The query in `graphql.js` reads only the 50 oldest tickets with `go` (`GO_PAGE`). Once
  some tickets are skipped, 50 of them could hide all the others.
- A dependency is noticed only from the agent's words after the work has started
  (`detectSeriesDependency` in `park-reason.js`).
- A slot always belongs to an issue. There is no way to hand over a pull request.
- `shipDependabot` in `packages/intake/lib/dependabot.js` merges with `gh pr merge`, past
  the queue and without a command from a person.

## Scope

Included: the choice of tickets, the initial minimal-setup backlog pass,
`/take`, and Dependabot.

Left out by the decision: priorities, commands to pause and cancel, stacked pull
requests, other base branches, and forks. GitHub-reported blockers in another
repository are checked here; this does not add a separate cross-repository scheduler.

## Design

### Which tickets are free

A ticket is taken when all of this is true:

1. It meets the repository's start rule. Any user with write access can
   give the start signal; they need not be the ticket's assignee. The
   assignment check below still applies to the ticket itself.
2. It has no assignee, or the account logged in to `gh` is among its assignees.
3. GitHub shows no open issue that blocks it.
4. It fits the instance ([Owned claims](20261223-owned-claims.md)), when there are
   several.

The order is by creation date. The dispatcher reads further pages until it has enough
free tickets or reaches the end.

A skipped ticket gets no comment and no label. The status command shows it with the
reason, for example "assigned to another person" or "blocked by #12". The conditions are
checked again on every tick, so the ticket is taken as soon as they are met.

They apply only to the start. Assigning a person or adding a dependency later does not
stop a running task. A dependency that the agent finds during the work is handled as
today.

If a blocking issue is in a repository that the account cannot read, the ticket stays
blocked.

### First pass in minimal mode

1. Consume the explicit authorization recorded by [setup](20261222-settings-layers-and-setup.md).
   Start one durable inventory keyed by GitHub repository identity, not one
   pass per instance or daemon start. Set the first-run cutoff and page through the issues
   that are open for that inventory, oldest first; do not extend it to issues
   opened later. Persist inventory membership and each issue's disposition
   so a restart resumes the same pass rather than importing a new page of later work.
2. Read links to branches and PRs from GitHub and from known attempts. Do not
   guess from a branch-name prefix. Skip issues that already have a claim,
   linked branch, or linked PR. If a link check could not be completed, leave
   the item unchecked instead of treating it as unlinked. Take only issues
   that also pass the usual assignment and dependency checks.
3. Before claiming, check that the issue is still open, eligible, and
   unlinked. Use the same claim operation as for normal work, save the issue
   text for that attempt, and create its branch and worktree under the usual
   capacity limits. Resume the inventory as capacity becomes available.
   The approved text is captured when the pass admits the issue; later edits
   follow the usual authorization rule. If the process changes and no longer
   permits the pass, stop taking new items from it.
4. Publish any fixes through the usual PR flow; publish unfinished changes as
   drafts. With CI off, wait for a human merge, not a check run or the
   dispatcher queue. Finishing the pass or re-running setup does not give
   blanket authorization for later issues; they follow the repository's
   normal start rule. After that pass, a later issue starts on the start
   command, `/go` by default, until the repository names another rule.

The claim is the durable handoff from backlog selection to slot recovery.
If the process stops after claiming but before advancing the inventory,
recover the matching attempt and continue provisioning; do not create an
extra branch, slot, or PR. If a separate authorized start won the claim,
leave that attempt alone. A complete inventory does not imply that all of
its tasks have been merged.

### `/take`

A person with write access writes `/take` in a pull request. The dispatcher then:

1. Refuses, with a reason, if the pull request comes from a fork, is closed, targets
   another branch than the base branch, or already belongs to a task.
2. Makes a claim under the number of the pull request. Issues and pull requests share
   one numbering, so it cannot collide with a ticket.
3. Creates a worktree from the branch of the pull request, and stores its title and text
   as the approved text.
4. Handles CI failures, conflicts, and comments from people with write access, by the
   same rules as for its own pull requests.

The branch belongs to a person. The dispatcher fetches it before every run, never
force-pushes, and never deletes it. If the author pushed meanwhile, the agent merges
those changes.

Unfinished dispatcher changes may only be published to that PR as a draft.
If the dispatcher cannot put it in draft, it preserves those changes without
changing the author's PR head. `/take` does not relax the landing gates.

The task lands by the usual rules and ends when the pull request is merged or closed.

### Dependabot

Its pull requests enter the dispatcher's own queue under the same checks as
other queue entries:

- With `landing.mode: command`, a person writes `/land`.
- With `landing.mode: auto`, the ship gate decides, with its existing rules for
  Dependabot.

A pull request that fails in the queue leaves it with a comment. No agent works on it
unless a person writes `/take`. With CI off, the dispatcher lands none of them.
If the dispatcher's queue is unavailable for the repository, do not replace
it with a direct or native-queue submission for Dependabot.

## Steps

- [ ] Try the GitHub request for blocking issues, including closed ones and ones in
      another repository.
- [ ] Read assignees and blocking issues, and check them before claiming.
- [ ] Read further pages of ready tickets.
- [ ] Read linked branches and pull requests and add the durable first-pass
      inventory for explicit minimal setup.
- [ ] Show skipped tickets with the reason in the status.
- [ ] Let a slot belong to a pull request without an issue.
- [ ] Add `/take` with its refusals.
- [ ] Send Dependabot through the queue, and remove the direct merge.
- [ ] Update `docs/architecture.md`, `docs/configuration.md`, `skills/dispatch-loop`, and
      `skills/intake-loop`.

## Acceptance

- [ ] A ticket with `go` that is assigned to another person is not taken. It is taken
      after the assignment is removed.
- [ ] A ticket assigned to the dispatcher's account is taken.
- [ ] A writer other than the assignee can start a ticket assigned to the
      dispatcher's account; the same writer cannot make the dispatcher take a
      ticket assigned only to another person.
- [ ] A ticket blocked by an open issue is taken after that issue is closed, without
      another command.
- [ ] With 60 skipped tickets at the front, the 61st is taken.
- [ ] A first start in explicit minimal mode takes eligible unlinked open
      issues under the normal capacity limit, skips ones with an existing
      claim, branch, or PR, and creates neither labels nor CI. Fixes become
      PRs and a human merge completes the task.
- [ ] After a crash during the pass, work is not duplicated and the pass
      resumes. Issues opened later do not enter it. Absent setup authorization
      or an inconclusive link check does not start a task.
- [ ] A crash after the claim but before recording inventory progress recovers
      the same attempt. An explicit start racing the pass does not create a
      second attempt or replace the winner's approved text.
- [ ] After `/take`, a pull request with failing CI becomes green, and the author's
      commits stay in its history.
- [ ] `/take` from a person without write access has no effect. For a pull request from a
      fork it is refused, and no code from it is run.
- [ ] After landing, a branch taken with `/take` is not deleted by the dispatcher.
- [ ] A Dependabot pull request lands only through the queue, and only by a command when
      automatic landing is off.
- [ ] After the minimal pass, a newly opened issue is not taken until a person
      with write access comments `/go` or the repository names another start rule.

## Progress

- 2026-12-23: Draft written after the operator chose which work to support.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Removed the note about the deploy train, which stage 1 now removes.
- 2026-12-23: Distinguished the authority to start from ticket eligibility,
  and applied draft publication to work on a PR handed over through `/take`.
- 2026-12-23: Added the one-time minimal setup pass over open issues without
  linked work. It uses the claims from stage 3.
- 2026-12-23: Defined the handoff from setup authorization to inventory and
  from the inventory to a recoverable claim.
- 2026-12-23: User documentation says that after the minimal pass new issues
  start on a command. This plan now names `/go` as that default command.

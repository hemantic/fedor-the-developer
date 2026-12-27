---
title: Choosing work
summary: The dispatcher takes only tickets that are free to take, can finish a person's pull request on request, and lands Dependabot through the queue.
status: done
updated: 2026-12-27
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

- `claimGoIssues` takes tickets with `go`, oldest
  first. It reads neither assignees nor dependencies.
- The query reads only the 50 oldest tickets with `go` (`GO_PAGE`). Once
  some tickets are skipped, 50 of them could hide all the others.
- A dependency is noticed only from the agent's words after the work has started
  (`detectSeriesDependency`).
- A slot always belongs to an issue. There is no way to hand over a pull request.
- `shipDependabot` merges with `gh pr merge`, past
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

## Model

Quint module: `spec/quint/choosing.qnt`. Prefix: `CW`. Bounds: five
tickets, page size 2, instance limit 1, one writer, one other user.

### State

| Variable        | Meaning                                                                                             | Owner                               |
| --------------- | --------------------------------------------------------------------------------------------------- | ----------------------------------- |
| `ticket[t]`     | Open, created at, start signal (by whom, when), assignees, blocked by, readable blockers            | GitHub                              |
| `links[t]`      | Linked branches and PRs, or `unknown` when the check could not complete                             | GitHub                              |
| `ghAccount`     | The account logged in to `gh`                                                                       | Instance durable                    |
| `authorization` | Minimal setup authorization: absent, recorded, or consumed                                          | GitHub repository identity, durable |
| `inventory`     | Cutoff, members, and the disposition of each: `pending`, `admitted`, `skipped(reason)`, `unchecked` | Instance durable                    |
| `skipped[t]`    | The reason shown in status                                                                          | Instance volatile                   |
| `takeReq[p]`    | `/take` on PR `p`: author, fork, state, base, already owned                                         | GitHub                              |
| `prBranch[p]`   | The author's branch and its shas                                                                    | GitHub                              |
| `dependabot[p]` | A Dependabot PR and whether it is in the queue                                                      | GitHub                              |

### Actions

- `pick(i)`: reads pages oldest first until it has enough free tickets or
  reaches the end; claims through OC `claim`.
- `skip(t, reason)`: records the reason in status only.
- `startPass`: consumes `authorization` once and sets the cutoff.
- `admitFromPass(t)`: a member is still open, eligible, and unlinked; claims
  it through OC `claim` and stores its text.
- `advancePass(t)`: records the disposition. A separate step, so a crash can
  fall between the claim and the record.
- `processChanged`: the process no longer permits the pass; no new members
  are taken.
- `take(u, p)`: `u` has write access. Refuses for a fork, a closed PR,
  another base, or an owned PR; otherwise claims `p` and starts from its
  branch.
- `fetchAuthorBranch(p)`, `authorPush(p)`: before every run the branch is
  fetched; the agent merges the author's commits.
- `enqueueDependabot(p)`: through RL `admit` only.
- People and the environment: open, close, assign, add or close a blocker,
  push.

### Environment

FM1, FM2, FM3, FM4, FM6. Claims follow the OC model.

### Invariants

- **CW-I1 `onlyFreeTickets`.** A ticket is claimed at start only when the
  start rule holds, it has no assignee or the `gh` account among them, no
  open or unreadable issue blocks it, and it fits the instance.
- **CW-I2 `skipWritesNothing`.** A skip writes nothing to GitHub.
- **CW-I3 `startConditionsOnlyAtStart`.** An assignment or a blocker added
  later never stops a claimed task.
- **CW-I4 `passIsBounded`.** Every inventory member was open and created
  before the cutoff.
- **CW-I5 `authorizationConsumedOnce`.** At most one inventory exists per
  repository identity; a rerun of setup creates none.
- **CW-I6 `uncheckedNeverStarts`.** A member whose link check is `unknown`
  is not claimed by the pass.
- **CW-I7 `oneAttemptPerStart`.** A crash between the claim and the
  inventory record recovers the same attempt. A start racing the pass
  makes one attempt, and the winner's text is kept.
- **CW-I8 `afterPassNeedsStart`.** After the pass, a new issue is claimed
  only on the repository's start rule.
- **CW-I9 `takeRefusals`.** `/take` on a fork, a closed PR, another base, or
  an owned PR claims nothing, and no session runs code from a fork.
- **CW-I10 `authorBranchKept`.** The dispatcher never force-pushes or
  deletes a taken branch, and the author's shas stay in its history.
- **CW-I11 `dependabotThroughQueue`.** A Dependabot PR lands only through
  the dispatcher's queue, under RL-I4 in `command` mode, and never with CI
  off.

### Liveness

- **CW-L1 `freeTicketTaken`** (F1, F2). A free ticket is eventually claimed
  when capacity frees, however many skipped tickets come before it.
- **CW-L2 `unblockedTicketTaken`** (F1, F2). A ticket whose blocker closes
  is eventually claimed without another command, when the instance has room.
- **CW-L3 `passCompletes`** (F1, F2). Every inventory member eventually has
  a final disposition.

### Witnesses

- **CW-W1 `passLands`.** A member of the minimal pass becomes a PR that a
  person merges.

### Scenarios

| ID     | Acceptance item                                                                                                       | Checked by                   |
| ------ | --------------------------------------------------------------------------------------------------------------------- | ---------------------------- |
| CW-S1  | A ticket assigned to another person is skipped, then taken after unassignment                                         | Test; CW-I1                  |
| CW-S2  | A ticket assigned to the `gh` account is taken                                                                        | Test                         |
| CW-S3  | A writer can start a ticket assigned to the account, not one assigned only to another person                          | CW-I1                        |
| CW-S4  | A blocked ticket is taken after its blocker closes                                                                    | CW-L2                        |
| CW-S5  | Many skipped tickets in front; the next free one is taken                                                             | Test with page size 2; CW-L1 |
| CW-S6  | The minimal pass takes eligible unlinked issues, skips linked ones, creates no labels or CI                           | Test; CW-W1                  |
| CW-S7  | A crash during the pass duplicates nothing; later issues stay out; no authorization or an unknown link starts nothing | CW-I4, CW-I5, CW-I6          |
| CW-S8  | A crash after the claim recovers the same attempt; a racing start makes one attempt                                   | CW-I7                        |
| CW-S9  | After `/take`, failing CI turns green and the author's commits stay                                                   | Test; CW-I10                 |
| CW-S10 | `/take` without write access does nothing; on a fork it is refused                                                    | SW-I1, CW-I9                 |
| CW-S11 | A taken branch is not deleted after landing                                                                           | CW-I10                       |
| CW-S12 | Dependabot lands only through the queue, by command when `auto` is off                                                | CW-I11                       |
| CW-S13 | After the pass a new issue waits for `/go`                                                                            | CW-I8                        |

### Not modeled

What the GitHub request for blockers returns across repositories (the
plan's first step), the order of the status list, and the labels used to
divide tickets, which are in the OC model.

## Steps

- [x] Try the GitHub request for blocking issues, including closed ones and ones in
      another repository.
- [x] Read assignees and blocking issues, and check them before claiming.
- [x] Read further pages of ready tickets.
- [x] Read linked branches and pull requests and add the durable first-pass
      inventory for explicit minimal setup.
- [x] Show skipped tickets with the reason in the status.
- [x] Let a slot belong to a pull request without an issue.
- [x] Add `/take` with its refusals.
- [x] Send Dependabot through the queue, and remove the direct merge.
- [x] Update `docs/architecture.md`, `docs/configuration.md`, `skills/dispatch-loop`, and
      `skills/ingress-loop`.

## Acceptance

- [x] A ticket with `go` that is assigned to another person is not taken. It is taken
      after the assignment is removed.
- [x] A ticket assigned to the dispatcher's account is taken.
- [x] A writer other than the assignee can start a ticket assigned to the
      dispatcher's account; the same writer cannot make the dispatcher take a
      ticket assigned only to another person.
- [x] A ticket blocked by an open issue is taken after that issue is closed, without
      another command.
- [x] With 60 skipped tickets at the front, the 61st is taken.
- [x] A first start in explicit minimal mode takes eligible unlinked open
      issues under the normal capacity limit, skips ones with an existing
      claim, branch, or PR, and creates neither labels nor CI. Fixes become
      PRs and a human merge completes the task.
- [x] After a crash during the pass, work is not duplicated and the pass
      resumes. Issues opened later do not enter it. Absent setup authorization
      or an inconclusive link check does not start a task.
- [x] A crash after the claim but before recording inventory progress recovers
      the same attempt. An explicit start racing the pass does not create a
      second attempt or replace the winner's approved text.
- [x] After `/take`, a pull request with failing CI becomes green, and the author's
      commits stay in its history.
- [x] `/take` from a person without write access has no effect. For a pull request from a
      fork it is refused, and no code from it is run.
- [x] After landing, a branch taken with `/take` is not deleted by the dispatcher.
- [x] A Dependabot pull request lands only through the queue, and only by a command when
      automatic landing is off.
- [x] After the minimal pass, a newly opened issue is not taken until a person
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
- 2026-12-24: Added the Model section for the Quint model. Goal and scope
  are unchanged. The plan stays approved.
- 2026-12-26: Built. The request for blocking issues was tried on public
  repositories: the list of issues already counts open blockers, a closed one
  leaves the count, and a blocker in another repository is listed with its
  name. How GitHub reports a blocker that the account cannot read was not
  tried; the count and the readable names are compared, and a difference keeps
  the ticket blocked. All acceptance items are covered by tests against a
  stand-in for GitHub with a real git repository; a pull request of the real
  Dependabot was not landed. `/take` on a closed pull request gets an answer
  only when it closes while the command is read, because closed pull requests
  are not listed. A change of the process while the first pass runs ends the
  pass for the issues that were not taken yet.
- 2026-12-27: Ticked the boxes that the entry of 2026-12-26 already covers. The
  real Dependabot and a hidden blocker stay in [gaps](../gaps.md) as G8 to G10.

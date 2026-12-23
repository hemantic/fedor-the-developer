---
title: Owned claims
summary: Every task belongs to one named instance, so several dispatchers can serve one repository without taking the same ticket or landing against each other.
status: approved
updated: 2026-12-23
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
  - 20261223-safety-and-work-retention.md
  - 20261223-no-dead-ends.md
  - 20261223-review-and-landing.md
decisions:
  - 20261223-several-dispatchers-per-repository.md
  - 20261223-atomic-task-transfer.md
  - 20261223-instance-identity-and-limits.md
  - 20261223-write-access-for-start-and-transfer.md
  - 20261223-draft-publication-and-work-retention.md
---

# Owned claims

## Goal

An operator can add a second dispatcher to a repository, on the same machine or on
another one. Each ticket is taken once, by an instance that fits it, and everyone can see
which one that is.

## Current state

From the comparison on 2026-12-22 and the code read on 2026-12-23. Items marked (run)
were confirmed by calling the functions. Paths are in `packages/dispatch/lib/`.

- A claim is the label `1. claimed`. It does not say who holds it.
- `planReconcile` in `reconcile.js` adopts every open issue with that label that is
  missing from the local registry (run). Two dispatchers would adopt each other's tasks.
- `provision.js` sets the label after the worktree is created and set up. Until then
  another dispatcher sees a free ticket.
- Adoption ignores the limit on active tasks.
- `claimGoIssues` in `tick.js` takes every ticket with `go`, whatever it is about.
- The merge queue is a local file, and each dispatcher has its own.

## Scope

Included: ownership, dividing tickets, silent instances, transfer, and one landing
instance.

Left out: the shared limit on agents and GitHub requests (stage 5), the order in which
tickets are taken, and checks for GitHub-reported blockers in another repository
(both stage 4).

## Design

### Shared records

Instances share small records in the repository itself, as git refs outside branches and
tags:

| Ref                           | Holds                                                               |
| ----------------------------- | ------------------------------------------------------------------- |
| `refs/fedor/claims/<issue>`   | Owner, attempt, ownership generation, checkpoint, and pending operations |
| `refs/fedor/instances/<name>` | Labels it takes, whether it is general, and when it was last active |
| `refs/fedor/roles/<role>`     | The instance that holds the role `landing`, `general`, or `ingress` |

Each ref points to a commit whose message is the record. Creating a ref fails when it
exists, and an update fails when the ref changed meanwhile, so only one instance wins.
Such refs should start no CI and appear in no list of branches. One request per tick
reads all of them.

If GitHub or a repository's rules do not allow these refs, branches under
`fedor/claims/` can replace them only if they provide the same atomic create
and compare-and-swap guarantees. An unsupported repository must not fall
back to non-atomic multi-instance work.

The records contain no paths, machine names, or secrets, because anyone who can read the
repository can read them.

### Claim

1. Choose a ticket that fits this instance and is within its limit.
2. Create the claim ref. If that fails, another instance has the ticket: move on.
3. Set the claim label, remove the start label, and write the comment with
   the instance's name.
4. Create the worktree and start the agent.

The claim is removed when the task ends. A failure in steps 3 and 4 follows the retry
rule and keeps the claim.

On start, an instance continues only the tasks whose claim names it, within its limit.
The label alone never makes a task its own.

### Who takes what

An instance has a list of labels in its settings. It takes ready tickets that have one of
them. The general instance takes tickets that fit no other instance. With one instance,
that instance is general and takes everything, so nothing changes for it.

If a ticket fits several instances, the first to claim it gets it. If an instance has
been silent for a day, the general one also takes its unclaimed tickets, because no work
can be lost there.

### Silent instance

An instance updates its record every hour while it runs. After a day without an update,
the general instance, or any other when that one is silent, marks the open tasks of the
silent one with `needs-input` and says so once in a comment. A paused service still
updates its record.

A repository user with write access can leave the task waiting or transfer it:

- **Wait.** When the instance returns, it removes the mark and continues.
- **Transfer.** `/transfer <instance>` uses the same GitHub access check as a
  start command. It does not need approval from the original requester or the
  installer. It requests the atomic handover below; silence alone never
  changes ownership.

### Atomic handover

1. Register `/transfer` once by command ID. Conditionally replace the
   active claim with a handover record naming the existing owner, generation,
   and requested receiver. The claim is never deleted. Competing requests
   for that generation do not start a second handover.
2. Before shared task writes, workers register their operation against the
   active claim generation using the same conditional update. A handover
   blocks new operations by the old owner and invalidates queued work that
   has not acquired permission to execute. Reconcile already registered
   writes against GitHub before clearing them; a stale observation or a
   timeout by itself does not prove that a write did not happen.
3. If reachable, the old instance stops its run and records the last safe
   GitHub checkpoint. If silent, use the last confirmed checkpoint only
   when no remote operation is unresolved. Preserve the current phase and
   its SDLC version with the checkpoint. A chat-held task is not launched
   in the new instance until the person releases it.
4. Conditionally commit the new owner, next generation, and checkpoint in
   one update. The receiver can start only after reading that committed
   record. An interruption resumes the same handover, or restores the old
   owner only if no transfer committed and operations are reconciled. If
   reconciliation finds the task already finished, do not start it again.

An old instance that returns after the commit cannot publish, land, or clean
up the shared task. It stops its run, preserves unsent work on a separate
branch under the [draft publication rule](../decisions/20261223-draft-publication-and-work-retention.md),
and links that branch without replacing the new owner's head.

The checkpoint carries the attempt, confirmed remote head, phase, and
the identity of the validated repository policy that phase uses. The
receiver resolves that version from durable state or the recorded repository
revision before resuming the phase. If it cannot recover the policy or
checkpoint, preserve the claim and report why it cannot resume; do not
silently substitute the latest policy or start from an unverified head.
After the next phase boundary the normal SDLC selection rules apply.

### Landing

The first instance of a repository lands. Another one can take the role only through
setup, with the operator's confirmation.

The owner of a task checks everything that
[Review and landing](20261223-review-and-landing.md) requires, and then writes to the
claim that the task is ready to land, with the exact commit. The landing instance takes
it into its queue only while that claim and commit are current and the pull
request is not a draft. A queued entry records its claim generation. Before
an external landing write, the landing instance must register the operation
for the current claims of every member in the batch; a changed claim
invalidates the candidate. If a registration fails partway through, do not
send the landing write; clear only registrations known not to have executed.
If the write may have reached GitHub, reconcile it using its operation ID and
expected result. If landing fails, write the reason to the current claim,
and the owner gives the task back to its agent.

If the landing instance has been silent for a day, tasks that are ready to land get
`needs-input`. Nobody takes the role automatically.

### Ingress

Only the instance with the role `ingress` runs collectors. Two copies could otherwise
open the same issue twice.

### Setup

Setup shows the instances that already serve the repository, on any machine. For a new
one it asks which labels it takes, and whether to move the general, landing, or ingress
role. `fedor setup check` finds roles without a holder and labels that do not exist.
Removing an instance ends or transfers its tasks first, and moves its roles.

## Steps

- [ ] Try the refs on GitHub: creation by two clients at once, conflicting updates,
      repository rules, and whether CI starts. Choose refs or branches.
- [ ] Add the shared records and the instance's announcement.
- [ ] Claim before creating the worktree, and show the name in the comment.
- [ ] Continue only own claims after a start, within the limit.
- [ ] Give running installations claims for the tasks in their own registry. For other
      issues with `1. claimed`, ask the operator.
- [ ] Divide tickets by labels.
- [ ] Implement conditional write registration and reconciliation for
      publishing, landing, and cleanup, then the conditional handover.
      Recover an interrupted transfer with the same claim, checkpoint, and
      phase policy.
- [ ] Pass finished tasks to the landing instance.
- [ ] Run collectors only in the instance with the role.
- [ ] Let setup add a second instance, and show all instances in the status.
- [ ] Update `docs/architecture.md`, `docs/configuration.md`, and the skills.

## Acceptance

- [ ] Two instances that see 20 ready tickets at the same moment claim each of them
      exactly once.
- [ ] The comment on every task names its instance. Claiming removes the start
      label.
- [ ] An instance with an empty registry does not adopt another one's tasks.
- [ ] A ticket with a specialist's label goes to the specialist, and one without any
      such label goes to the general instance.
- [ ] After a day of silence the tasks have `needs-input`, and no other instance has
      started them.
- [ ] After `/transfer` the new instance continues from the branch. The old one, when it
      returns, starts nothing and its unpushed work is in a branch.
- [ ] Concurrent transfers of the same generation produce one owner, with no
      unclaimed interval. The loser cannot start or mutate the task.
- [ ] Interrupt a transfer before and after commitment. Resuming it neither
      duplicates the transfer nor allows a stale worker to publish or land.
- [ ] An unresolved old write keeps the handover pending. A silent owner
      without outstanding writes transfers from the last confirmed checkpoint.
- [ ] If a member changes claim generation before all batch reservations are
      recorded, no landing write is sent.
- [ ] Transferring a task in a running phase while the SDLC changes preserves
      that phase's policy on the new machine and uses the active policy only
      at its next phase boundary.
- [ ] A writer who did not start or own the task can transfer it and give new
      instructions after transfer. A triage user can do neither, and only the
      current owner acts on the authorized instructions.
- [ ] Tasks of both instances land through one queue, and a failed one returns to its
      owner.
- [ ] An installation with one instance works as before.

## Progress

- 2026-12-23: Draft written after the operator settled how several dispatchers share a
  repository.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Recorded write access as sufficient to transfer and direct a task.
  Draft publication still follows the current claim.
- 2026-12-23: Specified atomic handover on the existing claim and recovery of
  in-flight dispatcher writes.
- 2026-12-23: Connected the handover checkpoint to SDLC versioning and
  specified recovery for a batch that has reserved only some of its claims.
- 2026-12-23: User documentation says the start label is removed when a task
  is claimed. This plan now states that.

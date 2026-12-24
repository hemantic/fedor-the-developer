---
title: Owned claims
summary: Every task belongs to one named instance, so several dispatchers can serve one repository without taking the same ticket or landing against each other.
status: approved
updated: 2026-12-24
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
were confirmed by calling the functions.

- A claim is the label `1. claimed`. It does not say who holds it.
- `planReconcile` adopts every open issue with that label that is
  missing from the local registry (run). Two dispatchers would adopt each other's tasks.
- provision sets the label after the worktree is created and set up. Until then
  another dispatcher sees a free ticket.
- Adoption ignores the limit on active tasks.
- `claimGoIssues` takes every ticket with `go`, whatever it is about.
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

| Ref                           | Holds                                                                    |
| ----------------------------- | ------------------------------------------------------------------------ |
| `refs/fedor/claims/<issue>`   | Owner, attempt, ownership generation, checkpoint, and pending operations |
| `refs/fedor/instances/<name>` | Labels it takes, whether it is general, and when it was last active      |
| `refs/fedor/roles/<role>`     | The instance that holds the role `landing`, `general`, or `ingress`      |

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

When the task ends, its owner marks the claim `ended` with a conditional
update and keeps the number of the last attempt in it. The ref is not
deleted. A later claim of the same issue is a conditional update of that
`ended` record, and takes the next attempt number. Step 2 then means: create
the ref, or update it from `ended`. A failure in steps 3 and 4 follows the
retry rule and keeps the claim.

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
silent one with `needs-input` and says so once in a comment. Several instances
may notice the same silence, so the notice is first recorded on the claim with a
conditional update. Only the instance whose update succeeds comments. The
notice names the silent instance and the time of its last update, which
together identify one silence period. The notice stays on the claim when the claim ends and when a new claim updates the
`ended` record, so one silence period gets one comment per task even if the
task is released and claimed again. A paused service still updates its record.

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
   for that generation do not start a second handover. A request that
   names an instance without a record is refused with a reason. A handover
   to an instance that is silent stays pending while it is silent.
2. Before shared task writes, workers register their operation against the
   active claim generation using the same conditional update. A handover
   blocks new operations by the old owner and invalidates queued work that
   has not acquired permission to execute. Reconcile already registered
   writes against GitHub before clearing them; a stale observation or a
   timeout by itself does not prove that a write did not happen. A request
   without an answer can still take effect later. A registered write
   counts as settled only when its sender got a definite answer, or when
   the write is conditional on a value that has changed since, such as an
   expected claim version or head, so it can no longer take effect. A
   plain write without an answer from a silent owner keeps the handover
   pending, and the operator decides.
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
role. `fedor tune check` finds roles without a holder and labels that do not exist.
Removing an instance ends or transfers its tasks first, and moves its roles.

## Model

Quint module: `spec/quint/claims.qnt`. Prefix: `OC`. Bounds: three
instances on two machines, three tasks, one writer and one triage user.

### State

| Variable            | Meaning                                                                                                                                           | Owner                    |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ |
| `claim[t]`          | Absent; `ended` with the last attempt; or owner, attempt, generation, phase, policy, checkpoint, `ops`, `handover`, `readyToLand`, silence notice | GitHub (ref)             |
| `claim[t].ops`      | Registered writes: op id, generation, kind (publish, land, cleanup, labels), result known or not                                                  | GitHub (ref)             |
| `claim[t].handover` | None, or from, to, generation, command id                                                                                                         | GitHub (ref)             |
| `instanceRec[i]`    | Labels taken, general or not, last active time                                                                                                    | GitHub (ref)             |
| `role[r]`           | Holder of `landing`, `general`, `ingress`                                                                                                         | GitHub (ref)             |
| `issue[t]`          | Open or closed, labels, start signal, comments with author                                                                                        | GitHub                   |
| `remoteHead[t]`     | Head of the attempt's branch, and saved rescue branches                                                                                           | GitHub                   |
| `owned[i]`          | Tasks the instance believes it owns, each with the generation it last read                                                                        | Instance durable         |
| `unpushed[i][t]`    | Shas in the instance's worktree that are not on GitHub                                                                                            | Instance durable         |
| `up[i]`             | The service runs                                                                                                                                  | Environment              |
| `chatHeld[t]`       | A person holds the task in a chat                                                                                                                 | Instance durable         |
| `queue`             | Landing entries: task, sha, generation; and the current batch with its reservations                                                               | Landing instance durable |
| `appliedWrites`     | History: every dispatcher write GitHub applied, with task, instance, and generation                                                               | Model only               |

### Actions

- `claim(i, t)`: `i` is up, `t` is ready and fits `i`, `i` is under its
  limit. Creates `claim[t]` with owner `i`, generation 0, and attempt 1
  (AS1), or updates an `ended` record to the next attempt (AS2). Fails when
  another instance created or updated it first.
- `announce(i, t)`: owner only. Sets the claim label, removes the start
  label, and comments with the name. A separate step, so a crash can fall
  between `claim` and `announce`.
- `provision(i, t)`: owner only, after `announce`. Creates the worktree and
  starts a session.
- `heartbeat(i)`: up, paused or not. Updates `instanceRec[i]`.
- `markSilent(j, i)`: `j` is general and up, or any up instance when the
  general one is silent. For each open task of `i` after a day of silence,
  records the notice on `claim[t]` with AS2, and only if that succeeds sets
  `needs-input` and comments.
- `returnFromSilence(i)`: removes the mark from its own tasks and continues.
- `requestTransfer(u, t, to, cmd)`: `u` has write access and `to` has a
  record. Registers `cmd` once. Updates `claim[t]` with AS2 from no handover
  to a handover of the current generation. Refused with a reason when `to`
  has no record.
- `registerOp(i, t, op)`: updates `claim[t]` with AS2, guarded by owner
  `i`, the generation `i` holds, and no handover.
- `sendOp(i, t, op)`: sends the write. Its effect follows FM2.
- `settleOp(x, t, op)`: removes `op` from `ops` only when its sender got a
  definite answer, or `op` is conditional on a value that has changed so it
  can no longer take effect.
- `checkpoint(i, t)`: the old owner, if up, stops its session and records
  the confirmed remote head, phase, and policy.
- `commitHandover(x, t)`: `ops` is empty, a checkpoint is confirmed, and
  the handover is still the one recorded. Updates `claim[t]` with AS2 to
  owner `to`, generation plus one, no handover.
- `abortHandover(x, t)`: only if no commit happened and `ops` is empty.
  Restores the old owner at the same generation.
- `receiverStart(to, t)`: reads a committed record that names `to`, and the
  task is not chat-held.
- `staleOwnerReturns(i, t)`: `i` reads a generation newer than its own.
  Stops its session, pushes `unpushed[i][t]` to a rescue branch, links it.
- `markReadyToLand(i, t, sha)`: owner; updates `claim[t].readyToLand`.
- `enqueue(l, t)`: `l` holds `landing`; `readyToLand` is current and the PR
  is not draft. The entry records the generation.
- `reserve(l, batch, t)`: one AS2 update per member.
- `landWrite(l, batch)`: every member reserved at its current generation.
- `releaseClaim(i, t)`: task ended; marks `claim[t]` `ended` with AS2
  against the generation `i` holds, and keeps the last attempt number.
  `claim` then also accepts an `ended` record and takes the next attempt.

### Environment

FM1 to FM7, AS1, AS2. People act only through comments, labels, and
`/transfer`; their other actions are in the other modules.

### Invariants

- **OC-I1 `ownerMatchesClaim`.** If an instance holds task `t` at
  generation `g` and `claim[t]` has generation `g`, the claim names that
  instance.
- **OC-I2 `noStaleWrite`.** GitHub never applies a dispatcher write for
  `t` whose generation is older than the claim generation at the moment it
  is applied.
- **OC-I3 `receiverWaitsForCommit`.** The receiver starts no session and
  sends no write for `t` before the committed record names it.
- **OC-I4 `noUnclaimedInterval`.** From the first claim until the task
  ends, `claim[t]` exists and is not `ended`. Once created, `claim[t]` is
  never absent.
- **OC-I15 `attemptsGrow`.** Each new claim of an issue has a higher attempt
  number than every earlier one.
- **OC-I16 `oneSilenceNotice`.** At most one comment per task and silence
  period says that its instance is silent.
- **OC-I5 `oneCommitPerGeneration`.** At most one handover commits for each
  generation, and each commit raises the generation by exactly one.
- **OC-I6 `labelNeverOwns`.** An instance acts on `t` only when the claim
  names it. The claim label alone gives nothing.
- **OC-I7 `silenceNeverTransfers`.** The owner changes only through
  `commitHandover` after a `/transfer` from a user with write access.
- **OC-I8 `staleOwnerKeepsWork`.** After a commit, the old owner's
  unpushed shas end on a rescue branch, and it never moves the new owner's
  head or PR.
- **OC-I9 `batchAllOrNothing`.** A landing write is sent only when every
  member holds a reservation at its current generation. If a member's
  generation changed before all reservations were recorded, none is sent.
- **OC-I10 `oneLander`.** Only the holder of `landing` sends landing writes.
- **OC-I11 `checkpointCarriesPolicy`.** After a commit, the task's phase and
  policy version equal those in the checkpoint.
- **OC-I12 `chatHeldNotLaunched`.** No receiver starts a session for a
  chat-held task.
- **OC-I13 `oneIngress`.** Only the holder of `ingress` runs collectors.
- **OC-I14 `ticketsGoWhereTheyFit`.** A ticket with an instance's label is
  claimed by an instance that takes the label, or by the general one when
  every instance that takes it has been silent for a day. A ticket without
  such a label is claimed only by the general one.

### Liveness

- **OC-L1 `readyTicketClaimed`** (F1, F2). A ready ticket that fits an up
  instance with free capacity is eventually claimed.
- **OC-L2 `handoverResolves`** (F1, F2). A handover whose old owner is up
  eventually commits or aborts. With a silent owner it resolves when no op
  is unsettled.
- **OC-L3 `silentTasksMarked`** (F1, F2). The open tasks of an instance
  silent for a day eventually have `needs-input`, when another instance is
  up.

### Witnesses

- **OC-W1 `transferCompletes`.** A task changes owner and the receiver
  publishes.
- **OC-W2 `batchLands`.** A batch with members of two owners lands.

### Scenarios

| ID     | Acceptance item                                                                                                | Checked by                             |
| ------ | -------------------------------------------------------------------------------------------------------------- | -------------------------------------- |
| OC-S1  | Two instances, 20 ready tickets, each claimed once                                                             | Test with three tasks; OC-I1, OC-I4    |
| OC-S2  | The comment names the instance; claiming removes the start label                                               | Test                                   |
| OC-S3  | An empty registry adopts nothing                                                                               | OC-I6                                  |
| OC-S4  | A specialist's label goes to the specialist, the rest to general                                               | Test; OC-I14                           |
| OC-S5  | A day of silence gives `needs-input`; nobody else starts the tasks                                             | Test; OC-L3, OC-I7                     |
| OC-S6  | After `/transfer` the receiver continues; the old one keeps its work on a branch                               | Test; OC-I8                            |
| OC-S7  | Concurrent transfers give one owner, no unclaimed interval                                                     | OC-I5, OC-I4, OC-I3                    |
| OC-S8  | A transfer interrupted before and after commit                                                                 | Tests with a crash at each step; OC-I2 |
| OC-S9  | An unsettled old write keeps the handover pending; a silent owner without writes transfers from the checkpoint | Two tests                              |
| OC-S10 | A member's generation changes before all reservations                                                          | OC-I9                                  |
| OC-S11 | Transfer during an SDLC change keeps the phase policy                                                          | Test; OC-I11, SL-I1                    |
| OC-S12 | A writer who is not the owner transfers; a triage user cannot                                                  | Test                                   |
| OC-S13 | Both instances land through one queue; a failure returns to its owner                                          | Test; OC-I10                           |
| OC-S14 | One instance works as before                                                                                   | Test with one general instance         |
| OC-S15 | A silent owner releases a task and claims it again within one silence period; no second notice                 | Test; OC-I16                           |
| OC-S16 | A handover to an instance that is up but silent stays pending until it updates its record                      | Test; OC-I3                            |

### Not modeled

Refs or branches as the storage (AS1 and AS2 stand for both), whether refs
start CI or appear in branch lists, what records contain, setup and
`fedor tune check`.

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
- [ ] A task released and claimed again during one silence period of its
      owner gets one silence comment, not two.
- [ ] A handover to an instance that runs but has not updated its record for
      a day stays pending until that instance updates its record.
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
- 2026-12-24: Added the Model section for the Quint model. Goal and scope
  are unchanged. The operator settled four points the model needed: a
  registered write without an answer is settled only by a definite answer
  or a changed condition; a transfer to an unknown instance is refused and
  one to a silent instance waits; an ended claim stays as an `ended` record
  with its last attempt; and one conditional update decides who posts the
  silence notice. The plan stays approved.

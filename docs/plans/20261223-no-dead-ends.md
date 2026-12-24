---
title: No dead ends
summary: Every automatic wait ends by itself, by one retry rule, or with a label that calls a person, and waiting tasks do not hold up the others.
status: approved
updated: 2026-12-24
part_of: 20261222-dispatcher-target-architecture.md
requires: []
decisions:
  - 20261223-recover-blocked-work.md
  - 20261222-settings-layers.md
  - 20261223-ci-failures-need-evidence.md
  - 20261223-availability-dashboard-is-separate.md
---

# No dead ends

## Goal

A task is being worked on, has a known next retry, or waits with an explicit
reason for a person or shared prerequisite. One stuck task never stops the rest.

## Current state

From the comparison on 2026-12-22 and the code read on 2026-12-23. Items marked (run)
were confirmed by calling the functions.

CI:

- When no CI run appears, `applyCiWatchdog` pushes the same commit again
  every ten minutes, without end. After a successful push it tells nobody.
- A run that stays unfinished has no limit.
- A task waiting for CI counts as active (`slotOccupiesCapacity`). With
  the default limit of five, five such tasks stop all claiming.
- The id of the CI run never reaches the slot. Infrastructure failures are therefore not
  rerun (run), and the agent does not get the log that its prompt tells it to read.
- A task whose checks fail because of `main` waits without a limit and stays active.

Agent runs:

- `resumeOrAsk` starts the next run at once. Only the count is limited.
- `no_change` with no pull request restarts the agent until the count is used up (run).
- A failed planning run goes on to wait for approval of a plan that does not exist (run).
  A planning run that exceeds its time is restarted without a limit.
- When the harness does not start, backoff pauses for ten minutes at a time,
  without end and without telling anyone.
- `decideChatImplement` gives a task held by a chat to the agent after a CI failure or a
  conflict, if the worktree is clean.

The service:

- `publishSlot` runs the project's own checks inside the tick, for up to ten minutes,
  and everything else waits.
- The lock file stores only a process number. After a reboot another process can have
  the same number, and the lock looks held.
- `saveQueue` writes the file in place, and `loadQueue` reads a damaged file
  as an empty queue.

## Scope

Included: the points above.

Left out: dead ends of the merge queue itself (stage 9), saving unfinished work
(stage 1), and moving the settings to the instance (stage 0). Until stage 0 is done, the
new settings sit next to `maxResumes`. The dashboard for harness and repository
availability is planned separately; this plan keeps runtime handling and
existing status/log output, not a notification or dashboard design.

## Design

### Retry rule

One module decides whether and when to try again. Agent runs, planning, provisioning,
and CI use it. Harness launches share the machine backoff described below.

- **Kinds of problems.** Each kind has its own settings and its own count: a failed or
  timed-out agent run, planning, preparing the worktree, the project's checks before
  publishing, a conflict, a failed check, an infrastructure failure of CI,
  a CI run that is missing or does not end, and an unresolved CI diagnosis.
- **Count.** The default is ten retries for every kind. Today `maxResumes` is four and is
  shared as a value by all kinds.
- **Pause.** The first is five minutes, each next one is twice as long, and the longest
  is one day. With these defaults a problem that does not go away reaches the operator
  after about 2.8 days of pauses.
- **Settings.** A `default` entry, and an entry per kind that overrides any of its values:

  ```json
  {
    "retries": {
      "default": { "count": 10, "firstPauseMin": 5, "maxPauseMin": 1440 },
      "ci-missing": { "count": 5 }
    }
  }
  ```

- **A new problem.** If the agent fixed one failure and another appeared, the next run
  starts at once, but still counts.
- **The end.** The ticket gets `blocked` and a comment that says what was tried. When the
  operator uses no labels, only the comment remains.
- **Place.** A task that waits for its next retry is not active, so another can run.

An unavailable harness is the exception to the count. It is a problem of the machine and
not of a task: all launches pause by the same growing pauses, tasks lose no retries, and
work continues when a launch succeeds. The status command and the log show the pause.

### Reset

A command resets the retries of a task and lets it continue at once:
`fedor retry <issue> --reason "..."`. Until
[stage 7](20261223-settings-and-docs-match.md) removes the old entry points,
the same operation may still be reached through the current CLI. The reason
goes to the task's history. Waiting for a person has no time limit, and the
dispatcher does not close the issue by itself.

`skills/issue-worker` tells the agent to run it after solving the problem that a task was
stuck on, also when that is another task. The prompts of harness agents carry the same
instruction, because they do not use that skill.

If the same failure returns after a reset by an agent, the problem was not solved, and
the count continues from where it was. This keeps an agent from resetting itself
forever. `/retry` from a person always starts from zero, as today.

Two failures are the same when they have the same kind and the same
fingerprint: the names of the failed checks for CI, the class of the error
for an agent run, and the failing command for preparing the worktree or the
checks before publishing.

The dispatcher also resets counts by itself when the checks turn green: the
counts of the CI kinds and of failed agent runs. The counts for planning and
for preparing the worktree stay.

### CI

First identify the intended check and its result on the exact candidate SHA.
Keep the tested base SHA, workflow/check identity, event, run and attempt IDs,
conclusion, and evidence link. Do not mix a stale rerun, a different workflow,
or a result from another commit into the decision. If the repository cannot
be reached, results are unknown, not absent or failed.

- **Missing or stalled run.** At the deadline, use the execution retry budget.
  Rerun the identified run or trigger the configured workflow when supported.
  If a trigger adds a commit, evaluate it as a new head; previous CI or review
  cannot satisfy its checks. An unsupported trigger gets a reason, not a
  repeated push of the same commit.
- **Confirmed infrastructure failure.** Use provider evidence such as a lost
  runner before rerunning the affected jobs. A cancellation without a known
  reason is not automatically an infrastructure failure.
- **Broken base.** Compare against a run of the relevant base SHA under
  comparable conditions. Park for base repair only with evidence of a
  matching failure, not just a check-name match.
- **Candidate-specific failure.** If the comparable base passed and evidence
  isolates the failure to this candidate, give its agent the actual run,
  failed checks and relevant logs. The agent can explain cause without
  product-specific log matching in the core.
- **Unresolved.** Gather comparable evidence within the retry limit. If still
  unknown, report what was observed and what was missing; do not send an
  unrelated task for repair or wait for a base repair that was not established.
- **Green after all.** Continue only when the relevant checks for the current
  candidate and policy pass.

The [landing plan](20261223-review-and-landing.md) adds diagnosis for
interactions between changes in one batch.

### Broken base branch

The task says once which checks fail on the base branch, and stops being active. When
those checks pass there, the dispatcher updates the task's branch, and CI runs again.
This uses no retries. If the update conflicts, the agent resolves it.

### Results of the agent

- **`no_change`.** The explanation is posted in the issue with the label `needs-input`.
  A person closes the issue or explains the task.
- **Planning.** Waiting for approval starts only when there is a plan. A failed or
  timed-out planning run follows the retry rule.

### Task held by a chat

CI failures and conflicts are written to `.dispatch/inbox.md` and once to the issue. The
owner changes only through `fedor release`. `fedor handoff` takes the slot into a
chat. While the chat holds the task, the dispatcher does not give it back to the
agent.

### The service

- Publishing runs as a separate process, as provisioning does, and the tick reads its
  result.
- The lock also stores when its process started, so a reused number is noticed.
- State files are written to a temporary file and renamed. A damaged queue file is kept
  aside, landing stops, and the status command and the log say so. The other tasks
  continue.

## Model

Quint module: `spec/quint/retry.qnt`. Prefix: `ND`. Bounds: three tasks,
retry count 2 for every kind, first pause 1, longest pause 4.

### State

| Variable            | Meaning                                                                                  | Owner             |
| ------------------- | ---------------------------------------------------------------------------------------- | ----------------- |
| `count[t][k]`       | Retries used for kind `k`                                                                | Instance durable  |
| `nextAt[t][k]`      | Time of the next retry, or none                                                          | Instance durable  |
| `lastFailure[t][k]` | Fingerprint of the last failure: failed check names, error class, or failing command     | Instance durable  |
| `saved[t][k]`       | Count before an agent's reset, kept until a different failure or green checks            | Instance durable  |
| `wait[t]`           | `running`, `retry`, `person(reason)`, `baseBroken(checks)`, `landing`, or `chat`         | Instance durable  |
| `harnessPause`      | Machine pause for launches: until when, and the step of the growing pause                | Machine file      |
| `ciRuns`            | Runs: sha, base sha, workflow, event, run and attempt ids, conclusion, provider evidence | GitHub            |
| `diagnosis[t]`      | `missing`, `infra`, `baseBroken`, `candidate`, `unresolved`, `green`, or `unknown`       | Instance volatile |
| `queueFile`         | `ok`, `damaged`, or `asideAndStopped`                                                    | Instance durable  |
| `lock`              | Holder pid and start time                                                                | Machine file      |

Kinds `k`: `agentRun`, `planning`, `provision`, `prepush`, `conflict`,
`checkFailed`, `ciInfra`, `ciMissing`, `ciUnresolved`.

### Actions

- `fail(t, k, fp)`: a problem of kind `k` with fingerprint `fp`. If
  `count[t][k]` is below the limit, it grows by one and `nextAt` is
  `now + pause(count)`, with `pause(n) = min(first * 2^(n-1), longest)`.
  If the limit is reached, `wait[t]` becomes `person(blocked)` and one
  comment says what was tried.
- `newProblem(t, k2)`: the agent fixed one failure and another appeared.
  The next run starts at once; `count[t][k2]` still grows.
- `retryDue(t, k)`: `now >= nextAt[t][k]`; `wait[t]` becomes `running`.
- `personRetry(u, t)`: `u` has write access. Every count of `t` becomes 0,
  and `t` runs at once.
- `agentRetry(t)`: keeps the counts in `saved`, sets them to 0, and runs at
  once. A later failure with the same fingerprint restores `saved` and adds
  one.
- `checksGreen(t)`: resets `checkFailed`, `ciInfra`, `ciMissing`,
  `ciUnresolved`, and `agentRun`; `planning` and `provision` stay.
- `harnessDown`, `harnessUp`: launches pause by the growing pause; no count
  changes.
- `observeCi(t)`: computes `diagnosis[t]` from runs of the exact candidate
  sha and configured workflow, and comparable base runs.
- `baseRepaired(checks)`: the base runs of those checks pass; every task in
  `baseBroken(checks)` gets its branch updated and runs CI again.
- `outcome(t, o)`: the session ends with `done`, `needs_input`,
  `no_change`, `blocked`, none, or invalid.
- `handoff(t)`, `release(t)`: a person takes the task into a chat and gives
  it back.
- `publishStart(t)`, `publishEnd(t)`: publishing runs in its own process;
  ticks go on meanwhile.
- `damageQueue`, `crashWithLock`, `reboot`: the environment.

### Environment

FM1, FM2, FM4, FM5, FM6, AS3. CI results are chosen by the environment for
each sha and base, and a run can be missing, unfinished, cancelled with or
without a reason, or rerun.

### Invariants

- **ND-I1 `retriesBounded`.** `count[t][k]` never exceeds the limit of
  `k`; reaching it puts the task in `person(blocked)`.
- **ND-I2 `pauseBounded`.** No pause is longer than the longest pause.
- **ND-I3 `kindsIndependent`.** A failure of kind `k` changes the count and
  the next retry of `k` only.
- **ND-I4 `waitingIsNotActive`.** A task in `retry`, `person`,
  `baseBroken`, `landing`, or waiting for CI uses no place in the instance
  limit.
- **ND-I5 `everyWaitHasAReason`.** Every claimed task that is not running
  is in exactly one wait, and a `person` wait has a visible reason: a label,
  or a comment when the repository uses no labels.
- **ND-I6 `harnessOutageIsFree`.** While the harness is unavailable, no
  count changes.
- **ND-I7 `agentResetDoesNotLoop`.** A failure with the same fingerprint
  after an agent's reset continues the earlier count. The runs for one
  fingerprint never exceed the limit plus the number of resets by people.
- **ND-I8 `evidenceIsExact`.** A diagnosis uses only runs of the current
  candidate sha and the configured workflow. With GitHub unreachable it is
  `unknown`, and nothing is decided from it.
- **ND-I9 `baseBrokenNeedsEvidence`.** `baseBroken` only with a comparable
  base run that fails the same way.
- **ND-I10 `cancelIsNotInfra`.** A cancellation without provider evidence
  is not `infra`.
- **ND-I11 `newHeadNeedsNewChecks`.** Green runs of an older head never
  make a newer head green.
- **ND-I12 `noChangeAsksOnce`.** `no_change` gives `needs-input`, one
  comment, and no further run until a person acts.
- **ND-I13 `failedPlanNeverAwaitsApproval`.** A failed or timed-out
  planning run never enters the wait for plan approval.
- **ND-I14 `chatKeepsItsTask`.** While a chat holds a task, no session is
  started for it, after a CI failure or a conflict too.
- **ND-I15 `personWaitHasNoTimeout`.** No step leaves a `person` wait or
  closes the issue because time passed.
- **ND-I16 `damagedQueueIsNotEmpty`.** A damaged queue file is never read
  as an empty queue; landing stops and other tasks continue.
- **ND-I17 `reusedPidIsNotALock`.** A lock whose pid now has another start
  time is not held.

### Liveness

- **ND-L1 `noDeadEnd`** (F1, F3, F4). Every claimed task eventually runs
  again, ends, or reaches a `person` wait.
- **ND-L2 `baseRepairResumes`** (F1, F2). After `baseRepaired`, every task
  that waited on those checks runs CI again without a command.
- **ND-L3 `publishingDoesNotStall`** (F1). While one task publishes, other
  tasks keep taking steps.

### Witnesses

- **ND-W1 `blockedReached`.** A task that keeps failing reaches `blocked`.
- **ND-W2 `recoveredAfterRetry`.** A blocked task runs again after
  `personRetry` and ends.

### Scenarios

| ID     | Acceptance item                                                                   | Checked by           |
| ------ | --------------------------------------------------------------------------------- | -------------------- |
| ND-S1  | CI off on the server: growing pauses, `blocked`, others claimed                   | Test; ND-I4, ND-W1   |
| ND-S2  | No pause longer than a day                                                        | ND-I2                |
| ND-S3  | Settings of one kind do not affect others                                         | ND-I3                |
| ND-S4  | After `fedor retry` the task runs; the same failure continues the count           | Test; ND-I7          |
| ND-S5  | A person wait is not closed and has no time limit                                 | ND-I15               |
| ND-S6  | `main` broken: five waiting tasks do not stop claiming; all continue after repair | Test; ND-I4, ND-L2   |
| ND-S7  | Candidate failure on a green base, base failure, and infra failure are told apart | Tests; ND-I9, ND-I10 |
| ND-S8  | Cancellation, unreachable GitHub, or a stale run decide nothing                   | ND-I8, ND-I10        |
| ND-S9  | A new head does not reuse old green checks                                        | ND-I11               |
| ND-S10 | `no_change`: one comment, no second run                                           | ND-I12               |
| ND-S11 | A failed planning run never waits for approval                                    | ND-I13               |
| ND-S12 | A chat keeps its task after a CI failure and a conflict                           | ND-I14               |
| ND-S13 | Ten-minute checks of one task do not hold the others                              | ND-L3                |
| ND-S14 | After a reboot the service starts without removing the lock by hand               | Test; ND-I17         |
| ND-S15 | A damaged queue file is not replaced by an empty one                              | ND-I16               |

### Not modeled

Which ways of starting a missing run GitHub supports (a nondeterministic
flag), log content, the meaning of a failure for the agent, and status
output.

## Steps

- [ ] Pass exact run evidence to the slot. Test comparison against a base run,
      cancellation, a stale run, and unknown or missing evidence; check a real
      failure's logs and rerun.
- [ ] Add the retry rule with its settings, and move agent runs, planning, and
      provisioning to it.
- [ ] Apply it to CI, and find out which ways of starting a missing run work.
- [ ] Apply the growing pauses to the harness.
- [ ] Stop counting waiting tasks as active.
- [ ] Add `fedor retry`, and the instruction in `skills/issue-worker` and the prompts.
- [ ] Handle a broken base branch.
- [ ] Post the explanation for `no_change`.
- [ ] Stop taking tasks back from a chat.
- [ ] Move publishing out of the tick.
- [ ] Repair the lock and the writing of state files.
- [ ] Update `docs/architecture.md`, `docs/configuration.md`, and `skills/dispatch-loop`.

## Acceptance

- [ ] With CI switched off on the server, a task is retried with growing pauses, ends
      with `blocked`, and other tasks are claimed meanwhile.
- [ ] No pause is longer than one day.
- [ ] Changing the settings of one kind of problem does not affect the others.
- [ ] After `fedor retry`, the task continues at once. If the same failure returns, the
      count goes on from its earlier value.
- [ ] A task waiting for a person is not closed by the dispatcher, and the wait has
      no time limit.
- [ ] With `main` broken, five waiting tasks do not stop claiming, and all continue
      after the repair without a command.
- [ ] A failed candidate on a comparable green base is diagnosed separately
      from a confirmed base failure and an infrastructure failure.
- [ ] Cancellation, an unavailable repository, or a bad/stale run identifier
      does not manufacture evidence about cause or readiness.
- [ ] Re-triggering CI with a new head cannot reuse green checks from the old head.
- [ ] `no_change` leads to one comment and no second run.
- [ ] A failed planning run never waits for approval.
- [ ] A chat keeps its task after a CI failure and after a conflict.
- [ ] While one task runs ten-minute checks, the others move on.
- [ ] After a simulated reboot the service starts without removing the lock by hand.
- [ ] A damaged queue file is not replaced by an empty queue.

## Progress

- 2026-12-23: Draft written after the operator settled waiting and retries.
- 2026-12-23: The operator approved the plan with ten retries by default and separate
  settings for each kind of problem. Work has not started.
- 2026-12-23: Specified CI evidence and routing. Deferred the availability
  dashboard for harness and repository outages to a separate plan.
- 2026-12-23: User documentation now tells an operator what to do when
  tickets pile up in `blocked`: read the comment, fix the cause, then
  `/retry`. Waiting for a person has no timeout, and GitHub may not notify
  the operator of comments written under the same `gh` account.
- 2026-12-23: The operator accepted
  [Recover blocked work with a skill](../decisions/20261223-recover-blocked-work.md).
  This plan still owns retries and the `blocked` mark. Recovery after that
  mark belongs to [Blocked recovery skill](20261223-blocked-recovery-skill.md).
- 2026-12-23: User documentation names `fedor handoff` and `fedor release` for
  chat, and describes a wait for a person with no timeout. Retry and chat
  commands now use those names.
- 2026-12-24: Added the Model section for the Quint model. Goal and scope
  are unchanged. The operator settled what the model needed: the same
  failure means the same kind and fingerprint, and green checks reset the
  CI and agent-run counts but not planning or worktree preparation. The
  plan stays approved.

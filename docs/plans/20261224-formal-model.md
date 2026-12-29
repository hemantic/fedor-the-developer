---
title: Formal model of the dispatcher
summary: A Quint model, written from the plans alone, checks the invariants and liveness properties that the algorithm plans name in their Model sections.
status: done
updated: 2026-12-29
requires: []
decisions:
  - 20261224-plans-are-the-specification-for-quint.md
  - 20261222-dispatcher-purpose.md
  - 20261229-formal-model-is-checked-by-hand.md
---

# Formal model of the dispatcher

## Goal

The algorithm described by the plans is checked before and while it is
built. A Quint model explores crashes, lost responses, silent instances,
and races between people and dispatchers, and finds a counterexample when a
plan allows a bad state. Each property has a name that the plan, the model,
and later tests share.

## Current state

Checked on 2026-12-25 in this checkout.

- `spec/quint/` holds `claims.qnt`, `policy.qnt`, `safety.qnt`,
  `retry.qnt`, `landing.qnt`, `choosing.qnt`, `machine.qnt`,
  `update.qnt`, `recovery.qnt`, and `dispatcher.qnt`, with scenario and
  broken-variant tests. Each module that `quint verify` must instantiate
  has a `*Main` module with the plan bounds and every broken flag off.
- `dispatcher.qnt` instantiates the nine algorithm modules and names
  X-I1 `singleWriterPerTask`, X-I2 `noWorkLost`, X-I3
  `unfinishedNeverLands`, X-I4 `phasePolicyStable`, and X-L1
  `everyTaskProgresses`. Scenario tests cover the X invariants and the
  witnesses X-W1 `transferKeepsWork`, X-W2 `switchKeepsWork`, and X-W3
  `finishedShaLands`. Broken variants cover TWO_WRITERS,
  WRITE_DURING_BARRIER, DROP_WORK, LAND_UNFINISHED, and RESELECT_POLICY.
- Each later module is still self-contained. `choosing.qnt` keeps a local
  claim and a local `admit`. `landing.qnt` keeps its own queue and policy.
  `update.qnt` keeps local task fields. `recovery.qnt` keeps local ND
  waits. `dispatcher.qnt` joins those copies on the overlapping claim,
  transfer, version-switch, and landing actions. Where a plan requires a
  join, the composition now also claims through OC on `pick`, lets only
  the OC holder of `landing` admit, build, and push, and gives a recovery
  session a machine place. Dependabot enqueue still uses the local
  choosing `admit`, and recovery `/retry` still does not call ND
  `agentRetry`. The unused local copies remain inside the independent
  modules.
- Each liveness property names the fairness of the actions that must get
  their turn. Only X-L1 still assumes weak fairness of `step`.
- Quint 0.35.1 typechecked every module and passed `quint test` on every
  `*_test.qnt` file. Random simulation at 100 steps found no invariant
  violation. This machine has Homebrew OpenJDK 21, which is not on
  `PATH` and is not a documented project tool. With that runtime,
  `quint verify` found no invariant violation within 2 or 3 steps.
  TLC proves the liveness properties of the nine modules on small bounds.
  X-L1 is not checked. Apalache's temporal checker is experimental and asks
  for confirmation, so it was not used.
- CI does not check the model since 2026-12-29. `make model` does it by hand:
  it typechecks and tests every module and every `*_test.qnt` file, runs `quint verify` with three steps
  on seven modules, and checks liveness on small bounds.

## Scope

Included:

- The shared part of the model: domain, time, the GitHub, harness, and
  person environment, the failure model, atomicity assumptions, fairness,
  and property names.
- One Quint module for each plan with a Model section, and one composition
  module for properties that cross stages.
- Tests for the scenarios listed in each Model section, and a CI job.

Plans with a Model section:

| Prefix | Plan                                                                       | Module           |
| ------ | -------------------------------------------------------------------------- | ---------------- |
| `SL`   | [Settings layers and service setup](20261222-settings-layers-and-setup.md) | `policy.qnt`     |
| `SW`   | [Safety and work retention](20261223-safety-and-work-retention.md)         | `safety.qnt`     |
| `ND`   | [No dead ends](20261223-no-dead-ends.md)                                   | `retry.qnt`      |
| `OC`   | [Owned claims](20261223-owned-claims.md)                                   | `claims.qnt`     |
| `CW`   | [Choosing work](20261223-choosing-work.md)                                 | `choosing.qnt`   |
| `ML`   | [Machine level](20261223-machine-level.md)                                 | `machine.qnt`    |
| `RL`   | [Review and landing](20261223-review-and-landing.md)                       | `landing.qnt`    |
| `DU`   | [Distribution and updates](20261223-distribution-and-updates.md)           | `update.qnt`     |
| `BR`   | [Blocked recovery skill](20261223-blocked-recovery-skill.md)               | `recovery.qnt`   |
| `X`    | This plan, cross-stage properties                                          | `dispatcher.qnt` |

Left out:

- Tying the model to the code: replaying Quint traces against `decide` and a
  fake GitHub adapter. It gets its own plan once the first stages are built.
  The model saves ITF traces so that plan can start from them.
- Install, CLI, metrics, quality gates, harness adapters, collectors, and
  setup dialogs. They have no concurrency or state machine that a model
  checks better than a test.
- Content: prompts, diffs, logs, CI internals, and the LLM's reasoning.

## Design

### Sources

The model is written from the plans and accepted decisions only, as
[the decision](../decisions/20261224-plans-are-the-specification-for-quint.md)
requires. When the model needs something a plan does not say, it becomes an
open question for the operator. The answer goes into the owning plan first,
then into the model.

### Files

```text
spec/quint/
  policy.qnt  safety.qnt  retry.qnt  claims.qnt  choosing.qnt
  machine.qnt  landing.qnt  update.qnt  recovery.qnt
  dispatcher.qnt     composition and X properties
  tests/<module>_test.qnt         scenarios and the bounds of the module
  tests/<module>_broken_test.qnt  broken variants
  tests/<module>_live.qnt         small bounds for the liveness properties
```

Each module is self-contained: it models only the part of GitHub, the
harness, and people that its plan needs, as environment actions. A shared
module is extracted when a second module needs the same environment, not
before.

Every module follows one pattern:

- One state variable `s` of a record type, updated with `.with`.
- Each action `x` has a pure guard `canX(st, …)`; the action is
  `all { canX(s, …), s' = … }`. Scenarios check refusals with
  `.expect(not(canX(s, …)))`.
- Module constants give the bounds. The test module instantiates them, so
  the same module runs with other bounds.
- A broken variant is a boolean constant that removes one safeguard. The
  broken test module turns it on and expects the invariant to fail.
- A witness `w` has a value `wNever = not(w)`. The witness check expects
  `quint run --invariant=wNever` to find a counterexample.

### Domain

| Term            | Meaning in the model                                                          |
| --------------- | ----------------------------------------------------------------------------- |
| `Instance`      | A dispatcher instance; has a name, a machine, labels, roles                   |
| `Machine`       | A host; has machine files and a clock it shares with its instances            |
| `Task`          | An issue or pull request number; issues and PRs share one numbering           |
| `User`          | A GitHub user; access is `Write`, `Triage`, `Read`, or `None`, and can change |
| `Account`       | The `gh` account; several instances and people may share one                  |
| `Sha`           | An abstract commit. Work is a set of Shas, not file contents                  |
| `Attempt`       | A positive integer per task; a new attempt after an earlier one ended         |
| `Generation`    | A non-negative integer on a claim; grows by one on each committed transfer    |
| `PolicyVersion` | An identifier of one validated pair of `SDLC.md` and `.fedor/`                |
| `Session`       | A harness run; has an id, a task, an attempt, a kind, and a version           |
| `OpId`          | An identifier of one dispatcher write to shared state                         |
| `Phase`         | `plan`, `implement`, `review`, `landing`; a policy is chosen on entry         |

State has three owners, and every Model section says which one holds each
variable:

- **GitHub**: shared by all instances and people.
- **Instance durable**: survives a crash of the service.
- **Instance volatile**: lost on a crash.

Machine files and harness sessions are their own owners.

### Time

`now` is an integer. The environment action `advance` moves it forward.
Durations are constants. Checks use scaled values, for example one hour as
1 and one day as 4, so that "after a day" is reachable in few steps. A
property that mentions a duration uses the constant, not a number.

### Failure model

The environment can do each of these at any step:

- **FM1. Crash.** A service process stops between two atomic steps.
  Instance durable state stays, volatile state is lost. It can restart.
- **FM2. Uncertain request.** A request to GitHub is sent, and later one of
  three things happens: it takes effect and the answer arrives; it does not
  take effect and a definite failure arrives; or the answer never arrives.
  A request without an answer can take effect at any later step, unless it
  is conditional on a value that has changed since (AS2, AS4, AS6).
  [Owned claims](20261223-owned-claims.md#atomic-handover) states when such
  a write counts as settled.
- **FM3. Stale read.** An observation of GitHub can be older than the
  current state. Conditional writes are evaluated against the current
  state.
- **FM4. Unreachable GitHub.** For a period, every request fails without
  effect, and reads fail.
- **FM5. Harness.** A session can end with any outcome, with no outcome, or
  with an invalid one, at any time. It can outlive its service. A machine
  reboot ends every local session.
- **FM6. People.** A person can comment, set or remove labels, edit issue
  text, push, merge, close, reopen, toggle draft, change branch rules, and
  change another user's access, at any time. Access decides what has effect,
  not what a person can try.
- **FM7. Silence.** An instance can stop for any length of time and return.

### Atomicity assumptions

The model assumes these primitives. Each assumption has a plan step that
confirms it on real GitHub or on the machine.

| ID  | Assumption                                                                     | Confirmed by                  |
| --- | ------------------------------------------------------------------------------ | ----------------------------- |
| AS1 | Creating a ref fails when the ref exists                                       | Owned claims, first step      |
| AS2 | Updating a ref with an expected old value fails when it changed                | Owned claims, first step      |
| AS3 | A machine file lock excludes other holders, and a whole-file replace is atomic | No dead ends, lock step       |
| AS4 | A PR merge with an expected head fails when the head differs                   | Review and landing, PR method |
| AS5 | A push to the base branch without force fails when the base moved              | Review and landing, queue     |
| AS6 | A push with an expected remote head fails when that head differs               | Safety and work retention     |

A primitive that is not in this table is modeled as non-atomic: a label
change, a comment, a branch delete, and an issue close are plain writes
under FM2.

### Fairness

Liveness properties hold only under these conditions, and each one says
which it needs:

- **F1.** A service that is up again and again completes a tick again and
  again, also when it crashes in between. An action that such a tick can take
  again and again is taken in the end.
- **F2.** GitHub is reachable infinitely often, also while the service is up,
  and every request sent while it is reachable eventually gets an answer.
- **F3.** A harness launch eventually succeeds, and every session
  eventually ends.
- **F4.** Time advances.

People are never fair: a property never depends on a person acting.

A property assumes fairness of the actions that must get their turn, and names
them. Fairness of the whole step says only that something happens, and is not
enough.

### Property names

- `<Prefix>-I<n>`: an invariant, a property of every reachable state.
  Some invariants read history variables that the model keeps for the
  check, such as the list of applied writes.
- `<Prefix>-L<n>`: a liveness property, with its fairness conditions.
- `<Prefix>-S<n>`: a scenario, one test run that reproduces an acceptance
  item.
- `<Prefix>-W<n>`: a witness, a good state the model must be able to reach,
  so that an invariant is not true only because nothing can happen.

Each Model section gives the Quint name next to the ID. The Quint
definition carries the ID in its doc comment.

### Checks

| Kind      | How it runs                                                             |
| --------- | ----------------------------------------------------------------------- |
| Invariant | `quint run --invariant` for random search, `quint verify` within bounds |
| Liveness  | `quint verify --temporal` within bounds                                 |
| Scenario  | `quint test` on `run` definitions in `tests/`                           |
| Witness   | A check that expects a counterexample to `not <goal>`                   |

`quint verify` needs Apalache, which needs Java. Liveness uses
`quint verify --backend tlc --temporal` on `tests/<module>_live.qnt`. Such a
module leaves out the actions that its properties do not need, and gives a
small budget to what would repeat without an end. `make model` runs `quint verify` only on the
modules that finish within minutes. Simulation
uses 100 steps: shorter runs do not reach a committed transfer.

Default bounds: three tasks, two users (one writer and one with triage
access), retry count 2, and 100 steps. `OC` uses three instances on two
machines, `ML` three instances on one machine with a limit of 2. A Model
section can name other bounds.

### Cross-stage properties

- **X-I1 `singleWriterPerTask`.** At any step at most one pair of instance
  and generation may send a dispatcher write for a task. Combines OC-I2 and
  DU-I2.
- **X-I2 `noWorkLost`.** SW-I4 holds in the composition, including during
  a transfer and a version switch.
- **X-I3 `unfinishedNeverLands`.** No sha that was not marked finished by
  an explicit successful outcome reaches the base branch through the
  dispatcher. Combines SW-I8 and RL-I2.
- **X-I4 `phasePolicyStable`.** A task's phase and its policy version do
  not change through a transfer or a version switch until the next phase
  entry. Combines SL-I1, OC-I11, and DU-I10.
- **X-L1 `everyTaskProgresses`.** Under F1 to F4, every claimed task
  eventually ends, or waits for a person with a visible reason. Combines
  ND-L1, RL-L1, and OC-L2. This is a known limit of the model: it is not
  checked in the composition, which is too large for the checker. The
  properties that it combines hold in their own modules.
- **X-W1 `transferKeepsWork`.** A transfer completes and the task's work
  is still kept.
- **X-W2 `switchKeepsWork`.** A version switch completes and produced work
  is still kept.
- **X-W3 `finishedShaLands`.** A finished sha lands through the dispatcher.

## Steps

- [x] The operator answers the open questions, and the answers go into the
      owning plans.
- [x] Add `claims.qnt`, with claims, the silent instance, and handover.
- [x] Add landing batches and Ingress to `claims.qnt` (OC-I9, OC-I10,
      OC-I13, OC-W2, OC-S10, OC-S13).
- [x] Add `safety.qnt` and `policy.qnt`. They have no dependency on claims.
- [x] Add `retry.qnt`, with the retry rule and the CI classification.
- [x] Add `landing.qnt`, with promotion, the queue, and the PR method.
- [x] Add `choosing.qnt`, `machine.qnt`, `update.qnt`, and `recovery.qnt`.
- [x] Add `dispatcher.qnt` and the X properties.
- [x] For each invariant, keep one broken variant, for example claims
      without AS1, and check that it gives a counterexample.
- [x] Add the formal spec checks, and run both in CI.
- [x] Install Java where the checks run, then add `quint verify` for the
      invariants and the liveness properties. Liveness has its own small
      bounds. X-L1 is not checked in the composition.
- [x] Add `spec/` to the table of places in `AGENTS.md`.

## Acceptance

- [x] Every ID in every Model section has a Quint definition with that name.
- [x] Every scenario passes, and every witness is reachable.
- [x] Every invariant holds within its bounds. Every liveness property holds
      within its bounds under its fairness conditions. The operator accepted one
      exception on 2026-12-28: X-L1 is not checked, as its text says.
- [x] Every invariant has a broken variant that produces a counterexample.
- [x] CI runs the model on a change to `spec/` or `docs/plans/`. Met until
      2026-12-29, when the operator removed the check from CI.
- [x] No state or action in the model is taken from the code without a plan
      that states it.

## Progress

- 2026-12-24: Draft written after the operator chose Quint and said to treat
  the plans as the specification, ignoring the current code. Model sections
  were added to the nine algorithm plans.
- 2026-12-24: Writing the Model sections raised nine questions. The
  operator accepted the proposed answers, and each now stands in its plan:
  - settling an unanswered write, the receiver of a transfer, `ended`
    claim records with the last attempt, and one silence notice in
    [Owned claims](20261223-owned-claims.md);
  - the same failure, and which counts green checks reset, in
    [No dead ends](20261223-no-dead-ends.md);
  - withdrawing a land request in
    [Review and landing](20261223-review-and-landing.md);
  - reuse of the answer about write access in
    [Safety and work retention](20261223-safety-and-work-retention.md);
  - saving work while a label is missing in
    [Settings layers and service setup](20261222-settings-layers-and-setup.md).

  No open questions remain.
- 2026-12-24: The operator asked to write the model from the current plans,
  and work started. `claims.qnt` has the OC invariants except OC-I9, OC-I10,
  and OC-I13, the witness OC-W1, 20 scenarios, and two broken variants
  (settling a write by observation, and a silence notice without a
  conditional update). Simulation at 100 steps found two gaps, now fixed
  in [Owned claims](20261223-owned-claims.md) and in the model: a notice
  was lost when a task was released and claimed again, and a commit to a
  silent receiver was allowed. The second one was already in the plan;
  the model had missed it. Both are now scenarios OC-S15 and OC-S16 and
  acceptance items in that plan. Liveness OC-L1 to OC-L3 is not checked
  yet.
- 2026-12-24: A progress note said Java 21 was installed and `quint verify`
  ran. That note is not current: this machine has no Java runtime, so
  liveness and `quint verify` are not checked here.
- 2026-12-25: Combined the landed modules. `policy.qnt`, `safety.qnt`, and
  `retry.qnt` typecheck and pass `quint test` on Quint 0.35.1. Landing
  batches and Ingress are in `claims.qnt`. Each invariant of the four
  modules has a broken variant. CI typechecks and tests Quint without
  Java. Random simulation at 100 steps found no invariant violation after
  `retry.qnt` restored `person(blocked)` when chat released a task whose
  count had reached the limit. Witnesses ND-W1, ND-W2, and OC-W1 appear
  in that search. SL-W1, SW-W1, SW-W2, and OC-W2 are reached by scenario
  tests. Liveness stays unchecked until Java is available. The plan stays
  in progress.
- 2026-12-25: Combined verification of the second wave. `landing.qnt`,
  `choosing.qnt`, `machine.qnt`, `update.qnt`, and `recovery.qnt`
  typecheck and pass `quint test` on Quint 0.35.1, with a broken variant
  for each invariant. Every Model ID of those plans and of stages 0–2 is
  named in the matching module. CI already typechecks and tests every
  `spec/quint/*.qnt` and `*_test.qnt` file. `dispatcher.qnt` and the X
  properties remain. Independent modules still duplicate local claim,
  policy, retry, and landing state. Java is not installed, so liveness
  and `quint verify` stay unchecked. The plan stays in progress.
- 2026-12-25: Added `dispatcher.qnt`. It instantiates the nine algorithm
  modules and names X-I1 to X-I4 and X-L1. Scenario tests reach the
  witnesses X-W1 to X-W3. Each X invariant has a broken variant.
  Typecheck and `quint test` of every module pass on Quint 0.35.1.
  Random simulation of the composition at 100 steps found no X invariant
  violation. Independent modules still keep their local copies of claim,
  policy, retry, and landing state. Java is not installed, so X-L1 and
  the other liveness properties stay unchecked, and `quint verify` is
  not in CI. The plan stays in progress.
- 2026-12-25: Combined verification of the third wave. Quint 0.35.1
  typechecked every `spec/quint/*.qnt` and `spec/quint/tests/*.qnt` file
  and passed `quint test` on every `*_test.qnt`, including dispatcher.
  Every Model ID and Quint name from the formal-model plan and the child
  plans with Model sections is present. Java is still missing, so
  liveness and `quint verify` stay unchecked. The plan stays in progress.
- 2026-12-25: Used the Homebrew OpenJDK 21 already on this machine.
  `/usr/bin/java` is only the macOS stub; the runtime is not on `PATH`
  and is not named in the Development tools. Added `*Main` modules so
  `quint verify` can bind the plan bounds. Encoded weak fairness of
  `step` on every liveness property. Tightened composition where a plan
  required a join: choosing `pick` claims through OC, landing writes
  wait for the OC holder of `landing`, and recovery `trigger` takes a
  machine place. Quint 0.35.1 typechecked every module and passed
  `quint test`. Random simulation at 100 steps found no invariant
  violation. `quint verify` found no invariant violation at 2 or 3
  steps. TLC liveness checks did not finish, including X-L1. Java is
  not a documented CI tool, so CI still typechecks and tests Quint
  without `quint verify`. The plan stays in progress.
- 2026-12-25: Combined verification of the fourth wave. Quint 0.35.1
  typechecked every `spec/quint/*.qnt` and `spec/quint/tests/*.qnt` file
  and passed `quint test` on every `*_test.qnt`. Homebrew OpenJDK 21 is
  present locally and is not a documented project or CI tool. A short
  `quint verify` of `policyMain` at 2 steps found no invariant violation.
  TLC liveness was not re-run and is not claimed. Java stays out of CI.
  The plan stays in progress.
- 2026-12-26: `abort` in `claims.qnt` no longer asks for empty `ops`, as
  [Owned claims](20261223-owned-claims.md) now says. The tests of the claims and
  dispatcher modules passed, and four random runs of 1500 traces and 40 steps
  found no violation of the claims invariants. `quint verify` was not run
  again. Java in CI and the liveness checks stay open.
- 2026-12-27: Ran `quint verify` again with the local Java 21, for every
  invariant and every trace of three steps. No violation in `policy`, `safety`,
  `retry`, `machine`, `recovery`, `update`, `landing`, and `claims`. `choosing`
  and `dispatcher` did not finish in ten minutes. All scenario tests and broken
  variants pass. CI has a job for the seven quick modules; it has not run on
  GitHub yet. Every state variable of the model has its name in a plan. Many
  actions describe the outside world and have no name there, so the last
  acceptance item waits for a reader. Liveness was not checked again.
- 2026-12-27: `choosing` and `dispatcher` pass `quint verify` for every trace of
  two steps. The liveness properties assume too little fairness and have
  counterexamples as they are written, so the plan stays open. See G7 in
  `docs/gaps.md`.
- 2026-12-27: Every liveness property except X-L1 now assumes fairness of the
  actions that must get their turn, and holds in all states of the small bounds
  in `tests/<module>_live.qnt`: 21 properties of nine modules. Earlier versions
  of nine of them gave counterexamples. `transactionEnds`, `baseRepairResumes`,
  and the two of `machine` together fail without fairness, as they should. The
  others were not tried without it. The work found three gaps in the plans or
  the model, now fixed there: a silent instance could claim before it renewed its
  record, a landing task that no longer met the admission could hold the queue,
  and tasks that passed alone after a split were lost from the queue. The first
  one was also a gap in the program. X-L1 needs the whole composition, which is
  too large for this check; the properties it combines hold in their modules.
  CI has a step for liveness, which has not run on GitHub yet. The plan stays
  open for X-L1, for a reader of the last acceptance item, and for CI.
- 2026-12-27: Read every action that no plan names, about 225 of 455, beside the
  plan of its module. They are the outside world, single steps of an action that
  the plan describes as one, choices that join other actions, or the broken
  variants. One contradicted its plan: `publishPr` of `choosing` opened a pull
  request that was ready at once when CI was on. A task is published as a draft
  and promoted later, so the model now does the same. One is wider than its plan:
  `checkpointSilent` accepts an owner that is down before it counts as silent.
  The invariants hold there too, so the narrower case is covered. The reader was
  an agent. Liveness passed on GitHub in run 52130342524. Open: X-L1 only.
- 2026-12-28: The operator accepted X-L1 as a known limit instead of a smaller
  composition made for it. No check was added for this. Every other acceptance
  item was checked before, so the plan is done.
- 2026-12-29: The operator removed the model from CI, which now tests only the
  program. The same checks moved to `spec/quint/check.sh`, started by
  `make model`.

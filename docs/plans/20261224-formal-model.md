---
title: Formal model of the dispatcher
summary: A Quint model, written from the plans alone, checks the invariants and liveness properties that the algorithm plans name in their Model sections.
status: in_progress
updated: 2026-12-24
requires: []
decisions:
  - 20261224-plans-are-the-specification-for-quint.md
  - 20261222-dispatcher-purpose.md
---

# Formal model of the dispatcher

## Goal

The algorithm described by the plans is checked before and while it is
built. A Quint model explores crashes, lost responses, silent instances,
and races between people and dispatchers, and finds a counterexample when a
plan allows a bad state. Each property has a name that the plan, the model,
and later tests share.

## Current state

Checked on 2026-12-24 by reading `docs/plans/` and `docs/decisions/`.

- There is no formal model and no `spec/` directory.
- The plans state properties in prose. Acceptance lists mix properties that
  a model can check, such as "concurrent transfers produce one owner", with
  integration checks, such as "works on macOS and Linux".
- No plan names its failure model. Several rely on an unstated one, for
  example "a stale observation or a timeout by itself does not prove that a
  write did not happen".
- No plan states fairness, so "every wait ends" has no precise meaning.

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

- **F1.** A service that is up takes a tick infinitely often.
- **F2.** GitHub is reachable infinitely often, and every request sent
  while it is reachable eventually gets an answer.
- **F3.** A harness launch eventually succeeds, and every session
  eventually ends.
- **F4.** Time advances.

People are never fair: a property never depends on a person acting.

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

`quint verify` needs Apalache, which needs Java. Until Java is available
where the checks run, invariants are checked by random simulation only and
liveness is not checked. Simulation uses 100 steps: shorter runs do not
reach a committed transfer.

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
  ND-L1, RL-L1, and OC-L2.

## Steps

- [x] The operator answers the open questions, and the answers go into the
      owning plans.
- [x] Add `claims.qnt`, with claims, the silent instance, and handover.
      Landing batches and Ingress are not in it yet.
- [ ] Add landing batches and Ingress to `claims.qnt` (OC-I9, OC-I10,
      OC-I13, OC-W2, OC-S10, OC-S13).
- [ ] Add `safety.qnt` and `policy.qnt`. They have no dependency on claims.
- [ ] Add `retry.qnt`, with the retry rule and the CI classification.
- [ ] Add `landing.qnt`, with promotion, the queue, and the PR method.
- [ ] Add `choosing.qnt`, `machine.qnt`, `update.qnt`, and `recovery.qnt`.
- [ ] Add `dispatcher.qnt` and the X properties.
- [ ] For each invariant, keep one broken variant, for example claims
      without AS1, and check that it gives a counterexample.
- [x] Add `npm run spec:test` and `npm run spec:run`, and run both in CI.
- [ ] Install Java where the checks run, then add `quint verify` for the
      invariants and the liveness properties within the default bounds.
- [x] Add `spec/` to the table of places in `AGENTS.md`.

## Acceptance

- [ ] Every ID in every Model section has a Quint definition with that name.
- [ ] Every scenario passes, and every witness is reachable.
- [ ] Every invariant holds within its bounds. Every liveness property holds
      within its bounds under its fairness conditions.
- [ ] Every invariant has a broken variant that produces a counterexample.
- [ ] CI runs the model on a change to `spec/` or `docs/plans/`.
- [ ] No state or action in the model is taken from the code without a plan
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
- 2026-12-24: Java 21 is installed on the operator's machine, and
  `quint verify` runs. All OC invariants hold at depth 6, which takes about
  13 minutes. That is too slow for CI, so `verify` needs smaller bounds or
  an inductive invariant before CI runs it.

---
title: Plans are the specification for a Quint model
summary: The dispatcher algorithm is modeled in Quint from the plans and accepted decisions alone; each algorithm plan carries a Model section with named state, actions, invariants, liveness properties, and scenarios that the Quint model must define under the same names.
status: accepted
kind: technical
updated: 2026-12-24
---

# Plans are the specification for a Quint model

## Context

The operator wants formal tests of the dispatcher algorithm. The approved
plans already state many properties in prose: one owner per claim, no
write by a stale owner, bounded retries, no lost work, no draft landing.
They do not name state, actions, failure assumptions, or fairness, so a
model cannot be written from them without guessing.

Much of the current code predates the plans and does not follow them. A
model taken from the code would check the old behavior.

## Decision

1. The formal model of the dispatcher algorithm is written in Quint.
2. The model is derived from the plans in `docs/plans/` and the accepted
   decisions only. Current code is not a source for the model.
3. A plan that describes dispatcher behavior carries a `## Model` section,
   in the format of [docs/plans/README.md](../plans/README.md#model-section).
   It names state, actions, environment assumptions, invariants, liveness
   properties, and scenarios, each with a stable ID.
4. Every ID in a Model section has a Quint definition with the same name.
   A plan change that changes behavior changes its Model section in the same
   pull request.
5. The model does not settle an ambiguity by itself. An ambiguity becomes an
   open question for the operator, and the plan is changed first.

## Alternatives

- TLA+ or PlusCal. Equivalent power; Quint has a syntax closer to the
  TypeScript of this repository and emits traces in a JSON format (ITF)
  that later tests can replay.
- P. Closer to event-driven code, smaller ecosystem.
- Property-based tests of the code only. They check the code against
  itself and cannot explore crashes and races across instances.
- A model derived from the current code. It would freeze behavior that the
  plans replace.

## Consequences

- Algorithm plans gain a Model section. Plans for install, CLI, metrics,
  and quality gates do not need one.
- The layout of the Quint files, the shared failure model, and the CI job
  are defined in [Formal model](../plans/20261224-formal-model.md).
- How Quint traces are tied to tests of the code is a separate decision and
  plan.
- No code follows the model yet.

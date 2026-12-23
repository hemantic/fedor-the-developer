---
title: CI failures need evidence before they are assigned
summary: Compare the exact candidate and comparable base runs, keep uncertain failures explicit, and distinguish batch interactions from failures of individual tasks.
status: accepted
kind: architecture
updated: 2026-12-23
---

# CI failures need evidence before they are assigned

## Context

The roadmap inferred that the base branch was broken if the same check
failed in every part of a split batch. This can be wrong even if the check
name is the same. The operator asked for more detailed diagnosis.

## Decision

- Keep the candidate and tested base SHAs, run and attempt IDs, check
  identity, outcome, and a link to the evidence used for the diagnosis.
  Stale or unrelated checks do not prove readiness or blame.
- Distinguish missing or stalled execution, confirmed infrastructure
  failure, confirmed base failure, a failure specific to the candidate,
  a batch interaction, and an unresolved cause. Use comparable runs and
  explicit evidence. A cancellation or a matching check name alone does
  not establish a cause, and all parts failing is not proof against base.
- Retry or route the task according to the diagnosis. If evidence is
  incomplete, gather it within the configured retry limits and expose
  the unresolved cause rather than guessing or silently waiting.
- The core does not recognize specific languages or linters by log words.
  An agent may inspect the relevant logs and explain a failure; the
  dispatcher retains the check and commit evidence for its decision.

## Alternatives

- Classify every otherwise unexplained failure as the task's own.
- Treat the same named failure in all parts of a batch as a broken base.

## Consequences

The [retry plan](../plans/20261223-no-dead-ends.md) owns single-run evidence
and retry routing. The [landing plan](../plans/20261223-review-and-landing.md)
owns batch diagnosis and advancing only verified candidates.

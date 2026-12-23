---
title: Minimal first start without labels or CI
summary: An explicit minimal setup starts with one pass over open, eligible, unlinked issues; CI and automatic landing remain off.
status: accepted
kind: product
updated: 2026-12-23
supersedes: 20261223-ci-off-by-default-and-required-labels.md
---

# Minimal first start without labels or CI

## Context

The earlier decision allowed an operator to decline labels and CI, but
required a separate start command for every ticket without labels. The
operator wants a minimal first run that can produce useful work without
that ceremony.

## Decision

1. If a repository writer explicitly chooses minimal setup by declining
   the basic labels and CI configuration, their choice authorizes one
   initial backlog pass. Merely encountering absent labels or CI does not
   authorize it. This choice does not override existing repository rules.
   In other label-free use, and after the initial pass, work starts on
   command unless a separately configured start rule applies.
2. The pass looks at issues open at initial startup and considers the
   oldest first. Start only eligible issues without an existing claim or
   linked branch or PR. Keep normal assignment, dependency, and capacity
   limits. Record progress, recheck eligibility before taking a ticket,
   and do not duplicate work when the service or setup restarts.
3. Use the usual branch, worktree, harness, and PR flow for each selected
   issue. Publish unfinished work as a draft. Do not create labels or a CI
   workflow in this mode. Nothing waits on CI through the dispatcher,
   nothing lands automatically or by dispatcher command with CI off, and a
   human merge completes the attempt.
4. Outside that first-run exception, CI is still off by default and enabled
   explicitly in repository settings. Setup offers to map or create labels.
   If configured labels disappear later, stop advancing tasks and report it;
   never treat disappearance as opt-in to a backlog pass.

## Alternatives

- Require an individual start command even during the opted-in first run.
- Automatically claim every open issue whenever labels are absent.

## Consequences

- Setup records the explicit choice. [Choosing work](../plans/20261223-choosing-work.md)
  owns the resumable pass and existing-work checks.
- Existing installations get explicit CI settings before the default changes.
  The service verifies configured labels; setup creates them only when chosen.
- Turning off CI also turns off CI-based repairs, the merge queue, and
  CI-based collection. Local project checks remain separate.

---
title: The formal model is checked by hand, not in CI
summary: CI on GitHub tests only the program; the Quint model is checked with `make model` after a change to it, and no pull request waits for it.
status: accepted
kind: technical
updated: 2026-12-29
---

# The formal model is checked by hand, not in CI

## Context

The Quint job took about 30 minutes on every pull request, while the tests of
the program took about 4. It checks the model and not the program, so most
pull requests waited for a result that they could not change.

## Decision

1. CI on GitHub checks the program only: format, lint, build, unit tests,
   end-to-end tests, and coverage.
2. The model stays in `spec/quint/`. `make model` runs the checks that CI ran.
3. Whoever changes `spec/quint/` runs `make model` and reports the result in the
   pull request.

## Alternatives

- Run the Quint job only when `spec/` changes. The operator chose to remove it.

## Consequences

- A broken model can reach `main` unnoticed if nobody runs `make model`.
- [Plans are the specification for a Quint model](20261224-plans-are-the-specification-for-quint.md)
  still binds. Only the CI job that it mentions is gone.

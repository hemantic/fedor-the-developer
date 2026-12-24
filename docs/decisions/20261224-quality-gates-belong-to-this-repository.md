---
title: Quality gates belong to this repository
summary: DRY, KISS, typing, tests, lint, format, hooks, and CI apply to this dispatcher repository; they are not imposed on a consumer repository, whose own commands and CI remain the only quality contract the dispatcher sees.
status: accepted
kind: architecture
updated: 2026-12-24
---

# Quality gates belong to this repository

## Context

The operator asked to add quality rules and control systems: DRY and KISS,
few external dependencies with a committed lock file, low cyclomatic
complexity, replaceable modules with a fixed API, pure functions where
possible, unit tests and coverage that must not fall, a linter and formatter
that do not conflict, typed code, CLI help, a pre-commit hook, and GitHub CI
on push.

[Tools and deployment belong to the repository](20261223-tools-and-deployment-belong-to-the-repository.md)
already says the dispatcher names no language, linter, or framework of a
consumer repository. It runs the commands that repository names and reads CI.

This repository is itself a Node project. Its own quality rules can live here
without teaching the dispatcher about Pint, PHPStan, ESLint, Biome, or any
other consumer tool.

On 2026-12-24 the operator confirmed that these gates are only for this
repository. Consumer applications keep their own checks.

## Decision

1. The quality rules and gates in this decision apply to **this** repository:
   `packages/`, root scripts, GitHub workflows, and the documents that tell
   agents how to change this code.
2. A consumer repository keeps its own linter, formatter, tests, coverage,
   hooks, and CI. The dispatcher still learns those only as named commands
   and CI results.
3. `defaults/prompts/base-agents.md` may tell a slot to run the target
   repository's documented format, lint, and test commands. It must not name
   this repository's ESLint, Biome, TypeScript, or coverage tools as the
   target's tools.

## Alternatives

- Put the same ESLint, Biome, and coverage gates into every consumer
  repository through dispatcher defaults. That would reintroduce stack
  knowledge the accepted tools decision removed.
- Leave this repository without its own gates and rely only on review. The
  current `main` is already red on format, and there is no coverage ratchet.

## Consequences

- Work on these gates edits this repository's scripts, hooks, CI, and agent
  instructions. It does not add a quality collector that measures a consumer
  tree.
- The leftover PHP quality collector in `packages/intake/lib/quality.js`
  stays under [Clean boundaries](../plans/20261223-clean-boundaries.md).

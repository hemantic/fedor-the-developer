---
title: Previous implementation removed
summary: The previous dispatcher implementation, its tests, and its tooling are removed; documentation, formal specs, plans, decisions, and prompts stay, and later code starts from those documents.
status: accepted
kind: technical
updated: 2026-12-24
---

# Previous implementation removed

## Context

On 2026-12-24 this repository still ran a dispatcher implementation with
its own tests, quality tools, install scripts, and CI checks.

The same day the operator asked to delete that application code.
Documentation, formal specs, plans, decisions, and prompts were to stay
in place. The operator confirmed the deletion in the main checkout.

## Decision

1. The previous implementation is gone: application sources, tests,
   dependency manifests, quality-tool configs, install scripts, and the
   CI workflow that ran those checks.
2. These stay: `README.md`, `AGENTS.md`, `SKILL.md`, `docs/`, `skills/`,
   `spec/`, `defaults/` including `defaults/prompts/`, and `templates/`.
3. Later dispatcher code is written from the remaining documents, plans,
   decisions, and formal specs. It does not restore the deleted tree as
   the starting point.

## Alternatives

- Keep the old sources and rewrite them in place. The operator chose to
  delete the current code instead.
- Delete only the sources and keep the old manifests, install scripts,
  and CI. The operator asked to remove the implementation and its
  tooling as well.

## Consequences

- A checkout no longer installs, tests, or runs the dispatcher.
- Formal specs remain. The old commands that ran them went with the
  implementation tooling.
- Living documentation no longer names the deleted entry points.
- Plans and decisions state principles, not the deleted stack. See
  [Plans and decisions state principles](20261224-plans-and-decisions-state-principles.md).

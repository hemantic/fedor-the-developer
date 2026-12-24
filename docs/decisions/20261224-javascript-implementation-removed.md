---
title: JavaScript implementation removed
summary: The current JavaScript dispatcher, its packages, JS tests, and JS tooling are removed; documentation, Quint spec tests, plans, decisions, and prompts stay, and later code starts from those documents.
status: accepted
kind: technical
updated: 2026-12-24
---

# JavaScript implementation removed

## Context

On 2026-12-24 this repository still ran a JavaScript dispatcher:
`packages/core`, `packages/dispatch`, and `packages/intake`, with
`node --test` tests, ESLint, Prettier, `tsc` checkJs, npm workspaces, a
Makefile, `scripts/dispatch-launch.sh`, and GitHub CI that installed Node
and ran lint, typecheck, test, and format.

The same day the operator asked to delete that JavaScript application
code. Documentation, Quint spec tests, plans, decisions, and prompts were
to stay in place. The operator confirmed the deletion in the main
checkout: remove the whole `packages/` tree, the root JS toolchain
including `package.json`, the Makefile, `scripts/`, and the JS CI
workflow.

## Decision

1. The JavaScript implementation is gone: `packages/`, JS tests, root
   `package.json` and lockfile, ESLint, Prettier, TypeScript configs,
   `node_modules`, the Makefile, `scripts/`, and the GitHub workflow that
   ran the JS checks.
2. These stay: `README.md`, `AGENTS.md`, `SKILL.md`, `docs/`, `skills/`,
   `spec/quint/`, `defaults/` including `defaults/prompts/`, and
   `templates/`.
3. Later dispatcher code is written from the remaining documents, plans,
   decisions, and Quint specs. It does not restore the deleted JavaScript
   tree as the starting point.

## Alternatives

- Keep the JavaScript sources and rewrite them file by file to
  TypeScript, as the quality-gates plan described. The operator chose to
  delete the current JS code instead.
- Delete only `.js` sources and keep package manifests, the Makefile, and
  CI. The operator asked to remove the packages and the JS tooling as
  well.

## Consequences

- A checkout no longer installs, tests, or runs the dispatcher. `npm
  install`, `npm test`, `make dispatch-install`, and
  `node packages/dispatch/cli.js` have nothing to run.
- Quint files under `spec/quint/` remain. The old `npm run spec:test` and
  `npm run spec:run` scripts went with `package.json`.
- [Sources move to TypeScript](20261224-sources-move-to-typescript.md),
  [TypeScript emits to dist](20261224-typescript-emits-to-dist.md), and
  [Repository quality gates](../plans/20261224-repository-quality-gates.md)
  still describe a rewrite of the deleted JavaScript tree. Later work
  follows this decision for what is in the tree now; those documents need
  an update before they can direct a new implementation.
- `README.md`, `AGENTS.md`, skills, and package-era command examples still
  name the deleted JS entry points. They were left in place at the
  operator's request.

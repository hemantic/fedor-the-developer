---
title: TypeScript emits to dist
summary: TypeScript in this repository compiles to dist/; Node runs the emitted JavaScript; a checkout, CI, and an installed release all run that build, not the .ts sources.
status: accepted
kind: technical
updated: 2026-12-24
---

# TypeScript emits to dist

## Context

[Sources move to TypeScript](20261224-sources-move-to-typescript.md) left
open how Node would run the new sources. On 2026-12-24 the runtime loaded
`.js` directly. There was no emit step. `.gitignore` already ignored
`dist/`. CLI entry points, launchd and systemd units, and skills named
`packages/dispatch/cli.js` and `packages/intake/cli.js`.

The same day the operator chose to compile TypeScript to `dist/`.

[Minimal self-contained runtime](20261223-minimal-self-contained-runtime.md)
requires an installed version to carry its own Node runtime and
dependencies. The emitted JavaScript is what that runtime executes.

## Decision

1. `tsc` emits JavaScript to `dist/`. Node runs those emitted files.
2. A development checkout, CI, and an installed release run the build.
   They do not execute `.ts` sources, and they do not use a TypeScript
   loader.
3. `dist/` stays a build artifact. It is not committed. The release
   archive ships the emitted files.
4. Package `exports`, `bin`, service units, and documented CLI paths point
   at the emitted files after the rewrite.
5. Tests and coverage run against the emitted JavaScript, so CI checks
   what the runtime loads.

## Alternatives

- Run `.ts` with Node's built-in TypeScript support. Fewer moving parts
  in development, but the installed runtime would depend on that Node
  feature, and the operator chose emit.
- Run sources through `tsx` or another loader. That adds a runtime
  dependency the installed dispatcher does not need.

## Consequences

- `npm run build` becomes a required step before start, test, and pack.
- CI gains a build step. Typecheck can stay `tsc --noEmit` or be the
  emit itself; either way the emitted tree must exist before tests run.
- Current commands such as `node packages/dispatch/cli.js` change to the
  emitted path. Docs and skills that still name the `.js` sources are
  updated with the rewrite.
- Point 5 of [Sources move to TypeScript](20261224-sources-move-to-typescript.md)
  is settled by this decision.

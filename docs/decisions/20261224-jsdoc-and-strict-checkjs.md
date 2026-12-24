---
title: JSDoc and strict checkJs
summary: This repository stays on JavaScript with JSDoc; package tsconfigs use strict checkJs and noImplicitAny; a later move of sources to .ts is a separate decision.
status: rejected
kind: technical
updated: 2026-12-24
---

# JSDoc and strict checkJs

## Context

The operator asked that the code be typed.

The sources are JavaScript modules. Types live in JSDoc. `tsconfig.base.json`
sets `"strict": true`. Each package overrides that with `"strict": false` and
`"noImplicitAny": false`, and runs `tsc` with `allowJs` and `checkJs`. There
is one hand-written `.d.ts` for `@cursor/sdk`. There are no `.ts` sources.

Rewriting 97 files to TypeScript would mix a typing project with the rest of
the quality work.

On 2026-12-24 the operator declined staying on JavaScript with JSDoc and
chose to rewrite the sources to TypeScript. See
[Sources move to TypeScript](20261224-sources-move-to-typescript.md).

## Decision

1. Sources stay `.js` with JSDoc for this plan.
2. Package `tsconfig.json` files stop turning strictness off. `checkJs` runs
   with `strict` and `noImplicitAny`.
3. `npm run typecheck` is the type gate in the pre-commit hook and in CI.
4. Moving sources to `.ts` needs a new decision.

## Alternatives

- Convert the packages to TypeScript now. Stronger editor support, but a
  large mechanical change on top of lint, hooks, and coverage.
- Leave `strict: false`. Then "typed" means only that `tsc` is invoked.

## Consequences

- This proposal was not adopted. Later work follows
  [Sources move to TypeScript](20261224-sources-move-to-typescript.md).

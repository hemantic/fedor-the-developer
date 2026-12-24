---
title: Sources move to TypeScript
summary: This repository rewrites its JavaScript sources to TypeScript; typecheck runs on the TypeScript sources with strict mode; JavaScript with JSDoc is not the long-term form of this code.
status: accepted
kind: technical
updated: 2026-12-24
---

# Sources move to TypeScript

## Context

The operator asked that the code be typed.

On 2026-12-24 the sources were JavaScript modules. Types lived in JSDoc.
`tsconfig.base.json` set `"strict": true`. Each package overrode that with
`"strict": false` and `"noImplicitAny": false`. There was one hand-written
`.d.ts` for `@cursor/sdk`. There were no `.ts` sources. The runtime loaded
`.js` directly: `node packages/dispatch/cli.js`. There was no emit step.

The same day the operator chose to rewrite the sources to TypeScript, rather
than keep JavaScript with JSDoc and strict `checkJs`.

## Decision

1. The sources of this repository move from `.js` with JSDoc to TypeScript.
2. `npm run typecheck` checks those TypeScript sources with `strict` on.
   Package tsconfigs do not turn `strict` or `noImplicitAny` off.
3. Typecheck is a gate in the pre-commit hook and in CI.
4. JavaScript with JSDoc is a transitional state during the rewrite. New
   code after the rewrite is TypeScript.
5. How Node runs the TypeScript, whether by emit or by Node's own TypeScript
   support, is chosen in the quality-gates plan before that rewrite starts.
   The choice must keep a checkout runnable and must not add a runtime
   dependency the installed dispatcher cannot carry.

## Alternatives

- Stay on JavaScript with JSDoc and strict `checkJs`. Less mechanical
  change, weaker types in comments. The operator declined this.
- Leave `strict: false`. Then "typed" means only that `tsc` is invoked.
- Move only new files to TypeScript and leave the old `.js` indefinitely.
  The operator asked to rewrite to TypeScript.

## Consequences

- 97 source files and their tests are in scope for the rewrite, unless a
  later plan step names a smaller first slice that still leaves typecheck
  green.
- Imports, package `exports`, CLI entry points, ESLint file globs, Biome
  format globs, and `node --test` paths change with the file extension.
- `@cursor/sdk` still needs real types or a typed local stub. The current
  `any` stub does not meet this decision.
- [JSDoc and strict checkJs](20261224-jsdoc-and-strict-checkjs.md) was
  rejected.

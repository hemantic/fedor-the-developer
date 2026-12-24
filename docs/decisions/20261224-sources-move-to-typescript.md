---
title: Sources are typed
summary: The sources of this repository are typed; typecheck runs on those sources with strict checking; types that live only in comments are not the long-term form of this code.
status: accepted
kind: technical
updated: 2026-12-24
---

# Sources are typed

## Context

The operator asked that the code be typed.

On 2026-12-24 the previous sources kept types in comments. Strict checking
was not enforced. The runtime loaded those sources directly. There was no
build step.

The same day the operator chose typed sources with strict checking, rather
than keeping types only in comments.

## Decision

1. The sources of this repository are typed in the language itself.
2. Typecheck checks those sources with strict checking on. Packages do
   not turn strictness or implicit-any checks off.
3. Typecheck is a gate in the pre-commit hook and in CI.
4. Types that live only in comments are a transitional state. New code
   after the rewrite is typed in the sources.
5. How the runtime loads the typed sources, whether by a build or by the
   runtime's own support, is chosen before that rewrite starts. The
   choice must keep a checkout runnable and must not add a runtime
   dependency the installed dispatcher cannot carry.

## Alternatives

- Keep types only in comments and turn strict checking on. Less
  mechanical change, weaker types. The operator declined this.
- Leave strict checking off. Then "typed" means only that a checker is
  invoked.
- Type only new files and leave the old sources untyped indefinitely.
  The operator asked for typed sources.

## Consequences

- Sources and their tests are in scope for the typing work, unless a
  later plan step names a smaller first slice that still leaves typecheck
  green.
- Imports, public entry points, lint globs, format globs, and test paths
  change with the source form.
- External harness libraries still need real types or a typed local stub.
  An untyped stub does not meet this decision.

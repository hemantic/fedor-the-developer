---
title: Sources build to a runnable artifact
summary: Typed sources in this repository compile to a build artifact; the runtime runs that build; a checkout, CI, and an installed release all run the build, not the sources.
status: accepted
kind: technical
updated: 2026-12-24
---

# Sources build to a runnable artifact

## Context

[Sources are typed](20261224-sources-move-to-typescript.md) left open how
the runtime would load the new sources. On 2026-12-24 the previous runtime
loaded sources directly. There was no build step. CLI entry points,
service units, and skills named those sources.

The same day the operator chose to compile sources to a build artifact.

[Minimal self-contained runtime](20261223-minimal-self-contained-runtime.md)
requires an installed version to carry its own runtime and dependencies.
The build is what that runtime executes.

## Decision

1. The sources compile to a build artifact. The runtime runs that build.
2. A development checkout, CI, and an installed release run the build.
   They do not execute the sources directly, and they do not use a source
   loader.
3. The build stays an artifact. It is not committed. The release archive
   ships the built files.
4. Public entry points, service units, and documented command paths point
   at the built files after the rewrite.
5. Tests and coverage run against the build, so CI checks what the
   runtime loads.

## Alternatives

- Run sources with the runtime's built-in support for typed sources.
  Fewer moving parts in development, but the installed runtime would
  depend on that feature, and the operator chose a build.
- Run sources through a loader. That adds a runtime dependency the
  installed dispatcher does not need.

## Consequences

- A build becomes a required step before start, test, and pack.
- CI gains a build step. Typecheck can stay a separate check or be the
  build itself; either way the built tree must exist before tests run.
- Documented commands change to the built path. Docs and skills that
  still name the sources are updated with the rewrite.
- Point 5 of [Sources are typed](20261224-sources-move-to-typescript.md)
  is settled by this decision.

---
title: The build is what runs
summary: Sources compile to a build artifact that a checkout, CI, and a release run; unit tests may use the test build of the toolchain, and end-to-end tests in CI run the same artifact that a release ships.
status: accepted
kind: technical
updated: 2026-12-25
supersedes: 20261224-typescript-emits-to-dist.md
---

# The build is what runs

## Context

[Sources are typed](20261224-sources-move-to-typescript.md) left open how
the typed sources run. On 2026-12-24 the operator chose a build artifact,
and required that all tests and coverage run against it.

Some toolchains compile a separate program for unit tests and cannot run
them against the released artifact. On 2026-12-25 the operator agreed that
unit tests may use that program, while end-to-end tests check the artifact
itself.

## Decision

1. The sources compile to a build artifact. A development checkout, CI, and
   an installed release run that artifact. They do not execute the sources
   directly, and they do not use a source loader.
2. The artifact is not committed. The release archive ships it.
3. Entry points, service units, and documented command paths point at the
   artifact.
4. Unit tests and coverage may run in the test program that the toolchain
   compiles from the same sources.
5. CI also runs end-to-end tests against the artifact that a release would
   ship, so that CI checks what a machine runs.
6. An executable that contains its own runtime meets the self-contained
   install of
   [Minimal self-contained runtime](20261223-minimal-self-contained-runtime.md).
   "The bundled runtime" in the plans then means that executable.

## Alternatives

- Run every test against the released artifact. Toolchains with a separate
  test program cannot do this for unit tests.
- Run only unit tests. A fault in the packaging or in the entry point would
  reach a release.
- Run the sources through a loader. The installed dispatcher does not need
  one.

## Consequences

- A build is a required step before start, end-to-end tests, and pack.
- CI needs an end-to-end suite that starts the artifact as a program, with
  fake programs in place of `gh` and the harness.
- Point 5 of [Sources are typed](20261224-sources-move-to-typescript.md) is
  settled by this decision.

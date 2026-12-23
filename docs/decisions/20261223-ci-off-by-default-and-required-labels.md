---
title: CI is off by default, and missing labels stop the service
summary: Without CI settings the whole CI block is off, and a service whose configured labels disappear stops and tells the operator instead of recreating them.
status: superseded
kind: product
updated: 2026-12-23
superseded_by: 20261223-minimal-first-start-without-labels-or-ci.md
---

# CI is off by default, and missing labels stop the service

## Context

Setup treats CI and labels as desirable, so an operator can decline them. A
default setting cannot stand in for CI, and without labels the dispatcher cannot
find or mark work. The operator settled both on 2026-12-23.

## Decision

1. The default configuration has the whole CI block turned off. A repository
   turns it on through its settings.
2. Setup looks for a suitable set of labels in the repository and maps them. It
   offers to create the missing ones.
3. If the operator declines labels altogether, the service takes only tickets that
   are started by command.
4. If configured labels disappear while the service runs, it stops and tells the
   operator.

## Alternatives

- Running tests locally as a replacement for CI. Not adopted. Local commands
  remain a separate setting.
- Recreating missing labels automatically, as the code does today. That hides a
  change someone made to the process.

## Consequences

- Everything that depends on CI is off with it: waiting for checks, sessions that
  fix CI, the merge queue, the pause after an outside change to `main`, the
  release request, and the quality collector.
- With CI off, a finished task becomes a pull request in review, and a person
  merges it on GitHub. See
  [landing needs CI](20261223-landing-needs-ci-and-release-belongs-to-ci.md).
- `defaults/state-machine.json` and the code assume a `Quality` workflow today.
  Existing installations must get explicit CI settings before the default changes.
- Label creation moves from the daemon (`ensureDispatchLabels`) to setup. The
  service only verifies.

---
title: Coverage must not fall
summary: Unit tests run with the runtime's built-in coverage; CI fails when line, branch, or function coverage falls below the committed baseline; new exported functions need tests in the same change; the pre-commit hook does not run coverage.
status: accepted
kind: technical
updated: 2026-12-24
---

# Coverage must not fall

## Context

The operator asked that every function be covered by unit tests, and that a
system track coverage and stop it from falling.

On 2026-12-24 the previous repository had sources and tests, but many
sources had no sibling test. There was no coverage script and no baseline.
The runtime could report coverage without another package.

A demand that every existing function, including private helpers in the
largest modules, reach 100% in one change would dominate other work.
On 2026-12-24 the operator chose a ratchet, and chose to run coverage in CI
only.

## Decision

1. Coverage is measured with the runtime's built-in test coverage. No
   extra coverage package is added for this.
2. CI fails when line, branch, or function coverage of the sources falls
   below the committed baseline.
3. The baseline is raised when coverage rises. It is not lowered to make a
   red build green.
4. A new exported function is landed with unit tests in the same change.
   Private helpers are covered through the exported functions that call
   them, unless the helper has its own branching that those tests miss.
5. Closing the current gaps is planned work. Existing code is not required
   to reach 100% before any other change.
6. The pre-commit hook does not run coverage. Coverage is a CI gate.

## Alternatives

- Require 100% function coverage immediately. Honest, but it blocks other
  dispatcher work until dozens of I/O modules are rewritten for testability.
- Add a separate coverage package. Extra dependencies for a report the
  runtime already prints.
- Track coverage only as a comment, with no CI fail. Then it can fall
  unnoticed.
- Run coverage in the pre-commit hook as well. The operator left coverage
  to CI.

## Consequences

- The repository gains a coverage command. CI gains a coverage job or
  step.
- A committed baseline file records the numbers CI compares against.
- Source files without tests stay listed until later plan steps cover them.
- After the sources become typed, the same ratchet applies to the typed
  files.

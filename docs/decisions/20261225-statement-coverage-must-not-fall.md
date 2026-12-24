---
title: Statement coverage must not fall
summary: CI measures statement coverage with the toolchain's built-in coverage and fails when it falls below the committed baseline; branch coverage is not a gate; new exported functions need tests in the same change; the pre-commit hook does not run coverage.
status: accepted
kind: technical
updated: 2026-12-25
supersedes: 20261224-coverage-must-not-fall.md
---

# Statement coverage must not fall

## Context

The operator asked that every function be covered by unit tests, and that a
system track coverage and stop it from falling. On 2026-12-24 the operator
chose a baseline that only rises, checked in CI only. That decision gated
line, branch, and function coverage, and allowed no extra coverage package.

Not every toolchain reports all three by itself. On 2026-12-25 the operator
agreed to gate statement coverage and to leave branches without a gate,
instead of adding a separate coverage tool.

## Decision

1. Coverage is measured with the toolchain's built-in test coverage. No
   extra coverage package is added for this.
2. CI fails when statement coverage of the sources falls below the
   committed baseline.
3. The baseline is raised when coverage rises. It is not lowered to make a
   red build green.
4. Branch coverage is not a gate. Review checks that the branches of the
   decide step and of other state transitions have tests.
5. A new exported function lands with unit tests in the same change.
   Private helpers are covered through the exported functions that call
   them, unless the helper has its own branching that those tests miss.
6. The pre-commit hook does not run coverage. Coverage is a CI gate.

## Alternatives

- Keep the gate on lines, branches, and functions. It needs a separate
  tool when the toolchain does not report them.
- Require full coverage. It would dominate other work.
- Track coverage without failing CI. Then it can fall unnoticed.
- Run coverage in the pre-commit hook as well. The operator left coverage
  to CI.

## Consequences

- A branch without a test can land when its statements are covered by
  other tests. Review and the Quint scenarios are what is left to catch it.
- The repository gains a coverage command, a committed baseline file, and a
  coverage step in CI.

---
title: Repository quality gates
summary: This repository keeps DRY, KISS, typed sources, tests, lint, format, hooks, and CI as enforceable gates, without imposing those tools on consumer repositories.
status: done
updated: 2026-12-27
requires: []
decisions:
  - 20261224-quality-gates-belong-to-this-repository.md
  - 20261225-statement-coverage-must-not-fall.md
  - 20261224-sources-move-to-typescript.md
  - 20261225-build-is-what-runs.md
  - 20261224-biome-formats-eslint-lints.md
  - 20261224-biome-formats-every-current-prettier-target.md
  - 20261224-cyclomatic-complexity-max-15.md
  - 20261224-plans-and-decisions-state-principles.md
---

# Repository quality gates

## Goal

A change to this dispatcher cannot land unless it is formatted, linted,
typechecked, and tested. Statement coverage cannot fall. New code follows DRY, KISS,
cyclomatic complexity at most 15, typed sources, and tests for new exported
functions. Commands print help. Consumer repositories keep their own
tools.

## Current state

Checked on 2026-12-25 in this checkout.

The previous implementation and its quality tooling were removed. This
checkout now builds `dist/fedor`, with format, lint, unit tests,
end-to-end tests against that artifact, a statement coverage baseline, a
tracked pre-commit hook, and CI. The program prints help, runs
`fedor tune check`, starts the dispatcher loop with `fedor daemon run`,
pauses or resumes claiming, hands a slot to chat, returns a chat slot
with `fedor release`, and resets retry counts with `fedor retry`.

The principles that still bind later work:

- Quality gates belong to this repository, not to a consumer repository.
- Sources are typed, with strict checking.
- A checkout, CI, and an installed release run a build, not the sources.
- One tool formats and another tool lints.
- The formatter covers every current format target.
- Statement coverage must not fall. Branch coverage is not a gate.
- Unit tests may run in the toolchain's test program. End-to-end tests run
  the artifact that a release ships.
- Cyclomatic complexity stays at most 15.

## Scope

Included:

- Quality rules and gates for this repository.
- Format, lint, typed sources with a build, tests, coverage ratchet,
  complexity maximum 15, lockfile install, pre-commit hook, and CI.
- Help for the commands this repository ships, and for `fedor` when that
  entry point exists.
- Agent instructions in `AGENTS.md` for work on this repository.
- Raising coverage on files that have no tests, in later steps.

Left out:

- Imposing this repository's formatter, linter, type checker, or a
  coverage number on a consumer repository.
- Splitting large modules except where the complexity gate cannot pass
  without a split. A dedicated split can be a later plan.
- Removing a leftover consumer-stack quality collector. That belongs to
  [Clean boundaries](20261223-clean-boundaries.md).
- Building a `fedor` CLI. That belongs to the approved settings and
  distribution plans. This plan only requires that whatever CLI exists
  prints help.

## Design

| Rule                                 | How it is enforced                                                                                 |
| ------------------------------------ | -------------------------------------------------------------------------------------------------- |
| Formatter before commit              | Format check in the hook and in CI, on every current format target                                 |
| Linter and formatter do not conflict | One tool formats; the other lints and does not own layout                                          |
| Types                                | Sources are typed; strict checking; the runtime runs the build                                     |
| Unit tests                           | Run in the hook and in CI                                                                          |
| End-to-end tests                     | Build, then start the release artifact as a program, in CI                                         |
| Coverage does not fall               | Built-in statement coverage vs committed baseline, in CI only                                      |
| Low cyclomatic complexity            | Lint complexity maximum 15, with a shrinking exception list only while current functions are split |
| Few dependencies                     | No extra hook manager or coverage package; lock file stays committed                               |
| DRY                                  | Review plus lint where the linter can see it                                                       |
| KISS and modularity                  | Review; public module APIs stay fixed                                                              |
| Pure functions                       | Review; the decide step stays the model of a pure core                                             |
| Command help                         | `--help` / `-h` on the program and on each subcommand                                              |
| CI on push                           | Format, lint, typecheck, build, unit tests, end-to-end tests, and coverage                         |

Pre-commit uses a tracked hook path, so a checkout does not need a hook
manager package.

The hook runs format check, lint, typecheck, build, and unit tests.
End-to-end tests and coverage stay in CI.

DRY, KISS, pure functions, and "modules with a fixed API" stay review rules
in `AGENTS.md`. Complexity, format, lint, types, tests, and coverage are
machine gates.

## Steps

- [x] Add the formatter for every current format target, and keep the
      linter without format rules. One pull request.
- [x] Add a pre-commit hook that runs format check, lint, typecheck, and
      tests. After the sources are typed it also builds. Document how to
      install it. One pull request.
- [x] Write typed sources and tests with strict checking on, build a
      runnable artifact, and point commands, end-to-end tests, and docs at
      the build. One or more pull requests, each leaving typecheck, build,
      and tests green.
- [x] Add a complexity maximum of 15. If current functions fail, split
      only those functions or record a short, shrinking exception list.
      One or more pull requests.
- [x] Add end-to-end tests that start the built artifact, with fake
      programs in place of `gh` and the harness, and run them in CI. One
      pull request.
- [x] Add a statement coverage command, commit the first baseline, and fail CI when
      coverage falls. One pull request.
- [x] Print help for each command and subcommand. Tests cover `--help`.
      One pull request. Every command that exists prints help.
      Later commands still need it when they land.
- [x] Write the quality rules into `AGENTS.md` and the root `README.md`
      development section. One pull request.
- [x] Add tests for source files that have none, starting with config and
      pure helpers, then I/O modules. Several pull requests. Raise the
      coverage baseline as the numbers rise.

Each step is its own pull request unless a later step cannot land without
the previous one.

## Acceptance

- [x] Format check, lint, typecheck, build, unit tests, and end-to-end tests
      pass on `main`.
- [x] CI on push and on pull request runs those checks, and fails when
      coverage falls.
- [x] A commit that skips the formatter, linter, typecheck, build, or unit
      tests is stopped by the pre-commit hook after install.
- [x] One tool formats every current format target. Another tool lints.
- [x] Sources are typed. Typecheck uses strict checking. The runtime runs
      the build.
- [x] CI fails if statement coverage falls below the baseline. The
      pre-commit hook does not run coverage.
- [x] CI runs end-to-end tests against the artifact that a release ships.
- [x] Lint fails a function whose cyclomatic complexity is over 15,
      except functions still on a documented shrinking list.
- [x] Command entry points print `--help` for the program and for each
      current subcommand.
- [x] `AGENTS.md` states the quality rules for this repository and does
      not tell a consumer slot to run this repository's quality tools.
- [x] Production dependencies stay limited to what the runtime needs.
      The lock file remains in the repository.

## Progress

- 2026-12-24: Draft written from the operator request and from running
  the previous quality commands. Plan is not approved.
- 2026-12-24: Operator answered the first six questions. Decisions
  recorded. Typed sources and a separate formatter replace the earlier
  comment-types and previous-formatter proposals. Plan is still not
  approved.
- 2026-12-24: Operator chose a build artifact and format of every current
  format target. Those decisions are recorded. Open questions are closed.
  Plan is still not approved.
- 2026-12-24: Operator approved the plan. Tracking issue:
  https://github.com/hemantic/fedor-the-developer/issues/7
- 2026-12-24: The previous implementation was removed. This plan now
  states the quality principles without naming the deleted stack.
- 2026-12-25: The operator agreed to gate statement coverage only, and to
  check the release artifact with end-to-end tests while unit tests run in
  the toolchain's test program. The two replaced decisions are removed. The
  plan stays approved.
- 2026-12-25: Work started in the main checkout at the operator's request.
  The formatter, linter, typed help stub, build, unit tests, coverage
  baseline, hook, and CI landed together. End-to-end tests currently start
  the artifact and check help. Fake programs for `gh` and the harness wait
  until a command calls them. Help for the later released commands stays
  open.
- 2026-12-25: `fedor tune check` now calls `gh` and a harness trial.
  End-to-end tests start the artifact with fake `git`, `gh`, and `agent`
  programs. Help covers `help`, `tune`, and `tune check`. Help for later
  released commands stays open.
- 2026-12-25: Combined verification on the uncommitted tree. `make ci`
  passed. `retry` prints help and says the task does not continue until
  the loop exists. Help for later released commands stays open. The plan
  stays in progress.
- 2026-12-25: Help now covers `daemon`, `daemon run`, `pause`, `resume`,
  `handoff`, and `release`. End-to-end tests start those commands against
  `dist/fedor` with fake `gh` and harness programs. The plan stays in
  progress.
- 2026-12-25: Combined verification. `make ci` passed at 100% statement
  coverage. Help for later released commands stays open. The plan stays
  in progress.
- 2026-12-25: Help still covers every command this checkout ships:
  `help`, `tune`, `tune check`, `retry`, `daemon`, `daemon run`,
  `pause`, `resume`, `handoff`, and `release`. Unit and end-to-end
  tests start those help paths against `dist/fedor`. Help for later
  released commands stays open. The plan stays in progress.
- 2026-12-25: Combined verification of the third wave. `make ci` passed
  at 100% statement coverage. Help for later released commands stays
  open. The plan stays in progress.
- 2026-12-25: Help still covers every command this checkout ships:
  `help`, `tune`, `tune check`, `retry`, `daemon`, `daemon run`,
  `pause`, `resume`, `handoff`, and `release`. Help for later released
  commands stays open. The plan stays in progress.
- 2026-12-25: `dist/fedor` printed help for every current command and
  subcommand. Help for later released commands stays open. The plan
  stays in progress.
- 2026-12-25: Combined verification. `make ci` passed at 100% statement
  coverage. Help for later released commands stays open. The plan stays
  in progress.
- 2026-12-25: Combined verification of the fourth wave. `make ci` passed
  at 100% statement coverage. Help for later released commands stays
  open. The plan stays in progress.
- 2026-12-25: End-to-end tests now run whole tickets through `dist/fedor`
  with stateful fake GitHub and harness programs. Help covers every command
  that exists. CI on GitHub has not run on this work. The plan stays in
  progress.
- 2026-12-26: Format check, lint, build, unit tests, and end-to-end tests pass
  locally with stages 0 to 3 and 9 built, at 100% statement coverage. CI on
  GitHub has still not run on this work. The plan stays in progress.
- 2026-12-27: Every command prints help. All checks pass locally at 100%
  statement coverage. The open items need the work on `main` and a run of CI on
  GitHub: nothing of it is committed yet.
- 2026-12-27: The work is on `main`, and the whole workflow passed on GitHub in
  run 52130342524: every gate at 100% statement coverage, and the end-to-end
  tests against the built program. A baseline above the measured coverage makes
  the check fail. The trigger for pull requests is configured, but this
  repository had no pull request since. The end-to-end tests start the program
  built in the same run, from the sources that the release builds. The plan is
  done.

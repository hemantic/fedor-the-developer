---
title: Repository quality gates
summary: This repository keeps DRY, KISS, TypeScript, tests, ESLint, Biome, hooks, and CI as enforceable gates, without imposing those tools on consumer repositories.
status: approved
updated: 2026-12-24
requires: []
decisions:
  - 20261224-quality-gates-belong-to-this-repository.md
  - 20261224-coverage-must-not-fall.md
  - 20261224-sources-move-to-typescript.md
  - 20261224-typescript-emits-to-dist.md
  - 20261224-biome-formats-eslint-lints.md
  - 20261224-biome-formats-every-current-prettier-target.md
  - 20261224-cyclomatic-complexity-max-15.md
---

# Repository quality gates

## Goal

A change to this dispatcher cannot land unless it is formatted, linted,
typechecked, and tested. Coverage cannot fall. New code follows DRY, KISS,
cyclomatic complexity at most 15, TypeScript, and tests for new exported
functions. CLI commands print help. Consumer repositories keep their own
tools.

## Current state

Checked on 2026-12-24 in this checkout, on `main`.

Already present:

- npm workspaces, `package-lock.json` lockfileVersion 3, tracked in git.
- Production dependencies are few: `zod` in `@fedor/core`, `@cursor/sdk`
  pinned to `1.5.6` in `@fedor/dispatch`. Other package dependencies are
  workspace links. Root `devDependencies` are `@types/node`, `eslint`,
  `prettier`, `typescript`, and `typescript-eslint`. Most versions use `^`;
  the lock file pins the install.
- ESLint 9 (`eslint.config.js`) and Prettier 3 (`.prettierrc`). Scripts:
  `lint`, `lint:fix`, `format`, `format:check`.
- `npm run typecheck` runs `tsc` in each package. Sources are `.js` with
  JSDoc. Package tsconfigs set `strict: false` and `noImplicitAny: false`.
- `npm test` runs `node --test`. Outside the sandbox: 6 + 349 + 39 tests,
  all passing.
- GitHub Actions workflow `.github/workflows/ci.yml` runs on push to `main`
  and on pull requests: `npm install`, lint, typecheck, test, format:check.
- Top-level `--help` exists on `packages/dispatch/cli.js` and
  `packages/intake/cli.js`. Intake help still prints `scripts/intake/cli.js`.
  Subcommands have no separate help.

Gaps, confirmed by running the commands:

- `npm run format:check` fails on `packages/dispatch/lib/cli-agent.js` and
  `packages/dispatch/lib/cli-agent.test.js`.
- Latest CI on `main` (run 51470255195, 2026-12-24) passed lint, typecheck,
  and test, then failed `format:check`.
- `npm run lint` and `npm run typecheck` pass with the current loose rules.
- ESLint has no `complexity`, `max-depth`, or `max-lines-per-function` rule.
- No Biome. Prettier is still the formatter.
- No coverage script, no baseline, `coverage/` is gitignored and unused.
- No `.githooks`, no Husky, `core.hooksPath` is unset. Only sample hooks
  exist under `.git/hooks`.
- CI uses `npm install`, not `npm ci`.
- 44 of 97 source files have no sibling test, including `tick.js`,
  `cli.js`, `status.js`, `worktree.js`, and several `@fedor/core` modules.
- Largest sources: `land.js` 1941 lines, `tick.js` 1750, `decide.js` 1084,
  `agent.js` 939. Twelve source files exceed 400 lines.
- There is no `build` emit. The runtime loads `.js` directly. `.gitignore`
  already ignores `dist/`.
- `packages/intake/lib/quality.js` still counts PHPStan baselines. That
  belongs to [Clean boundaries](20261223-clean-boundaries.md), not this plan.
- Accepted decision
  [Tools and deployment belong to the repository](../decisions/20261223-tools-and-deployment-belong-to-the-repository.md)
  forbids teaching the dispatcher a consumer linter.

## Scope

Included:

- Quality rules and gates for this repository.
- Biome format of every current Prettier target, ESLint lint, TypeScript
  rewrite with emit to `dist/`, tests, coverage ratchet, complexity
  maximum 15, lockfile install, pre-commit hook, GitHub CI.
- CLI help for the commands this checkout currently ships, and for `fedor`
  when that entry point exists.
- Agent instructions in `AGENTS.md` for work on this repository.
- Raising coverage on files that currently have no tests, in later steps.

Left out:

- Imposing ESLint, Biome, TypeScript, or a coverage number on a consumer
  repository.
- Splitting `land.js`, `tick.js`, and `decide.js` except where the
  complexity gate cannot pass without a split. A dedicated split can be a
  later plan.
- Removing the PHP quality collector.
- Building a `fedor` CLI. That belongs to the approved settings and
  distribution plans. This plan only requires that whatever CLI exists
  prints help.

## Design

| Rule | How it is enforced |
| --- | --- |
| Formatter before commit | Biome format check in the hook and in CI, on every current Prettier target |
| Linter and formatter do not conflict | Biome formats; ESLint lints and does not own layout |
| Types | Sources move to TypeScript; `tsc` with `strict`; emit to `dist/` |
| Tests | build, then `node --test` on the emitted files, in the hook and in CI |
| Coverage does not fall | Node built-in coverage of the emitted files vs committed baseline, in CI only |
| Low cyclomatic complexity | ESLint `complexity` maximum 15, with a shrinking exception list only while current functions are split |
| Few dependencies | no Husky, no c8, no nyc; `npm ci`; lock file stays committed |
| DRY | review plus lint where ESLint can see it; no extra copy-paste package in the first steps |
| KISS and modularity | review; package `exports` stay the public API of `@fedor/core`, `@fedor/dispatch`, `@fedor/intake` |
| Pure functions | review; `decide()` stays the model of a pure core |
| CLI help | `--help` / `-h` on the program and on each subcommand |
| CI on push | existing workflow, plus `npm ci`, build, coverage, TypeScript, Biome, and ESLint |

Pre-commit uses a tracked `.githooks/pre-commit` and
`git config core.hooksPath .githooks` from an npm `prepare` script, so a
checkout does not need a hook manager package.

The hook runs format check, lint, typecheck, build, and tests. Coverage
stays in CI.

DRY, KISS, pure functions, and "modules with a fixed API" stay review rules
in `AGENTS.md`. Complexity, format, lint, types, tests, and coverage are
machine gates.

## Steps

- [ ] Format the two files that currently fail the formatter, so `main` can
      go green. One pull request.
- [ ] Add Biome as the formatter for every current Prettier target, point
      `format` and `format:check` at it, keep ESLint as the linter without
      format rules, and remove Prettier once the format gate is green.
      Switch CI from `npm install` to `npm ci`. One pull request.
- [ ] Add `.githooks/pre-commit` and a `prepare` script that sets
      `core.hooksPath`. The hook runs format check, lint, typecheck, and
      tests. After the TypeScript rewrite it also builds. Document how to
      install it. One pull request.
- [ ] Rewrite sources and tests to TypeScript with `strict` on, emit to
      `dist/`, and point CLI, package `exports`, tests, and docs at the
      emitted files. One or more pull requests, each leaving typecheck,
      build, and tests green.
- [ ] Add ESLint `complexity` with maximum 15. If current functions fail,
      split only those functions or record a short, shrinking exception
      list. One or more pull requests.
- [ ] Add `npm run test:coverage` with Node's built-in coverage, commit the
      first baseline, and fail CI when coverage falls. One pull request.
- [ ] Print help for each current CLI command and subcommand, and fix the
      intake usage path. Tests cover `--help`. One pull request.
- [ ] Write the quality rules into `AGENTS.md` and the root `README.md`
      development section. One pull request.
- [ ] Add sibling tests for source files that have none, starting with
      `@fedor/core` and pure helpers, then I/O modules. Several pull
      requests. Raise the coverage baseline as the numbers rise.

Each step is its own pull request unless a later step cannot land without
the previous one.

## Acceptance

- [ ] `npm ci && npm run format:check && npm run lint && npm run typecheck && npm run build && npm test` passes on `main`.
- [ ] GitHub CI on push and on pull request runs those checks with `npm ci`,
      and fails when coverage falls.
- [ ] A commit that skips the formatter, linter, typecheck, build, or tests
      is stopped by `.githooks/pre-commit` after `npm install`.
- [ ] Biome is the formatter for every current Prettier target. ESLint is
      the linter. Prettier is gone.
- [ ] Sources are TypeScript. Package typecheck uses `strict`. Node runs
      the emit in `dist/`.
- [ ] CI fails if line, branch, or function coverage falls below the
      baseline. The pre-commit hook does not run coverage.
- [ ] ESLint fails a function whose cyclomatic complexity is over 15,
      except functions still on a documented shrinking list.
- [ ] The emitted dispatch and intake CLI entry points print `--help` for
      the program and for each current subcommand. Intake help names the
      real CLI path.
- [ ] `AGENTS.md` states the quality rules for this repository and does
      not tell a consumer slot to run this repository's ESLint or Biome.
- [ ] Production dependencies stay limited to what the runtime needs.
      `package-lock.json` remains in the repository.

## Progress

- 2026-12-24: Draft written from the operator request and from running
  lint, typecheck, test, and format:check. Plan is not approved.
- 2026-12-24: Operator answered the first six questions. Decisions
  recorded. TypeScript rewrite and Biome-as-formatter replace the earlier
  JSDoc and Prettier proposals. Plan is still not approved.
- 2026-12-24: Operator chose emit to `dist/` and Biome format of every
  current Prettier target. Those decisions are recorded. Open questions
  are closed. Plan is still not approved.
- 2026-12-24: Operator approved the plan. Tracking issue:
  https://github.com/hemantic/fedor-the-developer/issues/7

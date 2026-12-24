---
title: ESLint and Prettier
summary: This repository lints with ESLint and formats with Prettier; eslint-config-prettier turns off ESLint rules that would fight the formatter, and every commit and CI run must pass prettier --check.
status: rejected
kind: technical
updated: 2026-12-24
---

# ESLint and Prettier

## Context

The operator asked to choose a linter and an autoformatter that do not
conflict, and to require that all code pass through the formatter before
commit.

The repository already uses ESLint 9 with `typescript-eslint`, and Prettier 3
with `.prettierrc`. There is no `eslint-config-prettier`. CI already runs
`npm run lint` and `npm run format:check`. On 2026-12-24 `main` failed
`format:check` on `packages/dispatch/lib/cli-agent.js` and
`packages/dispatch/lib/cli-agent.test.js`.

The operator also asked to keep downloaded external dependencies few.

On 2026-12-24 the operator declined this pairing and chose Biome as the
formatter and ESLint as the linter. See
[Biome formats and ESLint lints](20261224-biome-formats-eslint-lints.md).

## Decision

1. The linter is ESLint. The formatter is Prettier. Both stay.
2. ESLint loads `eslint-config-prettier` last, so formatting rules are not
   duplicated in ESLint.
3. `npm run format` writes Prettier output. `npm run format:check` is the
   gate. Unformatted code cannot land.
4. Biome is not introduced while ESLint and Prettier already cover lint and
   format.

## Alternatives

- Replace both with Biome. One tool, but a new dependency and a rewrite of
  the current ESLint and Prettier setup.
- Keep ESLint and Prettier without `eslint-config-prettier`. They can then
  disagree on the same line.
- Format only in CI and not before commit. The operator asked for the
  formatter before commit.

## Consequences

- This proposal was not adopted. Later work follows
  [Biome formats and ESLint lints](20261224-biome-formats-eslint-lints.md).

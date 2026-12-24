---
title: Biome formats and ESLint lints
summary: Biome is the formatter and ESLint is the linter; ESLint does not enforce format; every commit and CI run must pass the Biome format check.
status: accepted
kind: technical
updated: 2026-12-24
---

# Biome formats and ESLint lints

## Context

The operator asked to choose a linter and an autoformatter that do not
conflict, and to require that all code pass through the formatter before
commit.

On 2026-12-24 the repository used ESLint 9 with `typescript-eslint`, and
Prettier 3. CI ran `npm run lint` and `npm run format:check`. `main` was
red on Prettier for two files.

The same day the operator chose: Biome formats, ESLint lints.

## Decision

1. Biome is the formatter. ESLint is the linter.
2. ESLint does not enforce layout, quotes, or other format rules. Biome
   owns format. The two tools do not both rewrite the same file.
3. `npm run format` writes Biome output. The format check is the gate.
   Unformatted code cannot land.
4. The pre-commit hook and CI both run the format check and ESLint.
5. Prettier is removed from this repository once Biome covers the format
   gate.

## Alternatives

- Keep ESLint and Prettier, with `eslint-config-prettier`. The operator
  declined this. See [ESLint and Prettier](20261224-eslint-and-prettier.md).
- Replace both with Biome. The operator kept ESLint as the linter.
- Format only in CI. The operator asked for the formatter before commit.

## Consequences

- `@biomejs/biome` becomes a development dependency. Prettier leaves
  `devDependencies` after the switch.
- `eslint.config.js` keeps lint rules, including complexity, and does not
  take on format.
- The current Prettier globs also cover Markdown, JSON, YAML, `defaults/`,
  and `skills/`. The quality-gates plan names which of those Biome formats
  before Prettier is removed.
- Current unformatted files must pass the new formatter before the gate
  can stay green.

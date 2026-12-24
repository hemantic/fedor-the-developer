---
title: Formatter and linter stay separate
summary: One tool formats and another tool lints; the linter does not enforce format; every commit and CI run must pass the format check.
status: accepted
kind: technical
updated: 2026-12-24
---

# Formatter and linter stay separate

## Context

The operator asked to choose a linter and an autoformatter that do not
conflict, and to require that all code pass through the formatter before
commit.

On 2026-12-24 the repository used a linter and a formatter that could
disagree. CI ran lint and format check. `main` was red on format for two
files.

The same day the operator chose: one tool formats, another tool lints.

## Decision

1. One tool is the formatter. Another tool is the linter.
2. The linter does not enforce layout, quotes, or other format rules. The
   formatter owns format. The two tools do not both rewrite the same
   file.
3. Format writes formatter output. The format check is the gate.
   Unformatted code cannot land.
4. The pre-commit hook and CI both run the format check and the linter.
5. The previous formatter is removed from this repository once the new
   formatter covers the format gate.

## Alternatives

- Keep the previous linter and formatter, with a compatibility config.
  The operator declined this.
- Replace both with one tool. The operator kept a separate linter.
- Format only in CI. The operator asked for the formatter before commit.

## Consequences

- The formatter becomes a development dependency. The previous formatter
  leaves after the switch.
- The linter keeps lint rules, including complexity, and does not take
  on format.
- The format gate also covers Markdown, JSON, YAML, `defaults/`, and
  `skills/`. The quality-gates plan names which of those the formatter
  covers before the previous formatter is removed.
- Current unformatted files must pass the new formatter before the gate
  can stay green.

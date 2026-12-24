---
title: Cyclomatic complexity max 15
summary: ESLint fails a function in this repository whose cyclomatic complexity is over 15, except functions still on a documented shrinking exception list.
status: accepted
kind: technical
updated: 2026-12-24
---

# Cyclomatic complexity max 15

## Context

The operator asked for low cyclomatic complexity.

On 2026-12-24 ESLint had no `complexity` rule. The largest sources were
`land.js` (1941 lines), `tick.js` (1750), `decide.js` (1084), and
`agent.js` (939). Some of those functions will exceed a low maximum until
they are split.

On 2026-12-24 the operator accepted 15 as the maximum.

## Decision

1. ESLint `complexity` is an error with maximum 15.
2. A new function lands at or under 15.
3. A function that already exceeds 15 may sit on a documented exception
   list only while it is being split. The list shrinks. It is not a
   permanent waiver.
4. The check runs in the pre-commit hook and in CI, as part of lint.

## Alternatives

- A higher maximum, such as 20 or 25. The operator accepted 15.
- Complexity as a warning only. Then it can grow unnoticed.
- No numeric maximum, only review. The operator asked for a control
  system.

## Consequences

- Enabling the rule will fail current functions over 15. Those functions
  are split, or listed until they are split.
- The TypeScript rewrite does not raise the maximum.

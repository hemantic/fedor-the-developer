---
title: Cursor runs only through its CLI
summary: The dispatcher reaches Cursor through Cursor CLI only; Cursor SDK is not a supported harness and has no adapter.
status: accepted
kind: architecture
updated: 2026-12-25
---

# Cursor runs only through its CLI

## Context

The plans list five harnesses: Cursor CLI, Cursor SDK, Claude Code, Codex,
and BB. Four of them are programs the dispatcher starts. Cursor SDK is a
library, available only for some languages, so supporting it limits how the
dispatcher itself can be built. It also does not count as a ready harness,
because readiness requires a CLI trial run.

On 2026-12-25 the operator was asked whether Cursor SDK is needed as a
separate harness, and answered that Cursor CLI is enough.

## Decision

1. The supported harnesses are Cursor CLI, Claude Code, Codex, and BB.
2. Cursor SDK has no adapter, setting, or place in setup.
3. Every harness is a separate program that the dispatcher starts through
   its adapter. The dispatcher does not load a harness as a library.

## Alternatives

- Keep Cursor SDK as a harness that can be chosen for an instance. It adds
  a second path to the same product and ties the dispatcher to the
  languages the SDK supports.
- Keep it, but leave it out of the first versions. The limit on how the
  dispatcher is built would stay.

## Consequences

- An instance configured with `cursor-sdk` has to move to another harness.
- `apiKeyEnv` leaves the settings. `CURSOR_API_KEY` is no longer required:
  Cursor CLI uses its own login, and the key stays an optional replacement
  for that login.
- The release archive carries no harness files. That replaces the
  consequence about harness platform files in
  [Minimal self-contained runtime](20261223-minimal-self-contained-runtime.md).

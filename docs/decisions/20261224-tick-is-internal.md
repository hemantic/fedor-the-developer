---
title: Tick is an internal detail
summary: A dispatch or intake tick is an internal step of the running service, not a released command.
status: accepted
kind: architecture
updated: 2026-12-24
---

# Tick is an internal detail

## Context

The current checkout exposes `node packages/dispatch/cli.js tick` and
`node packages/intake/cli.js tick`. The released product has one command,
`fedor`, and a closed inventory of operator commands. The operator
settled on 2026-12-24 that a tick stays an internal implementation
detail.

## Decision

1. **The service runs the tick.** Heartbeats of dispatch and Ingress stay
   inside the running services.
2. **No released tick command.** `tick` is not part of the `fedor`
   inventory, help, or user documentation.
3. **Tests may still drive a tick.** A test or an internal entry may run
   one pass. That entry is not an operator command.

## Alternatives

- Keep `tick` as a documented debug command. The operator left it
  internal.
- Fold a manual tick into `fedor status`. Status observes; it does not
  advance the queue.

## Consequences

- The two `cli.js` `tick` commands leave with the rest of the old CLI.
- Plans and skills that mention a heartbeat describe service behavior,
  not a command a person runs.

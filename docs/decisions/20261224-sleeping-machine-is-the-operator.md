---
title: A sleeping machine is the operator's responsibility
summary: Keeping the machine awake is the human operator's job; the dispatcher does not prevent sleep.
status: accepted
kind: product
updated: 2026-12-24
---

# A sleeping machine is the operator's responsibility

## Context

The current launchd units wrap the dispatch and intake services in
`caffeinate -is`, so the service itself tries to keep the machine awake.
User documentation already says that a machine which must keep the queue
moving has to stay awake. The operator settled on 2026-12-24 that this is
the operator's responsibility, not a property of the dispatcher.

## Decision

1. **The operator keeps the machine awake.** If the queue must move while
   nobody is at the machine, the person who runs Fedor keeps that machine
   from sleeping.
2. **The dispatcher does not prevent sleep.** It does not wrap its services
   in `caffeinate` or otherwise hold the machine awake.
3. **A sleeping machine is not a dispatcher fault.** When the machine
   sleeps, the instance stops taking and advancing work until the machine
   is awake again. That is expected.

## Alternatives

- Keep `caffeinate` in the launchd unit so a laptop can run the queue with
  the lid closed. The operator declined this: sleep belongs to the person
  who chose the machine.
- Treat a sleeping machine as an outage the dispatcher must detect and
  repair.

## Consequences

- `packages/dispatch/launchd/com.fedor.dispatch.plist` and
  `packages/intake/launchd/com.fedor.intake.plist` do not follow this yet.
- Install and setup pages may still tell the operator that a machine which
  must keep the queue moving has to stay awake. They must not promise that
  Fedor itself prevents sleep.

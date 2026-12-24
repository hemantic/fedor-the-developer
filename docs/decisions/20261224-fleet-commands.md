---
title: Fleet commands
summary: The operator can see every instance on the machine and turn claiming, services, and login start on or off for one instance or for the whole machine.
status: accepted
kind: product
updated: 2026-12-24
---

# Fleet commands

## Context

One machine can run many dispatcher instances. The released inventory
already has `fedor status` for the machine, and `fedor pause` and
`fedor resume` for claiming on one instance. There is no command to pause
the whole machine, to stop or start the services, or to keep an instance
from starting at login. A paused service still observes; a stopped
service does not run.

The operator asked on 2026-12-24 which commands would help manage the
fleet. User documentation already lists the names. On the same day the
operator approved the fleet-commands plan and those names.

## Decision

1. **See the fleet.** `fedor status` shows every instance on the machine:
   running or stopped, claiming or paused, enabled or disabled at login,
   running sessions, occupied places, GitHub budget, and version.
   `fedor status --instance <name>` shows one instance in detail.
2. **Claiming.** `fedor pause` and `fedor resume` stop or restore
   claiming. The service still observes. `--all` applies the same change
   to every instance on the machine.
3. **Services.** `fedor stop` stops the instance services and leaves live
   agent sessions running. `fedor start` starts the services. Claiming
   stays as it was. `fedor resume` on a stopped instance changes nothing
   and names `fedor start`.
4. **Login start.** `fedor disable` stops the services and keeps them
   from starting at login. `fedor enable` lets them start at login and
   does not by itself turn claiming on.
5. **Scope.** `pause`, `resume`, `start`, `stop`, `enable`, and `disable`
   accept `--instance <name>` and `--all`. The two flags together are an
   error. `--all` at a terminal asks for confirmation. Without a terminal
   it needs `--yes`.
6. **What stays elsewhere.** Turning a collector on or off stays
   `fedor tune`. The machine session limit stays a setting shown by
   `fedor status`. Removing an instance stays `fedor remove`.

This adds those names to the released command inventory in
[Released command names](20261223-released-command-names.md).

## Alternatives

- Keep only per-instance pause and resume. The operator asked for fleet
  control of services and login start as well.
- Stop live agent sessions with `fedor stop`. The operator left those
  sessions running.
- Add separate commands for collectors and the machine session limit.
  The operator left those on `fedor tune` and `fedor status`.

## Consequences

- [docs/user/commands.md](../user/commands.md) lists these names.
- [Fleet commands](../plans/20261224-fleet-commands.md) carries the
  work.
- A later change of a released name needs a new decision.

---
title: Fleet commands
summary: The operator can see every instance on the machine and turn claiming, services, and login start on or off for one instance or for the whole machine.
status: proposed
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
fleet of agents and turn them on and off, and to add those commands to
the documents and the plans under the same CLI rules.

## Decision

1. **See the fleet.** `fedor status` shows every instance on this
   machine: whether its services are running, whether claiming is on,
   whether the services start at login, and which agent sessions are
   running.
2. **Claiming.** `fedor pause` and `fedor resume` keep their meaning:
   claiming stops or starts, and the service still observes. They accept
   `--instance` and `--all`.
3. **Services now.** `fedor stop` stops the instance services.
   `fedor start` starts them. A live agent session keeps running and is
   reconciled when the service starts again. Claiming stays as it was:
   a paused instance stays paused after `fedor start`.
4. **Start at login.** `fedor disable` stops the services and keeps them
   from starting at login. `fedor enable` lets them start at login.
5. **One instance or the machine.** These commands take `--instance`.
   `--all` applies the same action to every instance on this machine.
   `--all` and `--instance` together are an error.
6. **Same CLI rules.** The commands follow
   [CLI flags and help](20261224-cli-flags-and-help.md) and
   [CLI for agents and people](20261224-cli-for-agents-and-people.md).
   `--all` asks for confirmation, or takes `--yes` when it cannot ask.
7. **No GitHub pause comments.** `/pause`, `/resume`, and `/cancel` stay
   absent. Fleet control stays on the machine.

Collector on and off stays a `fedor tune` setting. Removing an instance
stays `fedor remove`.

## Alternatives

- Use only `pause` and `resume`. The operator then cannot stop a service
  or keep it from starting at login.
- Add `/pause` and `/resume` on GitHub. That conflicts with
  [Released command names](20261223-released-command-names.md).
- Stop live agent sessions when the service stops. That conflicts with
  keeping sessions across a service restart.

## Consequences

- `docs/user/commands.md` lists the fleet commands.
- A stopped instance does not update its silent-instance record. After a
  day its open tasks follow the silent-instance rule.
- The names above wait for the operator. This decision stays `proposed`
  until then.

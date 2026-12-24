---
title: Fleet commands
summary: An operator or an agent can see every instance on the machine and turn claiming, services, and login start on or off for one instance or for all of them.
status: approved
updated: 2026-12-24
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
  - 20261223-machine-level.md
  - 20261223-distribution-and-updates.md
decisions:
  - 20261223-released-command-names.md
  - 20261223-dispatchers-on-one-machine.md
  - 20261223-restart-and-rollback-safety.md
  - 20261224-cli-flags-and-help.md
  - 20261224-cli-for-agents-and-people.md
  - 20261224-fleet-commands.md
---

# Fleet commands

## Goal

A person or an agent can see every dispatcher on this machine and turn
work on or off: claiming, the services themselves, and start at login.
The same action can target one instance or the whole machine. The
commands follow the shared CLI rules.

## Current state

Checked on 2026-12-24 by reading the documents and the current CLI help.
No command was run.

- `docs/user/commands.md` lists `fedor status` for the machine, and
  `fedor pause`, `fedor resume`, and `fedor remove` for one instance.
- `fedor pause` stops claiming. The service still observes. There is no
  `--all`.
- There is no released `fedor start`, `fedor stop`, `fedor enable`, or
  `fedor disable`.
- Setup installs the service paused. Claiming turns on after the setup
  pull request is merged, or at once when there is nothing to merge.
- A paused service still updates its silent-instance record.
- `/pause`, `/resume`, and `/cancel` are not commands.
- The previous checkout still used `daemon install|uninstall|run|status`
  on the old command-line entries.

## Scope

Included: fleet status fields, pause and resume for one instance or all,
start and stop of services, enable and disable of start at login, the
shared CLI flags and JSON result, and the documents.

Left out: GitHub comments `/pause`, `/resume`, and `/cancel`; cancelling
one task, which stays closing the issue or `fedor handoff`; collector
on and off, which stays `fedor tune`; removing an instance, which stays
`fedor remove`; a dashboard.

## Design

The [Fleet commands](../decisions/20261224-fleet-commands.md) decision
is the contract.

### What each command does

| Command                          | Does                                                                                                                                                      |
| -------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `fedor status`                   | Shows every instance: running or stopped, claiming or paused, enabled or disabled at login, running sessions, occupied places, GitHub budget, and version |
| `fedor status --instance <name>` | The same detail for one instance, including collectors                                                                                                    |
| `fedor pause`                    | Stops claiming. The service still observes                                                                                                                |
| `fedor resume`                   | Turns claiming on again                                                                                                                                   |
| `fedor stop`                     | Stops the instance services. Live agent sessions keep running                                                                                             |
| `fedor start`                    | Starts the instance services. Claiming stays as it was                                                                                                    |
| `fedor disable`                  | Stops the services and keeps them from starting at login                                                                                                  |
| `fedor enable`                   | Lets the services start at login. Does not by itself turn claiming on                                                                                     |
| `fedor remove`                   | Removes the instance after its tasks end or are transferred                                                                                               |

`pause`, `resume`, `start`, `stop`, `enable`, and `disable` accept
`--instance <name>` and `--all`. `--all` and `--instance` together are an
error. Without either flag, the command uses the usual instance
resolution. If that does not give exactly one instance, it lists the
instances and stops.

`--all` changes every instance on this machine. At a terminal it shows
the list and asks for confirmation. Without a terminal it needs `--yes`.
`--dry-run` shows the instances it would change and writes nothing.

Every one of these commands accepts `--json` and prints the shared
result. `result` lists each instance and its new state. `fedor help`
lists the commands. `fedor pause --help` lists `--instance`, `--all`,
`--yes`, `--dry-run`, and `--json`.

### States

An instance has three independent switches:

| Switch         | On       | Off       |
| -------------- | -------- | --------- |
| Service        | `start`  | `stop`    |
| Claiming       | `resume` | `pause`   |
| Start at login | `enable` | `disable` |

Setup still installs the service paused: the service runs, claiming is
off. `fedor start` on a paused instance starts observation and leaves
claiming off. `fedor resume` on a stopped instance is an error that names
`fedor start`.

A stopped or disabled instance does not update its silent-instance
record. After a day its open tasks follow the silent-instance rule.

### Interactive mode

At a terminal, without `--json`:

- If the instance is ambiguous, list the instances and ask which one, or
  whether to apply `--all`.
- Before `--all`, show the instances and ask for confirmation.
- After success, print each instance and its new state, and the next
  command.

An agent passes `--instance` or `--all`, `--yes` when needed, and
`--json`.

### Collectors and the machine limit

Turning a collector on or off stays `fedor tune`. The machine session
limit stays a machine setting shown by `fedor status`. This plan does
not add a separate command for either.

## Steps

- [ ] Show running, claiming, login start, and sessions in
      `fedor status` and in its JSON.
- [ ] Add `--instance` and `--all` to `fedor pause` and `fedor resume`.
- [ ] Add `fedor start` and `fedor stop` for one instance and for `--all`.
- [ ] Add `fedor enable` and `fedor disable`.
- [ ] Keep live sessions across `fedor stop`, and reconcile them on
      `fedor start`.
- [ ] Require confirmation or `--yes` for `--all`.
- [ ] List the commands in `docs/user/commands.md` and the related user
      pages.
- [ ] Test one instance, `--all`, `--dry-run`, JSON, a paused start, and
      `resume` on a stopped instance.

## Acceptance

- [ ] `fedor status --json` names, for every instance, whether the
      service is running, whether claiming is on, whether it starts at
      login, and which sessions are running.
- [ ] `fedor pause --all --yes --json` stops claiming on every instance
      and leaves the services observing.
- [ ] `fedor stop --instance <name> --json` stops that instance's
      services and leaves a live session running.
- [ ] `fedor start --instance <name>` starts a paused instance without
      turning claiming on.
- [ ] `fedor resume` on a stopped instance changes nothing and names
      `fedor start`.
- [ ] `fedor disable --instance <name>` keeps the services from starting
      at login. `fedor enable` restores that.
- [ ] `--all` without a terminal and without `--yes` changes nothing and
      exits 3.
- [ ] `fedor help` lists `start`, `stop`, `enable`, and `disable`.
- [ ] A person at a terminal can pause every instance from the prompts
      alone.

## Progress

- 2026-12-24: Draft written from the operator's request for fleet
  commands that turn agents on and off. Work has not started. The plan
  stays `draft` until the operator approves it and accepts the decision.
- 2026-12-24: The operator approved the plan and the command names
  `fedor start`, `fedor stop`, `fedor enable`, and `fedor disable`, with
  `--all` on those commands and on pause and resume. `fedor stop` leaves
  live agent sessions running. Collector on and off stays `fedor tune`.
  Work has not started.

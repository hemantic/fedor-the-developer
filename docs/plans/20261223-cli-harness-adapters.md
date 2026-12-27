---
title: CLI harness adapters
summary: Put every harness behind one real adapter interface, and add Claude Code and Codex as harnesses that run through their own CLIs.
status: in_progress
updated: 2026-12-26
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
decisions:
  - 20261222-settings-layers.md
  - 20261223-instance-identity-and-limits.md
  - 20261224-primary-and-side-sessions-in-a-slot.md
  - 20261225-cursor-runs-only-through-its-cli.md
---

# CLI harness adapters

## Goal

An operator who has only Claude Code or only Codex can run a dispatcher. Adding
another harness means writing one adapter, with no changes to the slot logic.

## Current state

Checked on 2026-12-23.

- The adapters are `cursor-sdk`, `cursor-cli`, and `bb`. Claude Code and Codex can
  be reached only through BB.
- The previous implementation defined an interface, but all three
  adapters were the same object. The real choice was made by checks of the adapter
  kind throughout the dispatcher.
- Each harness had its own runner.
- The reviewer did not use an adapter. The review runner started the Codex CLI with
  `--dangerously-bypass-approvals-and-sandbox`.

The options below come from the help text of Claude Code 2.1.332 and Codex
0.172.0. No session was run.

| Need                   | Claude Code                                                             | Codex                                                     |
| ---------------------- | ----------------------------------------------------------------------- | --------------------------------------------------------- |
| Run without a terminal | `claude -p`                                                             | `codex exec`                                              |
| Stream of events       | `--output-format stream-json`                                           | `--json`                                                  |
| Continue a session     | `--resume <id>`                                                         | `codex exec resume <id>`                                  |
| Session id             | Can be set with `--session-id <uuid>`                                   | No option found. To be read from the events               |
| Model                  | `--model`                                                               | `--model`                                                 |
| Permissions            | `--permission-mode`, `--allowedTools`, `--dangerously-skip-permissions` | `--sandbox`, `--dangerously-bypass-approvals-and-sandbox` |
| Login check            | `claude auth`. The exact command is to be confirmed                     | `codex login status`                                      |

## Scope

Included: the adapter interface, moving the three existing harnesses behind it,
new adapters for Claude Code and Codex, their readiness checks, and running the
reviewer through an adapter.

Left out: Coder and other harnesses, switching harness inside a running task, and
how a review affects landing ([Review and landing](20261223-review-and-landing.md)).

## Design

An adapter provides:

- **check**: whether the program is installed, logged in, and completes a trial run;
- **start** and **continue**: run a session in a given worktree;
- **status** and **cancel**, using a recovery handle that can be saved outside
  the dispatcher process;
- **messages**: the session's text for people and for diagnosis;
- **abilities**: for example, whether a session can be continued. The dispatcher
  asks about abilities, never about the kind of harness.

All adapters pass one shared set of tests, with a fake program in place of the
real one.

The harness, model, and permissions belong to the instance. There is no default
harness: setup chooses one from those that passed the check. If exactly one
known harness is ready, the installer uses it. If several are ready and the
install is for an application, it asks which one to use, unless
`--harness` already named one. If none is ready, it
stops and asks to install and log in first. The trial run also
finds the narrowest permissions that are enough, as the instance decision requires. The reviewer has its
own harness setting, and uses the instance's harness when it is empty.

The target harnesses are Cursor CLI, Claude Code, Codex, and BB. Each is a
separate program; the dispatcher loads none of them as a library.
An instance keeps one harness for a task. A task has one primary session and
fresh side sessions for narrow fixes, as
[Primary and side sessions in a slot](../decisions/20261224-primary-and-side-sessions-in-a-slot.md)
requires. The slot's catalog of sessions and the agent's reading of another
session use only `start`, `continue`, and `messages`. Readiness treats a harness as ready
only when it completes a trial run through a CLI.

A dispatcher restart first checks the saved handle to distinguish a live
session, a completed run with an outcome, and unknown status. It does not
start another writer in the same worktree while status is unknown. A session
that has ended and cannot be continued starts again with a summary of the
task and the state of its worktree. The
[update plan](20261223-distribution-and-updates.md) owns switching versions,
not the adapter.

## Steps

- [ ] Try both CLIs in a test repository: start, continue, cancel, denied
      permission, expired login, and usage limit. Record the real events.
- [x] Define the interface and shared tests, and move `cursor-cli` behind it.
- [x] Move `bb`, and remove checks of the adapter kind from the
      slot logic.
- [x] Add the Claude Code adapter.
- [x] Add the Codex adapter.
- [x] Run the reviewer through an adapter. Report a review that could not run to
      the operator instead of only writing an event.
- [x] Add both harnesses to `fedor tune check`, the setup skill, and the docs.

## Acceptance

- [ ] With only Claude Code, and with only Codex, a ticket becomes a pull request,
      and a follow-up comment continues the same work.
- [x] Cancelling a task leaves no running process.
- [x] A new dispatcher process can identify a live or finished run from its
      saved handle. Unknown status never triggers a second writer in the same
      worktree.
- [x] No session has full access unless the operator chose it.
- [x] An expired login or a usage limit is reported as such, and does not spend the
      task's retries.
- [x] Tasks with `cursor-cli` and `bb` work as before.
- [x] With every adapter, a CI fix starts a side session, and the slot agent
      can read the primary session's text through the internal slot tool.
- [x] No code outside the adapters checks the kind of harness.

## Progress

- 2026-12-23: Draft written after the operator agreed to plan the adapters
  separately.
- 2026-12-23: The operator settled the permissions of unattended sessions. No open
  questions remain.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Added session recovery to the adapter contract for service restarts.
- 2026-12-23: User documentation lists Cursor CLI, Cursor SDK, Claude Code,
  Codex, and BB, and says readiness requires a CLI trial run. This plan now
  states that list.
- 2026-12-24: Install now uses one ready harness, asks when several are
  ready, and stops when none is ready.
- 2026-12-24: `--harness` can name the harness without a prompt.
- 2026-12-24: The operator kept primary and side sessions in a slot and
  reading other sessions as an internal slot tool. The adapters carry that
  catalog. The plan stays approved.
- 2026-12-25: The operator dropped Cursor SDK. Cursor is reached through
  Cursor CLI only. The plan stays approved.
- 2026-12-26: Built. Every adapter passes one shared set of tests with a fake
  program: start, continue, cancel, login, limit, trial run, and a task from
  ticket to a comment with a side session for CI. `fedor init` and `fedor tune`
  run the trial. Work on the reviewer uses the same adapters, and a reviewer
  that could not run is in `fedor status`.
- 2026-12-26: Real events of Claude Code 2.1.332: `system` with `session_id`,
  `assistant`, `rate_limit_event`, and `result`. A run without a login ends with
  exit code 1 and "Not logged in · Please run /login". An unknown session ends
  with "No conversation found with session ID". A denied permission does not fail
  the run and is listed in `permission_denials`. A cancelled run ends with 143 and
  leaves no process. Codex 0.172.0 without a login: `thread.started`, repeated
  "Reconnecting", then `turn.failed` with 401.
- 2026-12-26: Two items stay open. Codex has no login on this machine, BB is not
  installed, and no real usage limit was reached
  ([G2, G3, and G4](../gaps.md)).
- 2026-12-26: The trial run of the finished adapters passed with the real
  Cursor CLI and the real Claude Code.
- 2026-12-27: In a connected private repository, the real BB and then the real
  Claude Code each took a ticket to a pull request with green checks. With
  Claude Code, a comment on the pull request continued the same session, and the
  change landed. Codex is still without a login on this machine
  ([G2 and G3](../gaps.md)).

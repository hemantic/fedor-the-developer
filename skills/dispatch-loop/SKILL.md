---
name: dispatch-loop
description: >-
  Runs the local GitHub issue dispatcher. Use when starting or operating the
  dispatch daemon, claiming issues labeled go, or checking dispatch status.
---

# Dispatch Loop

Local control plane for the target checkout. The loop is a launchd agent on
macOS and a systemd user service on Linux, not a Cursor `/loop`. The
service sets `FEDOR_REPO_ROOT` to the
checkout being dispatched and, when a profile is selected, `FEDOR_CONFIG_DIR`.
State lives under `~/.fedor/worktrees/<app>/.dispatch` unless the profile sets
`"worktreesBase": "cursor"`, which uses `~/.cursor/worktrees/<app>/.dispatch`.

The dispatcher watches GitHub, opens slots, and starts harness sessions. It
does not edit the project tree itself.

Architecture: [docs/architecture.md](../../docs/architecture.md).

## Prerequisites

- Harness credentials for the selected adapter (`CURSOR_API_KEY` for Cursor SDK)
- `gh` authenticated to the target repository
- Optional: `DISPATCH_MODEL` (default `composer-2.5`)
- Optional: `DISPATCH_REVIEW_MODEL` (another family than the author; Cursor
  SDK last-chance model when `DISPATCH_STRONGER_MODEL` is unset)
- Optional: `DISPATCH_CODEX_REVIEW_MODEL` (default `gpt-6.2-astra`) — Codex
  CLI slug for the post-publish review. The CLI has no Astra group flag;
  this pins the current Astra model (`gpt-6-astra` is the previous one)
- Optional: `DISPATCH_CODEX_BIN` — path to `codex` when it is not next to the
  runtime that runs the daemon
- Optional: `DISPATCH_MAX_IN_FLIGHT` (alias `DISPATCH_MAX_SLOTS`, default `5`)
- Optional: `DISPATCH_MAX_RESUMES` (default `4`) — per-budget cap (CI,
  prepush, conflict); CI also gets one stronger-model last chance after cap
- Optional: `DISPATCH_INTERVAL_MS` (default `60000`)
- Optional: `DISPATCH_CI_HOLD_MS` (default `120000`) — pending Quality keeps
  the implement hold this long before parking in `awaiting_ci`
- Optional: `DISPATCH_NOTIFY_HOOK` — command that reads a notify message on stdin
- Optional: `DISPATCH_HEAL_EVERY_TICKS` (default `5`) — health check cadence
- Optional: `DISPATCH_HEAL_STRIKES` (default `2`) — degraded verdicts before heal
- Optional: `DISPATCH_HEAL_COOLDOWN_MS` (default `1800000`) — min gap between heals
- Optional: `DISPATCH_STALL_AGE_MS` (default `1800000`) — age before a wait is stalled
- Optional: `DISPATCH_IMPROVE_HOUR` (default `9`) — local hour for daily self-improve
- Optional: `DISPATCH_IMPROVE_INTERVAL_MS` (default `86400000`) — min gap between improve runs
- Optional: `DISPATCH_BACKFILL_PARK_CLASS_INTERVAL_MS` (default `604800000`) — min gap between `maintain backfill-park-class` runs

## Start and stop

Operate the installed service with `fedor`. User commands:
[docs/user/commands.md](../../docs/user/commands.md). Install and setup:
[docs/user/install.md](../../docs/user/install.md),
[docs/user/setup.md](../../docs/user/setup.md).

On macOS the unit is launchd. Labels are `com.<app>.dispatch` plus
`com.<app>.dispatch-improve`, derived from the checkout directory name
unless the profile sets `serviceName`. A shared `com.fedor.dispatch` label
is not installed. On Linux it is a systemd user service plus a daily
improve timer. Stop the target repo's own dispatcher before sharing its
worktree registry. Reinstalling does not boot out a unit that is already
loaded under the old shared name.

```bash
fedor status
fedor status --instance <name>
fedor why <issue>
fedor pause
fedor resume
fedor stop
fedor start
```

`fedor status` prints daemon health, merge-queue depth, slots, and the
needs-you list. `fedor why` explains why one issue is waiting.

## Capacity and rate limits

In-flight slots (`DISPATCH_MAX_IN_FLIGHT`) include **`awaiting_ci`**, plus
`plan` / `implement` / `publishing` / running `provisioning`. Chat handoff,
`review`, `landing`, `needs_input`, `blocked`, and `awaiting_approve` do not
occupy capacity.

GitHub rate-limit errors pause the tick until the reset time recorded on
`registry.infra`. Main-guard can also pause claiming when `main` moves outside
the merge queue.

## Root-chat entry

Read [AGENTS.md](../../AGENTS.md) → **Main checkout and worktrees** before
editing from the main checkout on `main`.

### Default: file a ticket (no agent)

When the operator pastes a **new** product or repo change on the main
checkout on `main`, create one issue only:

```bash
gh issue create --title "<short title>" --body "<full request>"
```

Do **not** add `go`. Reply with the issue URL
and that implementation has not started. Status questions and dispatch actions
on an existing issue do not get a new issue.

### Explicit start

Run only after the operator explicitly asks to start that issue (`start`,
`implement it`, `начинай`, `сделай сейчас`, or the same intent). There is no
command that creates an issue and starts a slot at once. A person opens an
issue and starts it by the start label or `/go`.

### Worktree chats

Inside a linked worktree, implement there. Do not open another issue for the
same request. See `issue-worker` for `.dispatch/slot.json` takeover.

## Labels

| Label           | Who sets it    | Meaning                                                                                                                                                                  |
| --------------- | -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `go`            | human          | Ready to claim                                                                                                                                                           |
| `plan-required` | human          | Write a plan and wait for approval                                                                                                                                       |
| `approved`      | human          | Plan accepted (or comment `/approve`)                                                                                                                                    |
| `1. claimed`    | dispatcher     | Work in progress                                                                                                                                                         |
| `2. plan`       | dispatcher     | Waiting for plan approval                                                                                                                                                |
| `3. review`     | dispatcher     | Quality green; awaiting land                                                                                                                                             |
| `4. ready`      | dispatcher     | Landed on main; queued for release                                                                                                                                       |
| `land`          | human / intake | Enqueue on the merge queue when Quality is green                                                                                                                         |
| `needs-input`   | dispatcher     | Waiting for an operator reply                                                                                                                                            |
| `blocked`       | dispatcher     | Setup failed (`/retry` or `go` tries again), or CI budget spent including the last chance (`/retry` or `/new batch` sends one follow-up; a leftover `go` label does not) |

## Land

```bash
fedor land <issue>
```

`merge` is an alias for `land`. Intake ship also enqueues land. The merge
queue waits a quiet window so several `/land`s share one train, builds on
the `merge-queue` branch, waits for Quality, fast-forwards `main`, and
requests one Release when the queue empties. A red train classifies the
failed Quality run: shared `origin/main` failures go to a merge-queue
supervisor agent; multi-PR trains bisect only when combining the queued PRs
likely caused the failure. Dropped issues wear `mq-dropped` until they board
again, and the status comment shows merge-queue state.

## Working in the worktree

`issue-worker` covers chat takeover, `outcome.json`, and no CI polling. The
harness agent must not run `handoff`; that command is for a person taking the
worktree in chat. Agents do not merge `origin/main` every turn. Publish is
the dispatcher's job after `outcome.json`.

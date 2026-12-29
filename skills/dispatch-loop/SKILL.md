---
name: dispatch-loop
description: >-
  Runs the local GitHub issue dispatcher. Use when starting or operating the
  dispatch daemon, claiming issues labeled go, or checking dispatch status.
---

# Dispatch Loop

Local control plane for the target checkout. The loop is a
launchd agent on macOS and a systemd user service on Linux, not a Cursor
`/loop`. The service is bound to one instance named `<repo>-<hash>`. State
and worktrees live under `~/.fedor/<instance>/`. Settings and keys come
from files, never from the environment.

`fedor init` installs the service, and `fedor daemon run` runs the same loop
in the foreground. `fedor status` shows every instance, and `fedor why`
explains one task. `fedor dashboard` shows the instances to a person on a
local page, and `fedor dashboard --text` in the terminal. An agent reads
`fedor status --json` instead.

The dispatcher watches GitHub, opens slots, and starts harness sessions. It
does not edit the project tree itself. When `SDLC.md` or `.fedor/` changes
on the base branch, the loop keeps the last matched pair until the script
check and the agent comparison agree. The heartbeat does not wait for that
comparison. When the pair no longer matches, the service may open a pull
request that updates `.fedor/` only.

Architecture: [docs/architecture.md](../../docs/architecture.md).

## Prerequisites

- The harness of the selected adapter, installed and logged in
- `gh` authenticated to the target repository
- Instance settings in `~/.fedor/<instance>/settings/`
- Optional keys in the instance `secrets.env`

## Start and stop

User commands:
[docs/user/commands.md](../../docs/user/commands.md). Install and setup:
[docs/user/install.md](../../docs/user/install.md),
[docs/user/setup.md](../../docs/user/setup.md).

On macOS the unit is launchd. Service labels follow the instance name
`<repo>-<hash>`. On Linux it is a systemd user service. Two repositories
with the same directory name keep separate instance directories.

```bash
fedor status
fedor why <issue>
fedor dashboard --text
fedor pause
fedor resume
fedor stop
fedor start
fedor disable
fedor enable
fedor handoff
fedor release
fedor retry <issue> --reason "..."
```

`pause` and `resume` turn claiming off and on while the service observes.
`stop` and `start` control the service and leave agent sessions running.
`disable` and `enable` decide whether it starts at login. Each takes
`--instance <name>` or `--all --yes`. Add `--json` to read a result.

## Several instances

A ticket belongs to the instance that the comment and `fedor why <issue>`
name. The label `1. claimed` alone means nothing. To move a task, a person
with write access comments `/transfer <instance>` on the ticket; do not edit
`refs/fedor/` by hand. When an instance has been silent for a day, its tasks
get `needs-input`: start it again, or transfer them. A transfer that waits for
a write without an answer goes on after the same command once more. Suggest that only after you looked at the
pull request and the branch.

## A ticket that is not taken

`fedor why <issue>` names the reason. Do not work around it:

- **assigned to another person**: a person works on it. Only an assignee or a
  maintainer removes the assignment.
- **blocked by #12**: it starts by itself when that issue is closed.
- **an issue that this account cannot read**: a blocker in another repository.
  Give the account access, or remove the link on GitHub.

A person with write access hands over a pull request without an issue by the
comment `/take`. Pull requests from forks are refused. A Dependabot update lands
through the queue after `/land`; when its checks fail, `/take` gives it to an
agent. Do not write these comments for the operator without being asked.

## Stopped tasks

Recovery looks at tasks that stopped with `needs-input` or `blocked` and lets
those go on whose cause is gone. `fedor status` shows its last result. For a
look by hand, use the skill `blocked-recovery`. Turn it off with `recovery` in
`settings/service.json`.

## Capacity and rate limits

In-flight slots (`maxSlots` in instance `settings/service.json`) are tasks
that are running. A task waiting for CI, a retry, a person, a broken base
branch, landing, or a chat does not occupy capacity.

The machine has its own limit of agent sessions for all instances, five by
default. A task without a place waits for it, and `fedor status` says so.
Change it with `fedor tune --machine-sessions <number>` only when the operator
asks.

All instances of one GitHub account share its budget. Below the reserve they
take no new tickets. When it is used up, they send nothing until the reset time
that `fedor status` shows. No retry is spent. A push or a merge by a person never pauses claiming.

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

| Label           | Who sets it | Meaning                                                                                           |
| --------------- | ----------- | ------------------------------------------------------------------------------------------------- |
| `go`            | writer      | Ready to claim. The label counts only when a person with write access set it                      |
| `plan-required` | human       | Write a plan and wait for approval                                                                |
| `approved`      | human       | Plan accepted (or comment `/approve`)                                                             |
| `1. claimed`    | dispatcher  | Work in progress                                                                                  |
| `2. plan`       | dispatcher  | Waiting for plan approval                                                                         |
| `3. review`     | dispatcher  | Ready for review; awaiting land                                                                   |
| `land`          | human       | Ask to land when the repository rules allow it                                                    |
| `needs-input`   | dispatcher  | Waiting for an operator reply                                                                     |
| `blocked`       | dispatcher  | The automatic retries are over. Recovery looks at the task, and `/retry` or `fedor retry` goes on |

## Land

```bash
fedor land <issue or pull request>
fedor land <issue or pull request> --cancel
```

`/land` and the `land` label are the same request. It stays through fixes and
new commits. Landing needs CI. With CI off, a person merges on GitHub. The
dispatcher never requests a release. Drafts never land.

When the merge waits, one comment and `fedor why <issue>` say for what, and it
goes on by itself. After `needs-input` from landing, remove the cause and
comment `/land` again. Usual causes:

| Comment                                 | What to do                                                                       |
| --------------------------------------- | -------------------------------------------------------------------------------- |
| CI did not finish on `merge-queue`      | Let the workflow run on pushes to `merge-queue`                                  |
| The push to the base branch was refused | Set `landing.method` to `pull-request`, or name the hook's variable in `SDLC.md` |
| CI skipped this revision                | Let the job run on draft pull requests, then `/retry`                            |
| GitHub's own merge queue is needed      | Merge on GitHub. The task completes by itself                                    |

`fedor tune check` finds these before the first merge. The queue works in
`worktrees/merge-queue`, and a reviewer in `worktrees/review-<issue>`. Both
are made again when needed. Do not work there.

## Working in the worktree

`issue-worker` covers chat takeover, `outcome.json`, and no CI polling. The
harness agent must not run `handoff`; that command is for a person taking the
worktree in chat. Agents do not merge `origin/main` every turn. Publish is
the dispatcher's job after `outcome.json`. Unfinished work is a draft pull
request. Drafts never land. Closing an issue saves unmerged work before the
worktree is removed. The dispatcher never deploys or resets the operator's
checkout.

```bash
fedor retry <issue> --reason "..."
```

That command resets retry counts. When the dispatcher loop is running,
the task continues on the next heartbeat.

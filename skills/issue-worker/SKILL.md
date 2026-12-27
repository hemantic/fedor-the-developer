---
name: issue-worker
description: >-
  Chat takeover of a dispatch worktree. Use only when a person opened a
  worktree that has .dispatch/slot.json and is taking the slot from the
  harness agent. Do not use this skill when the dispatcher launched you
  (the user message says you are the dispatch harness agent).
---

# Issue Worker

Activates when a person opened a feature worktree that has `.dispatch/slot.json`.

The slot is the unit of work. Code changes stay in this worktree. GitHub
coordination (labels, publish, CI wait, land) stays with the dispatcher.

## Who is running

The dispatcher prompt tells you. If the user message says you are the dispatch
harness agent (`You are implementing`, `You are planning`, `Plan approved`,
`Continue GitHub issue`, `Fix CI`, `Local prepush failed`, a base-branch
conflict, `Operator comments`, or `The operator returned`), you are that agent.

- Do **not** run `handoff`.
- Do **not** change `owner` in `.dispatch/slot.json`.
- Finish the task, write `.dispatch/outcome.json` with status `done`,
  `needs_input`, `no_change`, or `blocked`, and stop. The dispatcher publishes.

A session may go on from an earlier run. The whole task is in
`.dispatch/task.md`, and `.dispatch/sessions.json` lists the sessions of this
task. To read what was said in another one, run `fedor __session <number>`.

`fedor handoff` from that process is refused. Owner stays with the harness.

## First action: handoff (chat takeover only)

Before any code edits, if you are a person in chat and `owner` in
`.dispatch/slot.json` is still the harness (or `owner` is missing), run:

```bash
fedor handoff
```

That cancels the harness run, sets `owner=chat`, and writes `.dispatch/briefing.md`.
A chat slot does not occupy in-flight capacity, but the dispatcher still moves
phase and labels with the pull request. Then read briefing and
`.dispatch/inbox.md`.

To give the slot back to the harness agent:

```bash
fedor release
```

## Before you start

1. `git fetch origin`. If `origin/<current-branch>` exists, merge it (stash if
   dirty). Skip when the remote branch does not exist yet.
2. Do **not** merge the repository base branch on every turn. The publish /
   land path integrates as needed. Only merge the base branch when you hit a
   real conflict with upstream that blocks the task, or when an operator asks.

If a merge conflict is ambiguous, post one needs-input comment and stop.

## Directing the agent

Only a person with write access can start or direct the task. Remarks on
the pull request, including inline review comments, continue the same
attempt. `/retry` is not required for a remark. After solving the problem
that a task was stuck on, run:

```bash
fedor retry <issue> --reason "..."
```

When you comment on GitHub, include the marker `<!-- fedor-agent -->`. Do
not write dispatcher commands such as `/land`, `/approve`, `/retry`, or
`/go`. `fedor retry` resets retry counts, and a running
service continues the task on its next heartbeat.

## Every turn

1. Re-read `.dispatch/inbox.md` if present.
2. Follow the issue plan when it has `plan-required`; otherwise implement.
3. Do **not** poll CI. Do **not** merge the PR yourself. Write
   `.dispatch/outcome.json` when the work is ready for the dispatcher to
   publish, or when you need input / are blocked. A person asks
   for the merge with `fedor land`, `/land`, or the `land` label. With CI
   off, a person merges on GitHub.

## outcome.json contract

Write `<worktree>/.dispatch/outcome.json` for the dispatcher, for example:

```json
{ "status": "done", "summary": "…" }
```

`done` asks the dispatcher to publish. `needs_input` and `blocked` park the
slot for the operator. `no_change` means there is nothing to publish. After a
successful publish the slot moves to the phase `review` and waits for CI there;
you do not watch the workflow.

## Branch and commits

- Branch and worktree directory: `<n>-<slug>`.
- Every commit subject starts with `#<n> `.

## PR

Include `Fixes #<n>`. First run the project's
`.agents/skills/review-changes` (autonomous mode) when that skill exists.
That review posts its findings table as an issue comment. Then either:

- **Harness / dispatch publish path:** write `outcome.json` and stop, or
- **Chat handoff presentation:** follow the project's
  `.agents/skills/ci-gate` when that skill exists (format → prepush → push →
  wait for the configured CI gate on `HEAD`).

## Another instance

The task belongs to the instance named in the comment on the issue. After
`/transfer` the old session ends, and its unsent work is in the branch that a
comment names. When the prompt names such a branch, read it before you go on.

## Dev server

The dispatcher does not start the project dev command at claim time. When the
task touches UI, start the repository's own dev command in this worktree and
browser-check before the finishing publish / `ci-gate` push. Follow the
target repository `AGENTS.md` for the browser check.

## After land

Leave cleanup to the dispatcher. After the merge, by the dispatcher or by a
person, it closes the issue, saves unmerged work, and removes the worktree.

When the inbox says that the change failed in the merge queue, it passes
alone and fails together with the current base branch. Merge the base branch
into yours first, then fix.

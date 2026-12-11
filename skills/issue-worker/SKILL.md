---
name: issue-worker
description: >-
  Chat takeover of a Zetique CRM dispatch worktree. Use only when a person
  opened a worktree that has .dispatch/slot.json and is taking the slot from
  the SDK agent. Do not use this skill when the dispatcher launched you
  (the user message says you are the dispatch SDK agent).
---

# Issue Worker

Activates when a person opened a feature worktree that has `.dispatch/slot.json`.

## Who is running

The dispatcher prompt tells you. If the user message says you are the dispatch
SDK agent (`You are implementing`, `You are planning`, `Plan approved`,
`Continue GitHub issue`, `Fix CI`, `Local prepush failed`, a base-branch
conflict, `Operator comments`, or `The operator returned`), you are that agent.

- Do **not** run `handoff`.
- Do **not** change `owner` in `.dispatch/slot.json`.
- Finish the task, write `.dispatch/outcome.json` with status `done`,
  `needs_input`, `no_change`, or `blocked`, and stop. The dispatcher publishes.

`cli.js handoff` from that process is refused. Owner stays `sdk`.

## First action: handoff (chat takeover only)

Before any code edits, if you are a person in chat and `owner` in
`.dispatch/slot.json` is still `sdk` (or `owner` is missing while `agentId`
is set), run:

```bash
FEDOR_REPO_ROOT="$(git rev-parse --path-format=absolute --git-common-dir | xargs dirname)" node packages/dispatch/cli.js handoff
```

That cancels the SDK run, sets `owner=chat`, and writes `.dispatch/briefing.md`.
A chat slot does not occupy in-flight capacity, but the dispatcher still moves
phase and labels with the pull request. Then read briefing and
`.dispatch/inbox.md`.

To give the slot back to the SDK agent:

```bash
FEDOR_REPO_ROOT="$(git rev-parse --path-format=absolute --git-common-dir | xargs dirname)" node packages/dispatch/cli.js release
```

## Before you start

1. `git fetch origin`. If `origin/<current-branch>` exists, merge it (stash if
   dirty). Skip when the remote branch does not exist yet.
2. Do **not** merge `origin/main` on every turn. The publish / land path
   integrates as needed. Only merge `main` when you hit a real conflict with
   upstream that blocks the task, or when an operator asks.

If a merge conflict is ambiguous, post one needs-input comment and stop.

## Every turn

1. Re-read `.dispatch/inbox.md` if present.
2. If the issue body has `## Product docs`, read the PRD before coding. When
   shipping, set the PRD to `Status: Shipped` and related capabilities to
   `live` in the same feature PR.
3. Follow the issue plan when it has `plan-required`; otherwise implement.
4. Do **not** poll CI. Do **not** merge the PR yourself. Write
   `.dispatch/outcome.json` when the work is ready for the dispatcher to
   publish, or when you need input / are blocked. Land with
   `cli.js land` / the `land` label / `/land` after Quality is green — not
   `gh pr merge`.

## outcome.json contract

Write `<worktree>/.dispatch/outcome.json` for the dispatcher, for example:

```json
{ "status": "done", "summary": "…" }
```

`done` asks the dispatcher to publish. `needs_input` and `blocked` park the
slot for the operator. `no_change` means there is nothing to publish. After a
successful publish
the slot moves to `awaiting_ci`; you do not watch the workflow.

## Branch and commits

- Branch and worktree directory: `<n>-<slug>`.
- Every commit subject starts with `#<n> `.

## PR

Include `Fixes #<n>`. First run the project's
`.agents/skills/review-changes` (autonomous mode). That review posts its
findings table as an issue comment. Then either:

- **SDK / dispatch publish path:** write `outcome.json` and stop, or
- **Chat handoff presentation:** follow the project's
  `.agents/skills/ci-gate` (format → prepush → push → wait for Quality
  workflow success on `HEAD`).

## Dev server

The dispatcher does not start `make dev` at claim time. When the task touches
UI, start it in this worktree and browser-check before the finishing publish /
`ci-gate` push. See **Browser check before review** in root `AGENTS.md`.

```bash
node packages/dispatch/cli.js dev <issue>
```

## Forward migrations

Shared MySQL: only forward migrations, empty `down()`, no
`migrate:rollback` / `migrate:fresh` / `db:wipe`. See `app/AGENTS.md`.

## After land

Prefer leaving cleanup to the dispatcher. Enqueue with `cli.js land` (or the
`land` label). After the merge queue fast-forwards `main`, the next tick adds
`4. ready` and removes the worktree.

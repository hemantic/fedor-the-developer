---
title: The dev server belongs to the application
summary: Starting, stopping, and choosing ports for a dev server are the application's own tooling. The dispatcher only runs the repository's worktree preparation command.
status: accepted
kind: architecture
updated: 2026-12-24
---

# The dev server belongs to the application

## Context

The code starts a dev server for a slot (`packages/dispatch/lib/dev.js`):
it picks ports 8001 and 5173, writes an App URL into the slot and into an
issue comment, and `cli.js stop-dev` stops it. Approved plans kept
`devCommand` and `stopDevCommand` in `.fedor/project.json` and planned a
machine-wide `ports.json` for dev servers. The operator settled on
2026-12-24 that a dev server is the application's business, like its
worktree setup scripts.

## Decision

1. **The dispatcher does not run a dev server.** It has no start or stop
   command for one, no `devCommand` or `stopDevCommand`, and no
   `stop-dev`.
2. **No ports.** The dispatcher does not choose, hold, or pass ports. A
   repository that runs several worktrees side by side solves ports in its
   own tooling.
3. **No App URL.** The dispatcher does not write an application address
   into the slot, a prompt, or an issue comment.
4. **Preparation stays.** The dispatcher runs the repository's worktree
   preparation command, as before. If the agent needs a running
   application, the repository's instructions tell it how to start one.

## Alternatives

- The dispatcher hands out free ports through variables and the
  application starts the server. The operator declined this.
- Keep `devCommand`, `stopDevCommand`, and a shared `ports.json`. The
  operator declined this.

## Consequences

- [Machine level](../plans/20261223-machine-level.md) no longer holds
  ports. The machine shares an agent limit and a GitHub budget.
- [Settings layers](../plans/20261222-settings-layers-and-setup.md) and
  [Clean boundaries](../plans/20261223-clean-boundaries.md) drop the dev
  server commands and ports.
- The consequence in
  [One command and strict settings](20261223-one-command-and-strict-settings.md)
  that the dispatcher passes dev server ports no longer applies.
- `dev.js`, `stop-dev`, the App URL in `handoff.js` and prompts,
  `docs/configuration.md`, and the dev server section of
  `skills/issue-worker` do not follow this yet.

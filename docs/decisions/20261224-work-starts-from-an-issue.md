---
title: Work starts from an issue
summary: There is no command that creates an issue and starts a slot at once. A person opens an issue and starts it by the start label or /go; ensure-triple and --carry go away.
status: accepted
kind: product
updated: 2026-12-24
---

# Work starts from an issue

## Context

The previous `ensure-triple` command created an issue, a branch, and a worktree and
started an agent at once, without the start label. `--detached` returned
before preparation ended, and `--carry` copied the operator's uncommitted
files into the new worktree. No released command covers it. The operator
settled on 2026-12-24 to drop it.

## Decision

1. **One way in.** Work starts from a GitHub issue that a person with
   write access starts by the start label or `/go`, under the
   repository's rules.
2. **No combined command.** `ensure-triple` is not part of the `fedor`
   inventory, and no released command replaces it.
3. **No carried files.** The dispatcher does not copy files from the
   operator's checkout into a slot. Work that already exists reaches a
   slot as a pushed branch or a pull request.

## Alternatives

- Keep the carry of files as a separate feature. The operator declined it.
- Make `ensure-triple` a `fedor` command. The operator declined it.

## Consequences

- `ensure-triple`, carry copying, and their section in
  `skills/dispatch-loop` leave with the old CLI.
- [Safety and work retention](../plans/20261223-safety-and-work-retention.md)
  no longer names `--carry` as a way to prepare a branch.

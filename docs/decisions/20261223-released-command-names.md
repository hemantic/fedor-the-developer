---
title: Released command names
summary: The released CLI uses fedor retry, why, handoff, release, pause, resume, and remove; without a start label, work starts on the GitHub comment /go.
status: accepted
kind: product
updated: 2026-12-23
---

# Released command names

## Context

[One command and strict settings](20261223-one-command-and-strict-settings.md)
makes `fedor` the only entry point and names `fedor status` and `fedor land 12`
as examples. User documentation lists the machine commands and the GitHub
comments `/land`, `/approve`, `/retry`, `/take`, and `/transfer`. It left the
exact names of retry, chat handoff, release, pause, remove, and start without
labels to be pinned when the CLI is consolidated.

The plans now need those names so that implementation and `docs/user/` can
match. The names below follow the current CLI verbs and the words already used
in the user pages. The operator accepted them as the contract on 2026-12-23.

## Decision

1. Instance and task commands of the released CLI include `fedor retry`,
   `fedor why`, `fedor handoff`, `fedor release`, `fedor pause`,
   `fedor resume`, and `fedor remove`, in addition to `fedor status` and
   `fedor land`.
2. When the repository uses no start label, and after the one-time minimal
   pass, a person with write access starts work with the GitHub comment `/go`.
   A repository may name another start command. `/go` is not a label.
3. `/pause`, `/resume`, and `/cancel` are not added.

## Alternatives

- Leave the names unpinned until stage 7. The user pages and the plans would
  keep describing operations without a command list.
- Use only GitHub comments for retry, pause, and chat handoff. Chat handoff
  and instance pause happen on the machine, not on the issue.

## Consequences

- [Settings and docs match](../plans/20261223-settings-and-docs-match.md)
  owns the full inventory.
- [docs/user/commands.md](../user/commands.md) lists these names.
- A later change of a released name needs a new decision.

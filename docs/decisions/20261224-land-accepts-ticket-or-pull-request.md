---
title: Land accepts a ticket or a pull request
summary: A land request may name a ticket or a pull request, and the same request works from the CLI, the land label, and the /land comment.
status: accepted
kind: product
updated: 2026-12-24
---

# Land accepts a ticket or a pull request

## Context

`fedor land` is documented with a ticket number. `/land` is already
accepted on an issue or a pull request. The current CLI can also enqueue
by branch or pull request number, which is not a released contract. The
operator settled on 2026-12-24 that land accepts a ticket or a pull
request, through the CLI, the label, or the comment.

## Decision

1. **Ticket or pull request.** A land request may name a ticket or a
   pull request. GitHub numbers them in one sequence, so the dispatcher
   resolves which one the number is.
2. **Three ways, same meaning.** The request works as `fedor land`, as
   the `land` label, and as the `/land` comment. Each way accepts both a
   ticket and a pull request.
3. **Same landing rules.** CI, write access, draft publication, and the
   repository landing method still apply. A pull request from a fork is
   still refused.
4. **No land by local branch name.** A local branch is not a land
   target.

## Alternatives

- Keep `fedor land` ticket-only, and leave pull requests to `/land`. The
  operator asked for the same three ways for both.
- Keep `land --branch` as a released path. A local branch is not the
  GitHub board.

## Consequences

- `docs/user/commands.md` and the command inventory must say that
  `fedor land` accepts a ticket or a pull request.
- The `land` label must be accepted on a pull request as well as on a
  ticket.
- `/take` remains the way to hand a pull request without an issue to the
  dispatcher for repair. Landing that pull request still follows this
  decision.
- `packages/dispatch/cli.js` `land --branch` does not follow this yet.

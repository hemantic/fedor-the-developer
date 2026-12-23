---
title: Plans and decisions live in docs
summary: Plans are kept in docs/plans/ and important decisions in docs/decisions/, one dated file each, and accepted decisions bind later sessions.
status: accepted
kind: technical
updated: 2026-12-22
---

# Plans and decisions live in docs

## Context

Work on the dispatcher spans many agent sessions. Reasoning that stays in a
chat is lost to the next session, which may then undo an earlier choice.

## Decision

- Plans are stored in `docs/plans/`, and architectural, product, and technical
  decisions in `docs/decisions/`.
- Each is a full document named `<yyyymmdd>-<title>.md`.
- A plan carries the status of its own preparation and execution, and may name
  other plans that must be finished before it starts.
- An accepted decision directs later sessions. Changing course takes a new
  decision.
- The rules for agents are in `AGENTS.md`. The formats are in the `README.md`
  of each directory.

## Alternatives

None were discussed.

## Consequences

- Status lives only in each file's header. There is no hand-kept index that
  could disagree with it.
- GitHub issues still carry the execution of work. A plan links to its issues
  and does not replace them.

---
title: Primary and side sessions in a slot
summary: A slot keeps one primary harness session and starts fresh side sessions for narrow fixes; the slot agent can read the other sessions of its task through an internal slot tool, not a fedor command.
status: accepted
kind: architecture
updated: 2026-12-24
---

# Primary and side sessions in a slot

## Context

The code already keeps several harness sessions for one task
(`packages/dispatch/lib/chats.js`): the first session of the slot is the
primary one, and fixes for CI, prepush, and conflicts start a fresh
session. The sessions are listed in `.dispatch/chats.json`, and the prompt
tells the agent to read another session with `cli.js chat <id>`. The
documents describe one session per task, and `docs/architecture.md` says
fixes resume the session. The operator settled this on 2026-12-24.

## Decision

1. **Primary session.** The first session of a slot is primary. Planning,
   implementation, comments from people, follow-ups, and returns after
   review findings continue it.
2. **Side sessions.** A fix of CI, of a prepush failure, or of a conflict,
   and a separate review start a fresh session with a narrow prompt. An
   interrupted side session is continued, not replaced by the primary one.
3. **Catalog.** The slot keeps the list of its sessions with role, kind,
   model, and start time, in the slot's `.dispatch/` directory.
4. **Reading other sessions.** The slot agent can read the text of another
   session of the same task when it needs it. The prompt carries the
   catalog, not the text. This is an internal tool of the slot. It is not
   part of the `fedor` inventory, help, or user documentation.
5. **Harness.** The catalog works through the adapter's `start`, `continue`,
   and `messages`, not through a check of the kind of harness.

## Alternatives

- One session per task, with every fix continuing it. Not chosen: the
  primary session's context grows, and narrow fixes are cheaper and more
  reliable with a short prompt.
- Let each repository's SDLC choose. Not chosen; the split is a property of
  the dispatcher.
- A released `fedor chat` command for people. Not chosen; people read
  sessions through their harness.
- No reading of other sessions; pass everything in the prompt. Not chosen:
  it makes every side prompt long.

## Consequences

- `docs/architecture.md` must say that fixes start side sessions.
- `cli.js chat` leaves with the old CLI. Its replacement is an internal
  slot entry, as [Tick is an internal detail](20261224-tick-is-internal.md)
  does for the tick.
- [CLI harness adapters](../plans/20261223-cli-harness-adapters.md) keeps
  the catalog working for every adapter.

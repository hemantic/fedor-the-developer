---
title: Commands need repository access
summary: The dispatcher acts on commands and instructions only from people with write access to the repository.
status: accepted
kind: product
updated: 2026-12-23
---

# Commands need repository access

## Context

Comments such as `/land` and `/approve`, and free text for the agent, are accepted
from any commenter who is not a bot. In a public repository a stranger can direct an
agent that works on the operator's machine. The operator settled this on 2026-12-23.

## Decision

The dispatcher acts on commands and instructions in comments only when the author has
write access to the repository. Access is asked from GitHub and is not guessed from
the text or the name.

## Alternatives

- A list of allowed names in the settings. It would repeat what GitHub already knows.
  It may be added later to narrow access further.

## Consequences

- `isOperatorComment` in `packages/dispatch/lib/comments.js` does not follow this yet.
- If access cannot be checked, the command is not carried out, and is checked again
  later.
- Labels act as commands too, and GitHub lets people with triage access set them. The
  plan for stage 1 of the
  [umbrella plan](../plans/20261222-dispatcher-target-architecture.md) must cover
  them.

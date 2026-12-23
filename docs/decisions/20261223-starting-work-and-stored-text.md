---
title: Starting work and stored issue text
summary: New and reopened issues start by the same rule of the repository, the text stored at the start is what was approved, edits by people without write access never reach the agent, and command labels count only from people with write access.
status: accepted
kind: product
updated: 2026-12-23
supersedes: 20261223-approved-text-and-command-labels.md
---

# Starting work and stored issue text

## Context

The first version of this decision made an outside edit wait for the operator's
confirmation. The operator settled on 2026-12-23 that the stored text is already the
confirmation, and that reopened issues follow the same rules as new ones. This extends
[Commands need repository access](20261223-commands-need-repository-access.md).

## Decision

1. Work on a reopened issue starts by the same rule as work on a new one. Reopening
   alone starts nothing unless the repository's rule says so.
2. When work starts, the dispatcher stores the issue text as it was when the issue was
   marked ready. The stored text is the approved one, and the agent works from it.
3. An edit by a person with write access is passed to the agent.
4. Any other edit does not reach the agent. There is no separate step to confirm it.
5. A label that acts as a command counts only when a person with write access set it.

## Alternatives

- Reading the current text on every run, as today. A stranger can then direct the
  agent.
- Holding an outside edit until the operator confirms it.
- A separate start rule for reopened issues.

## Consequences

- To bring in an outside edit, a person with write access comments on the issue or
  edits the text.
- The dispatcher must know who set a label and who edited an issue.
- Labels left from an earlier attempt must not start work. Today `1. claimed` stays on
  an unmerged closed issue, and the dispatcher adopts it after reopening.
- `claimGoIssues` and the observations in `packages/dispatch/lib/tick.js` look only at
  the label's presence and the current text. They do not follow this yet.

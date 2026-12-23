---
title: Approved issue text and command labels
summary: An agent works from the issue text as it was when the issue was marked ready, later edits by people without write access need the operator's confirmation, and command labels count only from people with write access.
status: superseded
kind: product
updated: 2026-12-23
superseded_by: 20261223-starting-work-and-stored-text.md
---

# Approved issue text and command labels

## Context

In a public repository the author of an issue can change its text after someone marked
it as ready. GitHub also lets people with triage access set labels, and labels such as
`go` and `land` act as commands. The operator settled both on 2026-12-23. This extends
[Commands need repository access](20261223-commands-need-repository-access.md).

## Decision

1. The agent works from the issue text as it was when the issue was marked ready.
2. An edit by a person with write access is passed to the agent.
3. Any other edit is shown to the operator and waits for confirmation. Until then the
   work continues from the earlier text.
4. A label that acts as a command counts only when a person with write access set it.

## Alternatives

- Reading the current text on every run, as today. A stranger can then direct the
  agent.

## Consequences

- The dispatcher must know who set a label and who edited an issue, and store the
  approved text.
- `claimGoIssues` and the observations in `packages/dispatch/lib/tick.js` look only at
  the label's presence and the current text. They do not follow this yet.

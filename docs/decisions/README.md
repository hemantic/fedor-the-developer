# Decisions

A decision records an important architectural, product, or technical choice
and directs every later session along it.

The rules for using decisions are in
[AGENTS.md](../../AGENTS.md#plans-and-decisions). This file defines the format.

## File name

`<yyyymmdd>-<decision-title>.md`: the creation date, then the title in
lowercase English words joined by hyphens. The name does not change
afterwards.

## Header

```yaml
---
title: Claims carry an owner
summary: The rule itself in one line, written so it can be followed directly.
status: proposed
kind: architecture
updated: 2026-12-22
---
```

| Field           | Meaning                                           |
| --------------- | ------------------------------------------------- |
| `summary`       | The rule, not the topic. Sessions read this first |
| `status`        | One of the statuses below                         |
| `kind`          | `architecture`, `product`, or `technical`         |
| `updated`       | Date of the last change                           |
| `supersedes`    | Earlier decision this one replaces, if any        |
| `superseded_by` | Later decision that replaced this one, if any     |

## Status

| Status       | Meaning                                                              |
| ------------ | -------------------------------------------------------------------- |
| `proposed`   | Waiting for the operator. Not binding                                |
| `accepted`   | The operator made this choice. Binding                               |
| `rejected`   | The operator declined it. Kept so it is not proposed again unchanged |
| `superseded` | Replaced by the decision in `superseded_by`. No longer binding       |

Only the operator accepts or rejects a decision. An agent records the status
on their word.

## Sections

```markdown
# <Title>

## Context

The problem, and the facts that limited the choice.

## Decision

The rule. Specific enough to tell whether a change follows it.

## Alternatives

What else was considered, and why it was not chosen.

## Consequences

What this requires of later work, what it rules out, and what it costs.
Name existing code or documents that do not follow it yet.
```

## List all decisions

```bash
grep -E '^(summary|status):' docs/decisions/2*.md
```

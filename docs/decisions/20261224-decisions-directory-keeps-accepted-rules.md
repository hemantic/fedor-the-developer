---
title: The decisions directory keeps accepted rules
summary: docs/decisions/ keeps only accepted decisions that still bind later work and agree with the specs, plans, and documentation; proposed, rejected, and superseded files are removed.
status: accepted
kind: technical
updated: 2026-12-24
---

# The decisions directory keeps accepted rules

## Context

The decisions directory had grown to include proposed, rejected, and
superseded files beside the rules that still bind later work. On
2026-12-24 the operator asked to keep only the current accepted decisions
that agree with the specs, plans, and documentation, and to delete the
rest.

## Decision

1. `docs/decisions/` keeps accepted decisions that still direct later
   work and agree with the Quint specs, the plans, and the living
   documentation.
2. A proposed, rejected, or superseded decision file is removed once that
   status is settled.
3. A later change of course is a new accepted decision. The replaced file
   leaves the directory.
4. A declined approach stays in the Alternatives of the decision that
   replaced it, when someone is likely to suggest it again.

## Alternatives

- Keep rejected and superseded files so they are not proposed again
  unchanged. The operator asked to remove them from the list.
- Keep proposed files until the operator answers. The operator asked to
  keep only current accepted rules.

## Consequences

- Later sessions read the remaining files as the binding set.
- A draft plan may still wait for an operator choice. That choice is
  recorded as a new accepted decision when it is made.
- [Plans and decisions live in docs](20261222-plans-and-decisions-in-docs.md)
  still requires one dated file per decision. This decision says which
  files stay.

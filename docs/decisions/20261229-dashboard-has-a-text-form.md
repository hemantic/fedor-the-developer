---
title: The dashboard has a text form
summary: "`fedor dashboard --text` shows in the terminal what the page shows, from the same snapshot; both only read, and a test keeps their content equal."
status: accepted
kind: product
updated: 2026-12-29
---

# The dashboard has a text form

## Context

The dashboard was [a local page](20261229-dashboard-is-local-and-only-reads.md)
only. A person on a remote machine or in a terminal had `fedor status`, which
does not follow changes and shows less. On 2026-12-29 the operator asked for a
text panel of this dashboard in the CLI.

## Decision

1. `fedor dashboard --text` is the same dashboard in another form. It uses the
   same snapshot and the same principles, and it changes nothing.
2. On a terminal it updates itself, and keys choose what is shown. In a pipe or
   with `--json` it prints once and ends, so an agent can read it.
3. What one form shows, the other shows too. One list of phrases is checked
   against both.
4. Text from GitHub and from agents loses its control characters before it
   reaches the terminal.

## Alternatives

- A separate command. It would be a second name for the same view.
- Making `fedor status` update itself. It asks GitHub for roles and other
  instances, so an open view would spend the budget.

## Consequences

- A new part of the snapshot needs a place in both forms.
- The wording exists twice, once for each form.

---
title: The dashboard is a local page that only reads
summary: "`fedor dashboard` shows the instances of one machine from local files and changes nothing; the page has its own principles and quality gates in dashboard/AGENTS.md."
status: accepted
kind: product
updated: 2026-12-29
---

# The dashboard is a local page that only reads

## Context

A web page for the dispatchers was written for the earlier implementation and
stayed on a branch. On 2026-12-29 the operator asked to move it to the present
system, with development principles and quality gates of its own.

## Decision

1. `fedor dashboard` serves the page while the command runs. It is no service
   of the machine.
2. The page is served to this machine only, changes nothing, and reads only
   local files.
3. The page shows what the program has decided. It computes no health and no
   state of its own.
4. The principles and gates of the page are in `dashboard/AGENTS.md`. They add
   to the rules of the repository and replace none.
5. [The availability dashboard](20261223-availability-dashboard-is-separate.md)
   stays a separate plan. This page shows the stored state. It sends no alert
   and does not present outages of the harness or GitHub as incidents.

## Alternatives

- Buttons that pause, retry, or merge. The earlier page had none, and each
  would need its own protection from foreign pages.
- Reading GitHub for the page. An open page would spend the budget of the
  instances.

## Consequences

- What only GitHub knows is missing on the page. `fedor status` shows it.
- A change of the stored state may need a change of the page. The shared sample
  makes a test fail then.

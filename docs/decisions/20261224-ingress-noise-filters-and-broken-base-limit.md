---
title: Ingress noise filters and the broken base branch issue
summary: Patterns that mark a source's problems as noise are repository Ingress settings, not code. The issue about a broken base branch is opened even when the limit of open collected issues is reached.
status: accepted
kind: product
updated: 2026-12-24
---

# Ingress noise filters and the broken base branch issue

## Context

`packages/intake/lib/sentry.js` drops `chrome-extension` frames and
`ResizeObserver loop` errors by patterns written in the code.
`packages/intake/lib/issues.js` opens the quality issue even when the
instance's `maxOpen` is reached. Neither was in plans or docs. The
operator settled both on 2026-12-24.

## Decision

1. **Noise filters are repository settings.** Patterns that mark a
   source's problems as noise live in `.fedor/ingress.json` for that
   source. The dispatcher has no built-in patterns, and the default list
   is empty.
2. **A broken base branch is not limited.** The one issue about a broken
   base branch is opened even when `maxOpen` is reached. It does not count
   toward that limit.

## Alternatives

- Remove the filter and leave noise to the source's own settings. Not
  chosen.
- Let the broken base branch issue wait under `maxOpen` like other
  sources. Not chosen: a red base branch holds all landing.

## Consequences

- [Clean boundaries](../plans/20261223-clean-boundaries.md) adds the filter
  setting and the exception from `maxOpen`.
- A repository that relies on today's built-in patterns gets them written
  into its `.fedor/ingress.json` before they are removed from the code.

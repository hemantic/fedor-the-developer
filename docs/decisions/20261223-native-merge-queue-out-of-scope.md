---
title: GitHub's native merge queue is out of scope
summary: The dispatcher supports its own queue and ordinary pull request merges, not GitHub's native merge queue.
status: accepted
kind: product
updated: 2026-12-23
---

# GitHub's native merge queue is out of scope

## Context

The dispatcher's own queue and GitHub's native queue have different semantics.
GitHub may enqueue a pull request instead of merging it when a target branch
requires the native queue. The operator explicitly excluded that workflow
for now.

## Decision

- `landing.method: queue` means the dispatcher's own queue.
  `landing.method: pull-request` means an ordinary merge through GitHub.
  Neither method supports a target branch that requires GitHub's native queue.
- Detect that requirement in setup and recheck it before a landing operation.
  Do not enqueue in the native queue, bypass repository rules, or report a
  queued PR as merged. If the rule cannot be verified, do not attempt landing
  until the requirement is known.
- Issue work and PR publication can continue. A person can use GitHub's
  supported merge path; the dispatcher treats the resulting merge as normal.

## Alternatives

- Integrate GitHub's `merge_group` lifecycle and observe the native queue.
- Use an administrative bypass when the native queue is required.

## Consequences

[Review and landing](../plans/20261223-review-and-landing.md) checks the
repository rule explicitly. Supporting the native queue needs a later
decision; the current roadmap makes no promise of it.

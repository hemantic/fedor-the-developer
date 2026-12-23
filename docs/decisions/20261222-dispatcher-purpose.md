---
title: Dispatcher purpose
summary: The dispatcher keeps autonomous work moving around GitHub, supports GitHub Flow in its real variety, and its copies on one machine coordinate instead of interfering.
status: accepted
kind: product
updated: 2026-12-22
---

# Dispatcher purpose

## Context

The dispatcher grew out of one consumer application. Its code still assumes
that application's branch, workflow names, merge path, and tools. The operator
stated the purpose on 2026-12-22, so that later work has a fixed point to
measure against.

## Decision

1. The dispatcher exists to keep autonomous work on the operator's
   applications continuous, using GitHub's tools.
2. It is an algorithmic form of GitHub Flow in all its practical variety, not
   of one fixed variant.
3. An operator can run several copies at once on one machine, for different
   repositories. The copies do not interfere with each other, and they
   coordinate their work.

## Alternatives

None were discussed. This records the stated purpose.

## Consequences

- An ordinary GitHub action by a person, such as merging a pull request with
  the button, is normal input and not a fault.
- A repository's process is configuration. A new branch name, workflow name,
  or merge method must not need a change to the core.
- A state that waits forever with nobody told is a defect.
- Isolation between copies is not enough. Shared limits and shared resources
  need an owner at machine level.
- The current code does not meet points 2 and 3. The work is planned in
  [20261222-dispatcher-target-architecture.md](../plans/20261222-dispatcher-target-architecture.md).
- Whether several dispatchers may serve the _same_ repository is not settled
  here. It is an open question in that plan.

---
title: Agents may write to GitHub
summary: Agent sessions keep their access to GitHub and may write there themselves; do not take gh away from them to protect commands.
status: accepted
kind: product
updated: 2026-12-23
---

# Agents may write to GitHub

## Context

The dispatcher and its agents use the
[account that is logged in to `gh`](20261223-landing-needs-ci-and-release-belongs-to-ci.md).
An agent's comment without a marker therefore looks like the operator's. It was
proposed to take `gh` away from agent sessions and let only the dispatcher post. The
operator declined this on 2026-12-23.

## Decision

Agent sessions may write to the repository on GitHub themselves, including comments.

## Alternatives

- Sessions without a `gh` login, which hand their text to the dispatcher for posting.
  Declined.

## Consequences

- Agent comments are told apart by their marker, which the agent adds because its
  instructions say so. Nothing enforces it.
- An agent that leaves the marker out, or writes `/land`, is taken for the operator.
  Instructions can make this unlikely but cannot rule it out.

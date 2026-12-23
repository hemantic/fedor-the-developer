---
title: Write access is enough to start and direct work
summary: Any GitHub user with write access to the repository may start work, request a transfer, or direct the task after transfer; only the current claim owner executes those instructions.
status: accepted
kind: product
updated: 2026-12-23
---

# Write access is enough to start and direct work

## Context

[Commands need repository access](20261223-commands-need-repository-access.md)
already sets the access check for commands. With several instances, it still
needed to be clear whether task ownership or the identity of the person who
started the task limits who can direct it.

## Decision

1. Any GitHub user with write access to the repository may start work through
   the repository's start rule. They need not be the operator, assignee, or
   author of the issue. This authorizes the request; it does not skip the
   repository's other eligibility rules.
2. The same access is enough to request `/transfer <instance>` and to give
   instructions or edit the task after a transfer. The original requester
   need not consent, and their identity grants no exclusive right. Only the
   current owning instance acts on instructions for that claim; access to
   direct a task does not grant another instance the right to execute it.
3. Use the existing GitHub access check and command-label rules. If access
   cannot be verified, do not act until it can be checked. The configured
   Ingress auto-start is a separate path authorized by the repository.

## Alternatives

- Restrict start or transfer to the person who installed the dispatcher, to
  the assignee, or to the original requester.
- Let every instance that receives an authorized instruction act on it.

## Consequences

- A writer who did not start or own the task can direct it after transfer;
  triage or read access is not enough.
- This checks repository authority, not whether an instruction came from a
  person at a keyboard. The shared-account limitation in
  [Agents may write to GitHub](20261223-agents-may-write-to-github.md) remains.
- The [safety](../plans/20261223-safety-and-work-retention.md) and
  [owned claims](../plans/20261223-owned-claims.md) plans cover these cases.

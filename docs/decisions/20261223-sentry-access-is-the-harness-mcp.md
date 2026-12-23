---
title: Sentry access is the harness MCP
summary: To read Sentry, the user connects the Sentry MCP in the development application that the instance uses; Fedor stores no Sentry login of its own.
status: accepted
kind: product
updated: 2026-12-23
---

# Sentry access is the harness MCP

## Context

User documentation told a person with a Sentry account to log in to Sentry
through the harness. The operator corrected this on 2026-12-23: the step is
to connect the Sentry MCP in the development application.

## Decision

1. User documentation tells the reader to connect the Sentry MCP in the
   development application used by the instance: Cursor, Claude Code, Codex,
   BB, or another supported harness.
2. Fedor does not offer its own Sentry login and does not store a Sentry
   token. A collector reaches Sentry only through a harness session that
   already has that MCP.
3. If that MCP is missing or no longer answers, the collector reports the
   problem. It does not treat the failure as an empty list of errors.

## Alternatives

- A Sentry login or token inside Fedor. Already declined in
  [Collecting work through the harness](20261223-collecting-work-through-the-harness.md).

## Consequences

- [docs/user/sentry.md](../user/sentry.md) follows this wording.
- The same harness-MCP rule already covers other outside sources. This
  decision names Sentry because that is the path the operator corrected.

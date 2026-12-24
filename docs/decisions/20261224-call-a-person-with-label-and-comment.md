---
title: Call a person with a label and a GitHub comment
summary: The dispatcher calls a person with a ticket label and a GitHub comment; a notify hook may be added later.
status: accepted
kind: product
updated: 2026-12-24
---

# Call a person with a label and a GitHub comment

## Context

[Recover blocked work](20261223-recover-blocked-work.md) says labels on
the ticket are enough and that no other channel is required. The current
code also writes `notify.log` and can run `DISPATCH_NOTIFY_HOOK`. The
operator settled on 2026-12-24 that a person is called through a label
and a GitHub comment, and that a hook will be added later.

## Decision

1. **Two channels now.** When the dispatcher needs a person, it puts the
   matching label on the ticket and writes a GitHub comment that says
   what is needed.
2. **No other channel is required yet.** A local notify log and a notify
   hook are not part of the current product contract.
3. **A hook comes later.** A notify hook may be added in a later change.
   Until that change is decided, the dispatcher does not depend on one.

## Alternatives

- Keep labels as the only required channel, as the earlier recovery
  decision said. The operator asked for the GitHub comment as well.
- Keep `DISPATCH_NOTIFY_HOOK` as a current operator surface. The operator
  deferred the hook.

## Consequences

- This adds the GitHub comment to the calling rule in
  [Recover blocked work](20261223-recover-blocked-work.md). Labels stay
  required.
- `packages/dispatch/lib/notify.js` and `DISPATCH_NOTIFY_HOOK` do not
  follow this yet.
- User pages that say labels are how a person is called also need the
  GitHub comment.

---
title: Task transfer is atomic
summary: Transfer a task by a conditional update of its existing claim; the old owner cannot mutate the shared task after transfer and the new owner cannot act before it.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Task transfer is atomic

## Context

[Owned claims](20261223-several-dispatchers-per-repository.md) requires atomic
acquisition. Giving a task to another instance needs the same guarantee,
including when the old instance loses contact with GitHub and later returns.

## Decision

1. A transfer changes the owner of the existing attempt in one conditional
   update on the shared claim. It is not a release followed by a new claim.
   At most one competing transfer of the same claim version can succeed.
2. The handover has a recoverable boundary. The receiver cannot start or
   publish before the transfer commits. Before it commits, prevent new
   dispatcher writes for the old ownership generation and settle or verify
   its in-flight operations on the shared task. If their effect is unknown,
   keep the transfer pending. A stale claim observation or silence is not
   authorization to write.
3. Use a confirmed remote checkpoint. If the previous owner is silent and
   has no unresolved shared writes, a repository writer can transfer the
   task from the last confirmed checkpoint. Unpushed work on the old machine
   is not part of that checkpoint and must be preserved separately if the
   old owner returns. A task held by a chat still needs explicit release
   before a dispatcher agent can take it.

## Alternatives

- Delete and recreate the claim during a transfer. This creates a window
  for another instance to claim it.
- Let the new owner start as soon as the old owner is silent or a comment
  appears, without settling pending operations.

## Consequences

- Provisioning, publishing, landing admission and execution, and cleanup
  check the attempt and ownership generation. The old owner may only rescue
  its unpublished work separately after transfer, not overwrite the shared
  task's branch or PR.
- The guarantee applies to dispatcher-controlled work. It does not revoke
  the independent GitHub access that users and agents already have.
- The [owned claims plan](../plans/20261223-owned-claims.md) defines the
  handover states and the concurrency and crash cases to verify.

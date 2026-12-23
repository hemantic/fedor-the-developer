---
title: Restart the dispatcher without rolling back work
summary: Restart services without restarting live sessions; switch versions behind a write barrier, and reconcile current work before resuming after restart or rollback.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Restart the dispatcher without rolling back work

## Context

[Distribution and updates](20261223-distribution-and-updates.md) already
requires live sessions to finish on their starting version and a bad service
version to be rolled back. It does not say how to preserve results or GitHub
changes made during the switch. The operator accepted the proposed contract
below.

## Decision

1. **Keep the session.** A service restart is not a session restart. Persist
   the run ID, attempt, owner, adapter's recovery handle, and starting
   version separately from the service PID. Keep the worktree and a durable
   result until reconciled. A restarted service reattaches or reads the
   durable outcome before freeing a place or launching a replacement.
2. **Switch behind a write barrier.** Keep one durable update transaction
   for the machine. Stop starting new sessions and dispatcher-owned
   mutations, and settle or record outstanding writes before switching
   versions. Do not wait for live agents to end. Preserve their outputs,
   prepare state migrations without replacing the old state, and start new
   services in verification mode. Allow normal writes only after the new
   services have verified local state and recovery.
3. **Rollback the service, not the work.** If verification fails, return to
   the prior executable and compatible state, then reconcile live sessions,
   late results, in-flight operations, and current GitHub state before normal
   work resumes. Do not restore worktrees, GitHub refs, or pull requests to
   earlier contents. A later manual downgrade must preserve progress recorded
   since activation; refuse it with a reason if current state cannot be
   converted without losing work.
4. **Recover after interruption.** A host reboot can end local sessions;
   preserve their worktrees and retry only after confirming the prior run is
   no longer live. Resume an interrupted version switch from its durable
   state. If an operation's outcome or session ownership is uncertain, keep
   the work and reconcile it before issuing another write or run.

## Alternatives

- Wait for every session to finish before upgrading. This violates the
  accepted no-wait requirement.
- Restore a periodic snapshot whenever a new version fails. This can
  discard late results and cannot undo writes already received by GitHub.

## Consequences

- Machine capacity follows actual sessions, not service-process lifetimes.
- An outage of GitHub or the harness is not on its own a failed version
  check. Services may keep observing locally, but mutations for unreconciled
  tasks stay paused.
- The [update plan](../plans/20261223-distribution-and-updates.md) specifies
  the switch, activation checks, and recovery cases to test on macOS and Linux.
  This concerns the dispatcher binary and state, not consumer deployments.

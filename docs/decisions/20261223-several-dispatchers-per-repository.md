---
title: Several dispatchers per repository
summary: Several dispatchers may serve one repository from any machine; a claim is atomic and names its instance, tickets are divided by labels with one general instance for the rest, one instance lands, and the tasks of a silent instance wait for the operator.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Several dispatchers per repository

## Context

A claim is only the label `1. claimed` today, so any dispatcher treats it as its own.
[Instance identity](20261223-instance-identity-and-limits.md) therefore allows one
instance per repository until claims have an owner. The operator settled the target on
2026-12-23.

## Decision

1. Several dispatchers may serve one repository, on one machine or on several. They can
   differ in specialization and harness.
2. A claim names the instance that holds it. The name is shown in the comment that the
   dispatcher writes when it starts a task. There are no labels for owners.
3. A claim is made by an operation on GitHub that only one instance can win.
4. Each instance has a list of labels that it takes. One instance is general and takes
   everything else, so no ticket is left without someone to take it.
5. When an instance has been silent for a day, its tasks are not handed over
   automatically. Another instance marks them with `needs-input`, and the operator
   decides whether to wait or to transfer them.
6. One instance per repository lands work. It is chosen during setup, and the others
   pass it their finished pull requests. While it is off, landing waits.

## Alternatives

- One dispatcher per repository for good.
- The GitHub assignee as the owner. Several instances can share one account.
- Automatic transfer after a time limit. Part of the work may exist only on the machine
  that is off.
- A merge queue in every instance. Two queues for one base branch disturb each other.

## Consequences

- Instances need a way to announce themselves on GitHub and show that they are alive.
- When the only instance of a repository is off, nobody can report it on GitHub.
- `planReconcile` and `applyReconcile` in `packages/dispatch/lib/reconcile.js` adopt any
  claimed issue, and `provision.js` records the claim after the worktree is set up. They
  do not follow this yet.
- Setup may add a second instance once the
  [plan](../plans/20261223-owned-claims.md) is done.

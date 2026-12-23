---
title: Dispatchers on one machine
summary: Instances on a machine coordinate through locked files in ~/.fedor, share one agent limit in turn and one GitHub budget per account, run from an installed version instead of a checkout, and improve the dispatcher once per machine, off by default.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Dispatchers on one machine

## Context

Services on one machine know nothing about each other. Each has its own limit of five
tasks, all of them usually spend the budget of one GitHub account, and all run from the
operator's checkout of this repository. The operator settled the target on 2026-12-23.

## Decision

1. **Coordination.** Instances share files with locks under `~/.fedor`. There is no
   extra service, so one that fails does not stop the others.
2. **Agent limit.** The machine has one limit, five by default, which setup offers to
   change. The limit of each instance stays and works within it.
3. **Sharing.** When places are short, instances with work ready get them in turn.
4. **GitHub budget.** It is counted per account. Below 20% no new tickets are taken, and
   started tasks continue. When it is used up, all instances of that account wait for the
   reset.
5. **Self-improvement of the dispatcher.** It runs once per machine, in its own worktree,
   and its result is a pull request. It is off by default.
6. **Installed version.** Services run from an installed version of the dispatcher, not
   from a checkout. A command updates it: it waits for current runs to end and restarts
   the services. The waiting was replaced by
   [Distribution and updates](20261223-distribution-and-updates.md).

## Alternatives

- A separate service that coordinates the others.
- Running services from the operator's checkout, as today. Switching a branch there
  changes the code that the next agents run on.

## Consequences

- Changes made in a checkout of this repository reach the services only through an
  update.
- All services on a machine use one version, because they share files.
- `runImprove` and the paths in `packages/dispatch/lib/`, and
  `scripts/dispatch-launch.sh`, do not follow this yet. The improvement agent works
  directly in the checkout that all services run from.
- The approved
  [setup plan](../plans/20261222-settings-layers-and-setup.md) installs services, so it
  installs them from a version from the start.

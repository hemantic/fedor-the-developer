---
title: Distribution and updates
summary: Versions are released by CI on GitHub once a day, machines install them by themselves after a day's delay, services restart without waiting for agents, and a version that does not work is undone.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Distribution and updates

## Context

The operator wants to run the dispatcher on several machines, also without its source code,
and to offer it to others. Nobody should have to visit a machine to update it. The operator
settled these points on 2026-12-23.

## Decision

1. **Source.** Versions are GitHub Releases of this repository. A machine needs no source
   code.
2. **Automatic updates.** The services check for a new version and install it by
   themselves. This is one setting for the machine, on by default, and setup asks about it.
   The command `fedor` turns it on and off, and can update at once.
3. **No waiting for agents.** Running sessions finish on the version that they started
   with, while the services restart on the new one.
4. **Delay.** A machine installs a version one day after its release, by default. The
   operator can shorten the delay for a machine, also to zero. A bad release can be
   withdrawn before it reaches the others.
5. **Releases.** Once a day if something has changed and CI is green, or by hand when it is
   urgent. Only CI publishes.
6. **Incompatible changes.** The new version converts settings and state and keeps a copy.
   When a person has to decide something, the machine stays on its version and opens an
   issue with `needs-input`.
7. **Going back.** When a new version does not work, the machine returns to the earlier one
   by itself.
8. **Skills.** A skill installer is for the first installation. After that, skills are updated
   together with the dispatcher. The first-install path was replaced by
   [Minimal self-contained runtime](20261223-minimal-self-contained-runtime.md).

This replaces the waiting for current runs in point 6 of
[Dispatchers on one machine](20261223-dispatchers-on-one-machine.md). The rest of that
decision stays.

## Alternatives

- A language package registry. That is one more account that can publish code to all machines.
- Updating at once everywhere. A bad release would reach every machine before anybody
  notices.
- Waiting for running sessions. A session can take two hours, and no new work starts
  meanwhile.
- Each service updating itself on its own. Services of one machine share files and have to
  use one version.

## Consequences

- Whoever can publish a release runs code on every machine that updates itself. Access to
  releases needs the same care as access to those machines.
- Two versions work side by side for some time: old sessions with new services, and
  machines with different versions in one repository. Shared files and records need a format
  that both understand.
- On Linux the unit has to leave agents running when the service stops. Today systemd would
  end them.
- An update cannot change `.fedor/` in a repository. A new version has to understand the
  old names there.

---
title: Minimal self-contained runtime
summary: An installed version carries its own runtime and dependencies, a machine needs only version control, repository access, and a harness, and the first install does not require a separate runtime or package manager.
status: accepted
kind: architecture
updated: 2026-12-25
---

# Minimal self-contained runtime

## Context

The operator wants a new person to install the dispatcher with as few extra
programs as possible. Earlier plans required a separate runtime on the
machine and obtained setup through a package-manager path. That made the
runtime and its package manager part of the product install, even though
the dispatcher only needs them to run its own code.

The operator settled that an installed version must be self-contained.
The implementation language is not fixed by this decision.

## Decision

1. **Self-contained install.** An installed version includes the runtime
   it needs, the dispatcher's code, and its production dependencies.
   Services, the starter, and `fedor` run that bundled runtime. They do
   not use a runtime from `PATH` or from the machine.
2. **Machine requirements.** After the archive is on the machine, the
   dispatcher itself needs version control, a writable `~/.fedor`, and
   the usual account tools of the operating system. Work on a repository
   still needs repository access, logged in with write permission, and a
   supported harness. The target repository may need its own tools; those
   belong to that repository. The install itself also needs `gh`, as
   [Every install requires gh](20261225-every-install-requires-gh.md) says.
3. **What is not bundled.** The release does not bundle version control,
   the repository client, or a harness. It does not update those
   programs.
4. **First install.** A person obtains the platform archive from the
   release host, verifies it, and runs the install command. That command
   installs the starter, the self-contained version, and the skills. A
   skill-installer path may remain extra for a machine that already has
   the tools it needs. It is not required.
5. **Updates.** A new version brings its own runtime. Updating the
   dispatcher updates the runtime it runs. The machine's own runtime, if
   any, is left alone.
6. **Development.** A checkout of this repository may still use a local
   runtime. That requirement belongs to development, not to an installed
   release.

This replaces the earlier first-install requirement of a skill-installer
path in [Distribution and updates](20261223-distribution-and-updates.md)
and [One command and strict settings](20261223-one-command-and-strict-settings.md).
The rest of those decisions stays.

## Alternatives

- Require a separate runtime on every machine. A new user then installs
  and maintains a runtime the dispatcher could have carried.
- Rewrite the dispatcher only to get a single binary. The operator asked
  for a self-contained install instead.
- Bundle version control, the repository client, or a harness as well.
  Those programs have their own installers, logins, and updates. The
  dispatcher uses them; it does not own them.
- Keep a skill-installer path as the only first install. That path needs
  extra tools before the dispatcher is present.

## Consequences

- Release archives grow by the size of the bundled runtime, and there is
  still one archive per platform.
- Setup checks for version control, repository access, a harness, and a
  writable `~/.fedor`. It does not ask a new user to install a runtime.
- The service manager starts the bundled runtime by absolute path inside
  the installed version. A different runtime on the machine cannot change
  what the service runs.
- Harness platform files, when a chosen harness needs them, ship inside
  the same archive. CLI harness adapters reduce how much the installed
  product depends on one SDK.
- The approved setup and distribution plans have to match this decision.

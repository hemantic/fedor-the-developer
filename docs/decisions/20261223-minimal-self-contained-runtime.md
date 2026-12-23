---
title: Minimal self-contained runtime
summary: The dispatcher stays on Node for now, an installed version carries its own Node runtime and dependencies, a machine needs only git, gh, and a harness, and the first install does not require npx or a separate Node.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Minimal self-contained runtime

## Context

The operator wants a new person to install the dispatcher with as few extra
programs as possible. The current plans keep Node as the implementation
language, but they also require Node 22 on the machine and obtain the setup
skill with `npx skills`. That makes Node, npm, and npx part of the product
install, even though the dispatcher only needs them to run its own code.

The operator settled on 2026-12-23 that the language stays Node for now, and
that an installed version must be self-contained.

## Decision

1. **Language.** The dispatcher stays on Node for now. A later rewrite is a
   separate decision.
2. **Self-contained install.** An installed version includes the Node runtime
   it needs, the dispatcher's code, and its production dependencies. Services,
   the starter, and `fedor` run that bundled runtime. They do not use a Node
   from `PATH`, nvm, or the system.
3. **Machine requirements.** After the archive is on the machine, the
   dispatcher itself needs `git`, a writable `~/.fedor`, and the usual
   account tools of the operating system. Work on a repository still needs
   `gh`, logged in with write access, and a supported harness. The target
   repository may need its own tools; those belong to that repository.
4. **What is not bundled.** The release does not bundle `git`, `gh`, or a
   harness. It does not update those programs.
5. **First install.** A person obtains the platform archive from GitHub
   Releases, verifies it, and runs `fedor setup`. That command installs the
   starter, the self-contained version, and the skills. `npx skills` may
   remain an extra path for a machine that already has Node. It is not
   required.
6. **Updates.** A new version brings its own runtime. Updating the dispatcher
   updates the Node it runs. The machine's own Node, if any, is left alone.
7. **Development.** A checkout of this repository may still use a local Node
   22 or later. That requirement belongs to development, not to an installed
   release.

This replaces point 8 of
[Distribution and updates](20261223-distribution-and-updates.md) and point 5
of [One command and strict settings](20261223-one-command-and-strict-settings.md),
insofar as they require `npx skills` for the first installation. The rest of
those decisions stays.

## Alternatives

- Require Node 22 on every machine, as the earlier plans wrote. A new user
  then installs and maintains a runtime the dispatcher could have carried.
- Rewrite the dispatcher in another language to get a single binary. The
  operator kept Node for now and asked for a self-contained Node install
  instead.
- Bundle `git`, `gh`, or a harness as well. Those programs have their own
  installers, logins, and updates. The dispatcher uses them; it does not
  own them.
- Keep `npx skills` as the only first install. That path needs Node and npm
  before the dispatcher is present.

## Consequences

- Release archives grow by the size of the Node runtime, and there is still
  one archive per platform.
- Setup checks for `git`, `gh`, a harness, and a writable `~/.fedor`. It
  does not ask a new user to install Node.
- launchd and systemd start the bundled runtime by absolute path inside the
  installed version. A different Node on the machine cannot change what the
  service runs.
- `@cursor/sdk` still brings platform files. They ship inside the same
  archive. CLI harness adapters reduce how much the installed product
  depends on that SDK.
- The approved
  [setup](../plans/20261222-settings-layers-and-setup.md) and
  [distribution](../plans/20261223-distribution-and-updates.md) plans have
  to match this decision. Current install docs, `npx skills` as the only
  first path, and the setup check for Node 22 do not follow it yet.

---
title: One-command install
summary: A person or an agent installs Fedor with one command and no extra programs; from a GitHub checkout the same command also sets up that application, missing gh or a harness stops with setup instructions, and the install page is enough for an agent to finish the job.
status: accepted
kind: product
updated: 2026-12-25
---

# One-command install

## Context

The operator settled the first-run path on 2026-12-24. The approved plans
still asked a new person to download a platform archive, verify it, unpack
it, and run `fedor setup`. Connecting a repository was a second step. The
operator wants one command, a check of the directory where that command
runs, checks of `gh` and of known harnesses, and an install page that an
agent can follow to the end.

## Decision

1. **One command.** Installation is one command. It needs no separate runtime, package manager,
   package runner, system package manager, or checkout of this repository. The command downloads
   the platform release, verifies it, and installs Fedor. A machine still
   uses the programs the operating system already has for HTTPS download
   and unpacking.
2. **Directory of the call.** The installer looks at the directory from
   which the command was run. If that directory is a local checkout of a
   GitHub repository, it installs Fedor on the machine and then sets up the
   dispatcher for that application. If it is not, it only installs Fedor
   globally.
3. **`gh`.** The installer checks that `gh` is present and logged in. If
   not, it stops before repository setup and tells the person or the agent
   to install `gh` and log in first. The check was extended to every
   install by [Every install requires gh](20261225-every-install-requires-gh.md).
4. **Harness.** The installer checks for harnesses it knows. If exactly one
   ready harness is present, it uses that one. If several are present and
   the install is for an application, it asks which one to use. If none is
   ready, it stops and tells the person or the agent to install and log in
   to a supported harness first.
5. **Install page.** A person can copy the address of the install
   instruction page to an agent. That page contains the instructions the
   agent needs to finish the install correctly, including the one command,
   the directory rule, the `gh` and harness checks, and what to ask the
   person.

This replaces point 5 of
[Minimal self-contained runtime](20261223-minimal-self-contained-runtime.md)
and the first-install procedure in
[Distribution and updates](20261223-distribution-and-updates.md). The rest
of those decisions stays. `gh` and a harness are still not bundled. Global
install of Fedor itself still needs `git` and a writable `~/.fedor`.
Repository work still needs `gh` with write access and a supported harness.

## Alternatives

- Keep the archive download, manual verification, and `fedor setup` as the
  documented first path. The operator asked for one command.
- Always install only globally, and connect a repository later. The
  operator asked the installer to set up the application when the command
  runs inside its checkout.
- Continue repository setup without `gh` or without a harness, and leave
  the instance unusable. The operator asked the installer to stop and
  propose setting those up first.
- Pick a harness silently when several are present. The operator asked to
  ask which one to use when the install is for an application.
- Leave agent install to whatever the agent infers from a human page. The
  operator asked for instructions an agent can follow to the end.

## Consequences

- The release publishes the one-command installer together with the
  platform archives. The installer, not the person, verifies the archive.
- `fedor setup` remains the command that continues setup after Fedor is on
  the machine. The first user-facing install is the one command on the
  install page.
- Running the same command again from another application checkout sets up
  that application on a machine that already has Fedor.
- Readiness requires a CLI trial run. Cursor SDK is no longer a harness, as
  [Cursor runs only through its CLI](20261225-cursor-runs-only-through-its-cli.md)
  says.
- User pages, the setup plan, and the distribution plan have to match this
  decision. The current archive steps in `docs/user/install.md` do not
  follow it yet.

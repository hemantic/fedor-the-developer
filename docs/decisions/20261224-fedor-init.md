---
title: fedor init connects a repository
summary: After Fedor is on the machine, fedor init connects a repository: it checks gh, the harness, and the checkout, warns when dispatchers are already running, adopts existing SDLC and CI when they are there, and lets the person refuse a new configuration.
status: accepted
kind: product
updated: 2026-12-24
---

# fedor init connects a repository

## Context

The operator settled on 2026-12-24 how a repository is connected after Fedor
is already installed. The current pages still tell a person to rerun the
one-command installer, or to use `fedor setup`. The operator wants a
dedicated command, the same required checks, a warning when dispatchers
are already running, and a clear order for SDLC configuration and CI.

## Decision

1. **Command.** Connecting a repository when Fedor is already on the
   machine is `fedor init`, run from that repository's checkout.
2. **Required checks.** `fedor init` checks that the directory is a GitHub
   checkout, that `gh` is present and logged in with write access, and
   that a known harness is ready. If exactly one harness is ready, it uses
   that one. If several are ready, it asks which one to use. If `gh` or a
   harness is missing, it stops and tells the person or the agent to set
   that up first.
3. **Dispatchers already running.** If `fedor init` sees dispatchers
   already running, it warns. Changing parameters of an existing instance
   is done with another command, not with `fedor init`.
4. **SDLC configuration.** `fedor init` checks the repository's SDLC
   configuration and the state of the GitHub repository.
   - If a ready configuration is already there, it takes that
     configuration.
   - If there is no ready configuration, and the repository is already set
     up well, it offers to create the configuration from what the
     repository already has.
   - If neither is true, it offers to set the repository up from scratch
     for the base process.
     The person can refuse.
5. **CI.** `fedor init` checks whether the repository already has CI. If
   CI is present, it takes that CI.

The one-command installer still puts Fedor on the machine. When that
installer runs from an application checkout, it then runs `fedor init`.
When Fedor is already installed, the person or the agent runs `fedor init`
directly.

This adds `fedor init` to the released command names. It replaces the
reconnect path that reran the one-command installer or used `fedor setup`
as the first connect command. `fedor setup` remains the command that
continues or changes an existing instance.

## Alternatives

- Keep reconnecting by rerunning the install command. The operator asked
  for `fedor init`.
- Let `fedor init` also change an existing instance. The operator asked it
  to warn and point to another command when dispatchers are already
  running.
- Always draft a new process, even when the repository already has SDLC
  files or a working GitHub setup. The operator asked to take a ready
  configuration, and otherwise to offer creating one from the repository
  or from the base process.
- Leave CI off even when the repository already has CI. The operator asked
  to take CI when it is present.
- Force the offered configuration. The operator said the person can
  refuse.

## Consequences

- User pages, the setup plan, the install plan, and the command inventory
  have to name `fedor init`.
- An agent given the setup page must be able to run `fedor init` and
  follow its questions.
- Adopting existing CI turns the dispatcher CI block on for that
  repository and maps the workflow and job that already run. A repository
  with no CI keeps the CI block off unless the person later turns it on.
- A refusal is recorded. `fedor init` does not write a configuration the
  person declined.

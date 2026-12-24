---
title: Tune changes an existing instance
summary: The command that continues or changes an existing dispatcher instance is fedor tune; fedor tune check prints the readiness report.
status: accepted
kind: product
updated: 2026-12-24
---

# Tune changes an existing instance

## Context

The operator named two commands on 2026-12-24: `fedor init` connects a
repository, and the earlier name `fedor setup` continues or changes an
instance that already exists. The operator then asked to rename that
second command to `fedor tune`.

## Decision

1. **Change an instance.** Continuing an unfinished connection, and
   changing parameters of an existing instance, is `fedor tune`.
2. **Readiness report.** `fedor tune check` prints the readiness report.
   It does not start an agent for the check itself.
3. **What stays.** `fedor init` remains the command that connects a
   repository. The install command, the setup page, and the setup skill
   keep their names.

This replaces the command name `fedor setup` in
[fedor init connects a repository](20261224-fedor-init.md) and in the
consequence of
[One-command install](20261224-one-command-install.md) that left
`fedor setup` as the command after Fedor is on the machine. The rest of
those decisions stays.

## Alternatives

- Keep `fedor setup` as the command name. The operator asked for `tune`.
- Rename the setup page, the setup skill, and every use of the word
  setup. The operator renamed the command that changes an existing
  instance.

## Consequences

- User pages, the command inventory, and the plans name `fedor tune` and
  `fedor tune check`.
- `fedor init` still warns and points to `fedor tune` when the repository
  already has an instance.

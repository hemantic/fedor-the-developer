---
title: Repository rules are read when the configuration is prepared
summary: The dispatcher reads branch rules from GitHub once, while it prepares the configuration and checks it against SDLC.md. SDLC.md decides what the dispatcher does but cannot lift a rule that GitHub enforces.
status: accepted
kind: architecture
updated: 2026-12-24
---

# Repository rules are read when the configuration is prepared

## Context

[SDLC.md overrides GitHub repository settings](20261224-sdlc-overrides-github-repository-settings.md)
says to read a setting from GitHub when possible and to let `SDLC.md` win.
It did not say when to read, or what "win" means for a rule that GitHub
enforces on its side. The operator settled both on 2026-12-24.

## Decision

1. **When.** Base branch rules and repository merge settings are read from
   GitHub once, while the configuration is prepared and checked against
   `SDLC.md`: in `fedor init`, in `fedor tune` and `fedor tune check`, and
   in the comparison that runs when `SDLC.md` or `.fedor/` changes on the
   base branch. The service does not read them on start, on a schedule, or
   before each landing.
2. **What priority means.** `SDLC.md` decides what the dispatcher itself
   does: what landing waits for, which method it uses, and what it sets for
   the repository's hooks. It cannot lift a rule that GitHub enforces. When
   GitHub refuses a write that `SDLC.md` allows, the refusal is reported as
   a mismatch between the two, and a person is called.
3. **Unknown is not absent.** A rule GitHub did not let the account read is
   recorded as unknown. Only `SDLC.md` can fill it.

## Alternatives

- Read on service start and on a schedule. The operator chose one read at
  configuration time.
- Recheck every rule before each landing write. Not chosen; GitHub enforces
  its rules at the write anyway.
- Let `SDLC.md` priority mean bypassing GitHub, for example with an admin
  account. The operator declined this.

## Consequences

- [GitHub's native merge queue is out of scope](20261223-native-merge-queue-out-of-scope.md)
  still requires a recheck of that one rule before a landing operation,
  because a merge request on such a branch may be enqueued instead of
  refused. That recheck stays until the operator decides otherwise.
- A rule added on GitHub after configuration is seen by the dispatcher only
  when GitHub refuses a write, or at the next `fedor tune check`.
- [Settings layers and service setup](../plans/20261222-settings-layers-and-setup.md)
  reads and combines the rules.
  [Review and landing](../plans/20261223-review-and-landing.md) uses them.

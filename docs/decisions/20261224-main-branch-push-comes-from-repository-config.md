---
title: Permission to update the base branch comes from repository config
summary: Whether the dispatcher may update the base branch is taken from the repository and SDLC.md, compiled into configuration, and that configuration has priority for the running dispatcher.
status: superseded
kind: architecture
updated: 2026-12-24
superseded_by: 20261224-sdlc-overrides-github-repository-settings.md
---

# Permission to update the base branch comes from repository config

## Context

The merge queue currently sets `ALLOW_MAIN_PUSH` to `0` or `1` around its
own git operations. That name is a hook convention of one consumer
repository. The dispatcher must not invent a private switch for moving
the base branch. The operator settled on 2026-12-24 that the rule comes
from the repository and `SDLC.md`, from which the configuration is made,
and that the configuration has priority.

## Decision

1. **The repository owns the rule.** Whether the dispatcher may update
   the base branch, and any hook or protection that guards that update,
   belongs to the repository.
2. **The sources are the repository and `SDLC.md`.** Setup and later
   checks read those sources and compile the rule into `.fedor/`.
3. **The configuration has priority.** The running dispatcher follows
   the compiled configuration. It does not keep a hardcoded
   `ALLOW_MAIN_PUSH` of its own.
4. **No private environment contract.** The dispatcher does not rely on
   an undocumented variable in the target checkout to decide whether it
   may move the base branch.

## Alternatives

- Keep setting `ALLOW_MAIN_PUSH` in dispatcher code. That ties landing to
  one repository's hooks.
- Read `SDLC.md` with an LLM on every land. The dispatcher already works
  from compiled configuration.
- Let the dispatcher ignore repository hooks and always push. That would
  fight the repository's own protection.

## Consequences

- `packages/dispatch/lib/land.js` and `packages/dispatch/lib/mq-failure.js`
  do not follow this yet.
- [Settings layers](20261222-settings-layers.md) still makes `SDLC.md` the
  source and `.fedor/` its compiled form. This decision names the compiled
  configuration as what the running dispatcher obeys when it updates the
  base branch.
- A repository whose hooks expect `ALLOW_MAIN_PUSH` must put that contract
  into `SDLC.md` and `.fedor/`. The dispatcher then follows that compiled
  rule.

---
title: SDLC.md overrides GitHub repository settings
summary: If a repository setting such as branch protection can be read from GitHub, the dispatcher reads it; the decision in SDLC.md has priority; if GitHub cannot be read, only SDLC.md remains.
status: accepted
kind: architecture
updated: 2026-12-24
supersedes: 20261224-main-branch-push-comes-from-repository-config.md
---

# SDLC.md overrides GitHub repository settings

## Context

The previous decision said that permission to update the base branch comes
from the repository and `SDLC.md`, and that the compiled configuration has
priority. The operator corrected that on 2026-12-24: GitHub is a source
when the setting can be read, and `SDLC.md` wins.

## Decision

1. **Read GitHub when possible.** If a repository setting such as branch
   protection can be read from GitHub, the dispatcher reads it.
2. **`SDLC.md` has priority.** When the text in `SDLC.md` and the GitHub
   setting disagree, the dispatcher follows `SDLC.md`.
3. **If GitHub cannot be read, only `SDLC.md` remains.** The dispatcher
   does not invent a fallback from local hooks, environment variables, or
   its own defaults for that setting.
4. **Configuration still carries the compiled process.** `.fedor/` remains
   the compiled form of `SDLC.md` for the algorithm. It does not outrank
   `SDLC.md`.

## Alternatives

- Give the compiled configuration priority over `SDLC.md`. The operator
  declined this.
- Follow GitHub even when `SDLC.md` says otherwise. The operator declined
  this: the process text wins.
- Ignore GitHub and read only `SDLC.md`. The operator asked to read GitHub
  when the setting is available.

## Consequences

- [Permission to update the base branch comes from repository config](20261224-main-branch-push-comes-from-repository-config.md)
  is superseded.
- `packages/dispatch/lib/land.js` and `packages/dispatch/lib/mq-failure.js`
  still set `ALLOW_MAIN_PUSH` themselves and do not follow this yet.
- [GitHub's native merge queue is out of scope](20261223-native-merge-queue-out-of-scope.md)
  still forbids landing when that requirement cannot be verified. This
  decision does not let `SDLC.md` turn the native queue on.

---
title: Settings and instruction layers
summary: SDLC.md describes the process in free form, .fedor/ is that process compiled into configuration for the algorithm, and ~/.fedor/<instance>/ holds one service's own parameters.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Settings and instruction layers

## Context

The process of working on an application was split between code, JSON fragments,
and documents. The loader knows two layers, and they exclude each other:
`FEDOR_CONFIG_DIR` replaces `<repo>/.fedor/` instead of adding to it
(`packages/core/src/config.js`). The settings of one installed service sit in
`templates/examples/` of this repository.

The operator described the layers on 2026-12-22 and settled the relation between
`SDLC.md` and `.fedor/` on 2026-12-23.

## Decision

| Layer                   | Place                  | Holds                                                                                                       |
| ----------------------- | ---------------------- | ----------------------------------------------------------------------------------------------------------- |
| Repository instructions | Anywhere in the tree   | How to work with this code, in any format. Loaded when work in a slot starts                                |
| Process description     | `SDLC.md` in the root  | Free-form instructions for agents: how tickets are created, labelled, and changed; tasks, pull requests, CI |
| Repository settings     | `<repo>/.fedor/`       | The process compiled into structured parameters, shared by every service connected to the repository        |
| Instance settings       | `~/.fedor/<instance>/` | Settings, instructions, and other parameters of one service                                                 |
| Defaults                | This repository        | Used for whatever the repository or the operator left out                                                   |

1. `SDLC.md` is the source. `.fedor/` is derived from it, so that the dispatcher
   can work by algorithm and does not need an LLM to read the process.
2. The two files do not repeat each other, or repeat as little as possible.
3. No script writes into `SDLC.md`. The check goes the other way: it verifies
   that the configuration matches the description.
4. Timeouts and retries belong to the instance, never to the repository.
5. When `.fedor/` no longer matches `SDLC.md`, a running service continues with
   its current configuration, tells the operator, and offers a pull request with
   the fix.

## Alternatives

- `.fedor/` as the source, with a script writing its values into a marked block
  of `SDLC.md`. The operator declined this on 2026-12-23.
- Stopping the service on a mismatch. An agent finds mismatches, and its reading
  can be wrong.
- Reading `SDLC.md` with an LLM while the service runs. This is slower, and the
  same text could be understood differently each time.

## Consequences

- When the process changes, `SDLC.md` changes first and `.fedor/` follows.
- `FEDOR_CONFIG_DIR`, `PROFILE`, and settings in `templates/examples/` lose
  their role as service configuration. Existing installations need a migration.
- The exact rules for dividing content are in
  [20261223-sdlc-and-config-split.md](20261223-sdlc-and-config-split.md).
- The work is planned in
  [20261222-settings-layers-and-setup.md](../plans/20261222-settings-layers-and-setup.md).

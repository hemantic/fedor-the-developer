---
title: Instance identity and limits
summary: An instance is named <repo>-<hash>, works from the operator's checkout, is the only one for its repository for now, starts after the setup pull request is merged, can be specialized through its own AGENTS.md, self-heals only its own settings, and gives agents minimal permissions.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Instance identity and limits

## Context

Services are told apart by the checkout's directory name today, so two
repositories with the same directory name share state. The operator settled the
points below on 2026-12-23.

## Decision

1. **Name.** `<repo>-<hash>`, for example `example-app-7f3a2c`. The hash is short,
   random, created once at setup, and never recalculated. The name is used for the
   directory, the service label, logs, commands, and later the owner of a claim.
2. **Working copy.** The instance uses the operator's existing checkout. It does
   not make its own clone.
3. **One per repository.** Setup does not add a second instance for a repository
   until claims have an owner. It offers to change the existing one.
4. **Start.** Repository files from setup go into one pull request. The service is
   installed paused and starts claiming after that pull request is merged.
5. **Self-heal.** It may change timeouts, retries, the model, and its own notes for
   agents, with history and undo. It never edits the operator's instructions. A
   cause in the repository or in the dispatcher becomes an issue there.
6. **Permissions.** An unattended session gets the narrowest mode in which it can
   edit files, run project commands, and use the network. Full access is used only
   when the operator chooses it during setup.
7. **Specialization.** Each instance has its own `AGENTS.md` with the operator's
   instructions for agents. Setup creates it empty. The operator can fill it in or
   connect another file instead. It adds to the repository's process and does not replace
   it: if they conflict, the repository wins.

## Alternatives

- `<owner>-<repo>` as the name. The operator preferred a hash to the owner.
- A hash of machine parameters. The operator allowed either kind. A random one was
  chosen because machine parameters can change, and would be equal for two
  instances on one machine.
- A separate clone for each instance. Declined for now to keep setup simple.

## Consequences

- The name does not show the owner, so lists and status show the full repository
  next to it.
- The dispatcher must not change the branch or files of the checkout. Existing code
  that does so, such as the deploy train's `git reset --hard`, does not follow this
  yet.
- Existing code gives full access: BB defaults to `full`, Cursor CLI runs with
  `--force --sandbox disabled`, and the reviewer runs Codex without a sandbox. All
  three must change. Moving an existing service asks the operator which permissions
  to keep.
- Moving the checkout means running setup again to update its path.
- An instance on another machine is not visible to setup until services announce
  themselves on GitHub. Until then setup asks the operator.

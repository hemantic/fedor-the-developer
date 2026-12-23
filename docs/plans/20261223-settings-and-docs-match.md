---
title: Settings and docs match
summary: Every documented setting works, every command acts on the right repository, and tests keep the documents true.
status: approved
updated: 2026-12-23
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261223-owned-claims.md
  - 20261223-choosing-work.md
  - 20261223-machine-level.md
  - 20261223-clean-boundaries.md
  - 20261223-cli-harness-adapters.md
  - 20261223-review-and-landing.md
  - 20261223-distribution-and-updates.md
  - 20261223-blocked-recovery-skill.md
decisions:
  - 20261223-one-command-and-strict-settings.md
  - 20261222-settings-layers.md
  - 20261223-minimal-self-contained-runtime.md
  - 20261223-released-command-names.md
---

# Settings and docs match

## Goal

An operator can follow the documents word for word. Whatever they describe works, and
whatever does not work is reported instead of ignored.

## Current state

From the comparison on 2026-12-22 and the code read on 2026-12-23. Items marked (run) were
confirmed by calling the functions.

- `maxSlot` instead of `maxSlots` loads without an error, and the value is dropped (run).
- These settings have no effect: `ciGate`, `capacityPhases`, `labels`, `apiKeyEnv`, all of
  `prompts.json` and `ship-gate.json`, and most limits and switches in `intake.json`.
- `land`, `merge`, and `queue` in `packages/dispatch/cli.js` take the repository from the
  current directory and ignore `FEDOR_REPO_ROOT` (run).
- The code reads about fifty environment variables.
- The status command without `PROFILE` can show another configuration than the one the
  service runs with.
- `docs/architecture.md` does not name the phase `awaiting_series`.
- The help of `packages/intake/cli.js`, and the lists of paths in `ship-gate.js` and in
  the example, still name `scripts/intake` and `scripts/dispatch`.
- The same part is called Intake in the code and Ingress in the documents.
- The modules for metrics, status, and BB were not part of the comparison.

## Scope

Included: what the other stages leave of the points above.

Each stage updates the documents for its own changes. This one checks the whole.

Left out: collecting metrics, dashboards, and how the dispatcher is distributed and
updated ([Distribution and updates](20261223-distribution-and-updates.md)).

## Design

### The command

Extend the initial `fedor` entry point from
[stage 0](20261222-settings-layers-and-setup.md#readiness-checks)
to cover what both `cli.js` files do now. For a repository-scoped command,
the order for finding the instance is:

1. `--instance`.
2. A worktree of a task. It belongs to exactly one instance.
3. A checkout that exactly one instance uses.

Otherwise the command lists the instances and stops without writing.
Machine-wide commands do not infer a target from the working directory:
`fedor status` with no `--instance` is machine-wide,
`fedor status --instance <name>` shows that instance, and `fedor update`
and `fedor autoupdate` act on the machine. Worktree-specific commands must
resolve the task as well as the instance before acting.

The old commands are removed, not kept as aliases. Prompts and skills use the new ones from
the same change on.

The inventory below is the released CLI and the GitHub comments the dispatcher
accepts. Earlier stages may introduce a command before this consolidation; this
stage owns the final names and the removal of `make`, `PROFILE`, and both
`cli.js` files. The names follow
[Released command names](../decisions/20261223-released-command-names.md)
and [docs/user/commands.md](../user/commands.md).

Machine commands, which do not infer a target from the working directory:

| Command | Does |
| --- | --- |
| `fedor setup` | Installs from the archive on first run and continues instance setup |
| `fedor setup check` | Prints the readiness report; does not start an agent for the check itself |
| `fedor status` | Shows every instance, occupied places, GitHub budget, and version |
| `fedor autoupdate` | Shows whether automatic updates are on, the delay, and the last check |
| `fedor autoupdate on` / `off` | Turns automatic updates on or off |
| `fedor autoupdate on --delay 0` | Sets the delay in hours |
| `fedor update --check` | Shows what would be installed |
| `fedor update` | Installs the newest version now |
| `fedor update --back` | Returns to the previous version if current state can be kept |
| `fedor update --to 1.4.0` | Installs that version and stays on it |
| `fedor update --unpin` | Follows releases again |

Instance and task commands:

| Command | Does |
| --- | --- |
| `fedor status --instance <name>` | Detailed status of one instance |
| `fedor land 12` | Asks to merge ready task 12 when the repository rules allow it |
| `fedor retry 12` | Resets retries and continues the task |
| `fedor why 12` | Explains why a task is standing |
| `fedor handoff` | Gives the current worktree's slot to a chat |
| `fedor release` | Returns a chat-held slot to the agent |
| `fedor pause` | Stops claiming; the service still observes |
| `fedor resume` | Turns claiming on again |
| `fedor remove` | Removes the instance after its tasks end or are transferred |

GitHub comments, accepted only from a person with write access:

| Command | Where | Does |
| --- | --- | --- |
| `/go` | issue | Starts work when the repository uses no start label, and after the minimal pass |
| `/land` | issue or pull request | Asks to merge. With CI off, answers that a person merges |
| `/approve` | issue | Approves a plan when the repository requires one |
| `/retry` | issue | Resets retries and continues the task |
| `/take` | pull request | Hands a pull request without an issue to the dispatcher |
| `/transfer <instance>` | issue | Transfers the task to another instance of the same repository |

`/pause`, `/resume`, and `/cancel` are not added.

### Settings

- The schema is strict at every level. An error names the file, the setting, and the
  closest known name.
- A service that cannot start because of an error writes it to the log and the status, and
  tries again when the file changes.
- The schema holds a description of every setting. The tables in `docs/configuration.md`
  are generated from it.

### Checks of the documents

| Test fails when                                                            |
| -------------------------------------------------------------------------- |
| a setting has no reader or no description                                  |
| code reads a setting or a key from the environment                         |
| a documented `fedor` invocation does not exist in the released CLI         |
| a command, GitHub comment, artifact path, or default in `docs/user/` is missing from the product or differs from it |
| a link or a path in a document does not exist                              |
| `docs/architecture.md` lacks a phase that the code has, or has another one |

Check runnable operator and agent examples, not descriptions of removed
commands in the plans' historical sections.

### Ingress

The package, the service, the skill, and the state directory change their names. Labels and
markers on existing issues are still recognized, so nothing is collected twice.
Migrate the installed collector under the same instance and updater
registration. Preserve whether it was enabled or paused, and do not leave
both the old and new units active. Retain the source state and any
pending issue writes across the rename.

### End-to-end verification

The owning stages implement and test the behavior. This stage exercises it
through the documented CLI and GitHub workflow, using the decisions as the
expected results:

- **First run:** from a clean account, follow normal setup with CI and
  separately opt in to minimal setup. After the self-contained release, that
  account has no separate Node, npm, or npx. Ordinary setup creates only the
  nine default labels, or maps the repository's own names. In the minimal
  path, start only eligible unlinked backlog items; interrupt the pass,
  resume it, and finish a PR by hand. After that pass, a new issue waits for
  `/go`. Verify that absent labels do not imply opt-in.
- **Handover:** two instances receive a transfer of an in-progress task.
  Change SDLC while it is in that phase, let the old instance return, and
  check that only the new owner advances it. The saved version governs the
  rest of that phase; the next phase checks the active one.
- **Publication and landing:** recover unfinished work as a draft. Verify
  that drafts, stale checks, and requirements for GitHub's native queue
  cannot produce an automated merge. Observe a human merge normally.
  Reproduce a batch failure with a green base and record why it is not a
  confirmed base failure.
- **Version change:** follow the documented recovery path with a live session
  and a pending GitHub write. With both services installed, verify that
  restart or rollback neither consumes a result twice nor creates a duplicate
  PR or collector issue.

## Steps

- [ ] Review the modules for metrics, status, and BB, and add what is found to this plan.
- [ ] Complete `fedor` instance resolution and move the remaining commands to
      the inventory above, including `retry`, `why`, `handoff`, `release`,
      `pause`, `resume`, and `remove`.
- [ ] Move prompts, skills, and documents to `fedor`. Remove `make`, `PROFILE`, and
      `scripts/dispatch-launch.sh`.
- [ ] Make the schema strict, with errors that help, and keep the last valid settings.
- [ ] Remove the environment variables. Put what is still needed into files or options.
- [ ] Connect or remove every setting that still has no effect.
- [ ] Rename Intake to Ingress, with the state of existing installations.
- [ ] Generate the settings tables, and describe the metrics file.
- [ ] Add the tests of the documents.
- [ ] Run the documented end-to-end scenarios and link the results from
      Progress.
- [ ] Remove `apm.yml`, and the example `lampa-classes` once its service has moved.
- [ ] Read all documents from the start against the running system, and correct them.
- [ ] Check `docs/user/` against the released commands, artifacts, and defaults.

## Acceptance

- [ ] A person who did not work on the dispatcher sets up a repository and lands a first
      ticket with the documents alone.
- [ ] Repository-scoped commands that accept `--instance` resolve the same
      target from the checkout, worktree, or explicit selection. An ambiguous
      checkout changes nothing. Machine status and updates keep machine scope.
- [ ] Outside any repository, `fedor land 12` changes nothing and lists the instances.
- [ ] A misspelled setting keeps a service from starting, and names the right one. The same
      mistake in a running service leaves it working and is reported.
- [ ] Setting any of the old variables changes nothing.
- [ ] Every test of the documents fails on a deliberate mistake.
- [ ] An existing installation keeps its Ingress state, and opens no second issue for a
      known problem. Renaming its collector does not start a second unit or
      reactivate a paused one.
- [ ] The end-to-end cases above pass without using an undocumented command
      or making manual edits to dispatcher state.
- [ ] Every command and GitHub comment in `docs/user/commands.md` exists in
      the released CLI or dispatcher, and a documented default matches the
      shipped default.

## Progress

- 2026-12-23: Draft written after the operator settled the command, the settings, and the
  names.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Assigned final CLI consolidation and documented workflows to
  this stage; added cross-stage acceptance for the latest decisions.
- 2026-12-23: First-run verification now follows the self-contained install:
  a clean account does not need a separate Node or `npx`.
- 2026-12-23: User documentation listed machine commands and left several
  instance commands unnamed. This plan now pins the released `fedor` and
  GitHub command inventory, including `/go`, `retry`, `why`, `handoff`,
  `release`, `pause`, `resume`, and `remove`.
- 2026-12-23: The operator accepted those names as the contract. User pages
  now list them.

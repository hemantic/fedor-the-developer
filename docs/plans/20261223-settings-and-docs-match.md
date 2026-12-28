---
title: Settings and docs match
summary: Every documented setting works, every command acts on the right repository, and tests keep the documents true.
status: in_progress
updated: 2026-12-28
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
  - 20261224-cli-flags-and-help.md
decisions:
  - 20261223-one-command-and-strict-settings.md
  - 20261222-settings-layers.md
  - 20261223-minimal-self-contained-runtime.md
  - 20261223-released-command-names.md
  - 20261224-fedor-init.md
  - 20261224-tune-command.md
  - 20261224-cli-flags-and-help.md
  - 20261224-cli-for-agents-and-people.md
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
- `land`, `merge`, and `queue` take the repository from the
  current directory and ignore `FEDOR_REPO_ROOT` (run).
- The code reads about fifty environment variables.
- The status command without `PROFILE` can show another configuration than the one the
  service runs with.
- `docs/architecture.md` does not name the phase `awaiting_series`.
- The previous command help, and the example path lists, still named the
  old intake and dispatch scripts.
- The same part is called Intake in the code and Ingress in the documents.
- The modules for metrics, status, and BB were not part of the comparison.

## Scope

Included: what the other stages leave of the points above.

Each stage updates the documents for its own changes. This one checks the whole.

Left out: running Prometheus, shipping dashboards, and how the dispatcher is
distributed and updated
([Distribution and updates](20261223-distribution-and-updates.md)).
The Prometheus text file and the operator's collector are in
[Prometheus metrics](20261224-prometheus-metrics.md).

## Design

### The command

Extend the initial `fedor` entry point from
[stage 0](20261222-settings-layers-and-setup.md#readiness-checks)
to cover what both previous command-line entries do now. For a repository-scoped command,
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
stage owns the final names and the removal of the install scripts,
the profile switch, and both previous command-line entries. The names follow
[Released command names](../decisions/20261223-released-command-names.md)
and [docs/user/commands.md](../user/commands.md).

Machine commands, which do not infer a target from the working directory:

| Command                                     | Does                                                                                                                                             |
| ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| `fedor tune`                                | Continues an unfinished connection or changes an existing instance                                                                               |
| `fedor tune check`                          | Prints the readiness report; does not start an agent for the check itself                                                                        |
| `fedor status`                              | Shows every instance: service running or stopped, claiming or paused, login start, running sessions, occupied places, GitHub budget, and version |
| `fedor pause --all` / `fedor resume --all`  | Stops or starts claiming on every instance; services still observe                                                                               |
| `fedor stop --instance <name>` / `--all`    | Stops the instance services; live sessions keep running                                                                                          |
| `fedor start --instance <name>` / `--all`   | Starts the instance services; claiming stays as it was                                                                                           |
| `fedor disable --instance <name>` / `--all` | Stops the services and keeps them from starting at login                                                                                         |
| `fedor enable --instance <name>` / `--all`  | Lets the services start at login                                                                                                                 |
| `fedor autoupdate`                          | Shows whether automatic updates are on, the delay, and the last check                                                                            |
| `fedor autoupdate on` / `off`               | Turns automatic updates on or off                                                                                                                |
| `fedor autoupdate on --delay 0`             | Sets the delay in hours                                                                                                                          |
| `fedor update --check`                      | Shows what would be installed                                                                                                                    |
| `fedor update`                              | Installs the newest version now                                                                                                                  |
| `fedor update --back`                       | Returns to the previous version if current state can be kept                                                                                     |
| `fedor update --to 1.4.0`                   | Installs that version and stays on it                                                                                                            |
| `fedor update --unpin`                      | Follows releases again                                                                                                                           |

Repository connect command, which reads the working directory:

| Command                               | Does                                                             |
| ------------------------------------- | ---------------------------------------------------------------- |
| `fedor init`                          | Connects a repository after Fedor is on the machine              |
| `fedor init --harness <name>`         | Chooses `cursor-cli`, `claude-code`, `codex`, or `bb`            |
| `fedor init --config ready`           | Takes the configuration already in the repository                |
| `fedor init --config from-repository` | Creates the configuration from the repository's existing process |
| `fedor init --config base`            | Creates the base process                                         |
| `fedor init --config minimal`         | Chooses the explicit minimal path                                |
| `fedor init --config refuse`          | Refuses the offered configuration and creates no instance        |
| `fedor init --ci` / `--no-ci`         | Takes existing CI, or leaves the CI block off                    |
| `fedor help`, `fedor --help`          | Lists the released commands                                      |
| `fedor help --json`                   | Lists the released commands and flags as JSON                    |
| `fedor <command> --help`              | Lists that command's parameters                                  |
| `--json` on every command             | Prints one shared JSON result                                    |

Instance and task commands:

| Command                          | Does                                                           |
| -------------------------------- | -------------------------------------------------------------- |
| `fedor status --instance <name>` | Detailed status of one instance                                |
| `fedor land 12`                  | Asks to merge ready task 12 when the repository rules allow it |
| `fedor retry 12`                 | Resets retries and continues the task                          |
| `fedor why 12`                   | Explains why a task is standing                                |
| `fedor handoff`                  | Gives the current worktree's slot to a chat                    |
| `fedor release`                  | Returns a chat-held slot to the agent                          |
| `fedor pause`                    | Stops claiming; the service still observes                     |
| `fedor resume`                   | Turns claiming on again                                        |
| `fedor stop`                     | Stops the instance services; live sessions keep running        |
| `fedor start`                    | Starts the instance services; claiming stays as it was         |
| `fedor disable`                  | Stops the services and keeps them from starting at login       |
| `fedor enable`                   | Lets the services start at login                               |
| `fedor remove`                   | Removes the instance after its tasks end or are transferred    |

GitHub comments, accepted only from a person with write access:

| Command                | Where                 | Does                                                                            |
| ---------------------- | --------------------- | ------------------------------------------------------------------------------- |
| `/go`                  | issue                 | Starts work when the repository uses no start label, and after the minimal pass |
| `/land`                | issue or pull request | Asks to merge. With CI off, answers that a person merges                        |
| `/approve`             | issue                 | Approves a plan when the repository requires one                                |
| `/retry`               | issue                 | Resets retries and continues the task                                           |
| `/take`                | pull request          | Hands a pull request without an issue to the dispatcher                         |
| `/transfer <instance>` | issue                 | Transfers the task to another instance of the same repository                   |

`/pause`, `/resume`, and `/cancel` are not added.

Every choice a command would ask in a prompt also has a flag. Help lists
the commands and those flags. The contract is
[CLI flags and help](20261224-cli-flags-and-help.md). Every command also
follows [CLI for agents and people](../decisions/20261224-cli-for-agents-and-people.md):
an agent sets flags and reads JSON, and a person can still use the
interactive prompts. This stage checks that the released help, the JSON
result, and `docs/user/commands.md` agree.

### Settings

- The schema is strict at every level. An error names the file, the setting, and the
  closest known name.
- A service that cannot start because of an error writes it to the log and the status, and
  tries again when the file changes.
- The schema holds a description of every setting. The tables in `docs/configuration.md`
  are generated from it.

### Checks of the documents

| Test fails when                                                                                                     |
| ------------------------------------------------------------------------------------------------------------------- |
| a setting has no reader or no description                                                                           |
| code reads a setting or a key from the environment                                                                  |
| a documented `fedor` invocation does not exist in the released CLI                                                  |
| a command, GitHub comment, artifact path, or default in `docs/user/` is missing from the product or differs from it |
| a link or a path in a document does not exist                                                                       |
| `docs/architecture.md` lacks a phase that the code has, or has another one                                          |

Check runnable operator and agent examples, not descriptions of removed
commands in the plans' historical sections.

### Ingress

The collector, the service, the skill, and the state directory change their names. Labels and
markers on existing issues are still recognized, so nothing is collected twice.
Migrate the installed collector under the same instance and updater
registration. Preserve whether it was enabled or paused, and do not leave
both the old and new units active. Retain the source state and any
pending issue writes across the rename.

### End-to-end verification

The owning stages implement and test the behavior. This stage exercises it
through the documented CLI and GitHub workflow, using the decisions as the
expected results:

- **First run:** from a clean account, run the one install command from
  [docs/user/install.md](../user/install.md), both outside a repository and
  inside an application checkout. After Fedor is installed, connect a
  repository with `fedor init` from
  [docs/user/setup.md](../user/setup.md). Follow normal setup with CI and
  separately opt in to minimal setup. After the self-contained release, that
  account has no separate runtime, package manager, or package runner. An agent given only the install
  page address, or only the setup page address, can finish the same path.
  Ordinary setup creates only the nine default labels, or maps the
  repository's own names. A repository that already has CI gets that CI
  adopted. In the minimal path, start only eligible unlinked backlog items;
  interrupt the pass, resume it, and finish a PR by hand. After that pass, a
  new issue waits for `/go`. Verify that absent labels do not imply opt-in.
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

- [x] Review the modules for metrics, status, and BB, and add what is found to this plan.
- [x] Complete `fedor` instance resolution and move the remaining commands to
      the inventory above, including `retry`, `why`, `handoff`, `release`,
      `pause`, `resume`, and `remove`.
- [x] Move prompts, skills, and documents to `fedor`. Remove the install
      scripts and the profile switch.
- [x] Make the schema strict, with errors that help, and keep the last valid settings.
- [x] Remove the environment variables. Put what is still needed into files or options.
- [x] Connect or remove every setting that still has no effect.
- [x] Rename Intake to Ingress, with the state of existing installations.
- [x] Generate the settings tables. The metrics file and the catalog of
      names and meanings are described in
      [Prometheus metrics](20261224-prometheus-metrics.md) and
      [docs/user/metrics.md](../user/metrics.md).
- [x] Add the tests of the documents.
- [x] Run the documented end-to-end scenarios and link the results from
      Progress.
- [x] Remove `apm.yml` and the example `lampa-classes`.
- [x] Read all documents from the start against the running system, and correct them.
- [x] Check `docs/user/` against the released commands, artifacts, and defaults.

## Acceptance

- [ ] A person who did not work on the dispatcher sets up a repository and lands a first
      ticket with the documents alone.
- [x] Repository-scoped commands that accept `--instance` resolve the same
      target from the checkout, worktree, or explicit selection. An ambiguous
      checkout changes nothing. Machine status and updates keep machine scope.
- [x] Outside any repository, `fedor land 12` changes nothing and lists the instances.
- [x] A misspelled setting keeps a service from starting, and names the right one. The same
      mistake in a running service leaves it working and is reported.
- [x] Setting any of the old variables changes nothing.
- [x] Every test of the documents fails on a deliberate mistake.
- [ ] An existing installation keeps its Ingress state, and opens no second issue for a
      known problem. Renaming its collector does not start a second unit or
      reactivate a paused one.
- [x] The end-to-end cases above pass without using an undocumented command
      or making manual edits to dispatcher state.
- [x] Every command and GitHub comment in `docs/user/commands.md` exists in
      the released CLI or dispatcher, and a documented default matches the
      shipped default.
- [x] `fedor help` lists every released command, `fedor <command> --help`
      lists that command's flags, and a command whose flags already answer
      its questions does not prompt.
- [x] Every released command accepts `--json` and prints the shared
      result. A person at a terminal can finish the same command from the
      prompts.

## Progress

- 2026-12-23: Draft written after the operator settled the command, the settings, and the
  names.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Assigned final CLI consolidation and documented workflows to
  this stage; added cross-stage acceptance for the latest decisions.
- 2026-12-23: First-run verification now follows the self-contained install:
  a clean account does not need a separate runtime or a package runner.
- 2026-12-23: User documentation listed machine commands and left several
  instance commands unnamed. This plan now pins the released `fedor` and
  GitHub command inventory, including `/go`, `retry`, `why`, `handoff`,
  `release`, `pause`, `resume`, and `remove`.
- 2026-12-23: The operator accepted those names as the contract. User pages
  now list them.
- 2026-12-24: First-run verification now follows the one-command install
  and the agent install page.
- 2026-12-24: Added `fedor init` to the command inventory and to first-run
  verification.
- 2026-12-24: The operator renamed `fedor setup` to `fedor tune`, and
  `fedor setup check` to `fedor tune check`.
- 2026-12-24: The operator required a flag for every command choice and
  help that lists commands and parameters. The detail is in
  [CLI flags and help](20261224-cli-flags-and-help.md).
- 2026-12-24: The operator required a CLI that is convenient for an agent
  and for a person, as a rule for every command. The detail is in
  [CLI for agents and people](../decisions/20261224-cli-for-agents-and-people.md).
- 2026-12-24: Fleet commands for seeing instances and turning claiming,
  services, and login start on or off are listed in the inventory. The
  names wait for the operator in
  [Fleet commands](20261224-fleet-commands.md).
- 2026-12-24: The operator approved
  [Fleet commands](20261224-fleet-commands.md) and accepted those
  command names.
- 2026-12-24: Compared the metrics modules with the user pages. The
  Prometheus file was undocumented. The user page and
  [Prometheus metrics](20261224-prometheus-metrics.md) now describe it.
  Collecting the file and dashboards stay with the operator.
- 2026-12-24: The metrics plan and the user page now list every metric
  and its meaning. This plan stays approved.
- 2026-12-24: The operator approved
  [Prometheus metrics](20261224-prometheus-metrics.md). This plan stays
  approved.
- 2026-12-27: Built. The plans about harnesses, distribution, and fleet commands
  are not `done`, because they wait for checks that this machine cannot do. The
  operator asked to finish the work, so this plan did not wait for them.
  - A misspelled name in any file, also inside an object, is an error that names
    the file, the setting, and the closest known name. A service that starts
    with it does no work and reads the files again on each heartbeat. A running
    one goes on with the last valid settings and shows the error.
  - The catalog describes every setting, and the tables in
    [configuration](../configuration.md) come from it. `notifyHook` and
    `extraIncludes` had no effect. They are gone, and a file that still has
    them is read without an error.
  - `intakeTickIntervalMs` is `ingressTickIntervalMs` now, and the skill is
    `ingress-loop`. The earlier setting still works, and an update rewrites it.
    The hidden marks in issues keep the word `intake`, so nothing is collected
    twice.
  - Tests compare the documents with the program: settings and their defaults,
    the environment, calls of `fedor`, flags, comments on GitHub, paths, links,
    examples of settings, and phases. Each of them was also given a mistake or
    found a real one.
  - The modules for metrics, status, and BB were written anew in their own
    stages, so there was nothing to review.
  - All pages were read from the start. The user pages still said that
    collectors, updates, transfers, and the minimal pass were not ready, and the
    example for Sentry lacked the path lists that automatic landing needs.
- 2026-12-27: The documented scenarios run against the built program with
  stand-ins for GitHub, the harness, and the service manager:

  | Scenario                | Tests                                                                                                                                    |
  | ----------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
  | First run               | `TestInstallAndFollowTheReleases`, `TestInstallOutsideACheckout`, `TestInitTakesExistingNamesAndCI`, `TestMinimalInitAndServiceCommands` |
  | Handover                | `TestTwoInstancesOfOneRepository` and the transfer tests of the loop                                                                     |
  | Publication and landing | `TestIssueToMergedPullRequest`, `TestLandCommandMergesThroughTheQueue`, and the queue tests of the loop                                  |
  | Version change          | `TestUpdateWithALiveSession`, `TestBrokenReleaseRollsBack`, `TestKilledUpdateIsFinished`                                                 |

  Open: a person who follows only the documents, a released program, and an
  installation of the earlier collector, which no longer exists here (G13 to G16
  in [gaps](../gaps.md)).
- 2026-12-27: Every command of the user page answers in the installed release
  0.1.0. The tests that compare commands, flags, defaults, and GitHub comments
  with the code passed on the commit of that release. Open: a person with the
  documents alone, and an existing installation that keeps its Ingress state.
- 2026-12-27: In a connected private repository, release 0.1.1 took an error from
  Sentry to a merged fix: it opened the issue, a person wrote `/go`, one session
  of Cursor CLI fixed the code, and the change landed after green checks without
  another step of a person. The operator did not work from the documents alone,
  so that item stays open.
- 2026-12-28: An installation that had moved from 0.1.0 to 0.1.1 and then to 0.1.2
  kept its Ingress state. The next read of Sentry under 0.1.2 found the same 12
  problems and opened no issue. A renamed collector, and a paused one, were not
  tried on a real installation, so the item stays open.

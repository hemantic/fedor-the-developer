---
title: Distribution and updates
summary: The dispatcher is installed from GitHub Releases with one command on any machine and keeps itself up to date there without a person.
status: in_progress
updated: 2026-12-28
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
  - 20261223-owned-claims.md
  - 20261223-machine-level.md
  - 20261223-clean-boundaries.md
  - 20261223-cli-harness-adapters.md
  - 20261223-review-and-landing.md
decisions:
  - 20261223-distribution-and-updates.md
  - 20261223-restart-and-rollback-safety.md
  - 20261223-dispatchers-on-one-machine.md
  - 20261223-one-command-and-strict-settings.md
  - 20261223-tools-and-deployment-belong-to-the-repository.md
  - 20261223-minimal-self-contained-runtime.md
  - 20261224-one-command-install.md
  - 20261224-cli-flags-and-help.md
  - 20261224-cli-for-agents-and-people.md
  - 20261225-every-install-requires-gh.md
  - 20261225-intel-macs-stay-supported.md
  - 20261225-build-is-what-runs.md
---

# Distribution and updates

## Goal

An operator installs the dispatcher on a machine once. From then on the machine follows the
releases by itself, and a bad release does not stop its work.

## Current state

From the code read on 2026-12-23. Nothing was run, except the request to GitHub.

- The repository is public and has no releases and no tags (checked on GitHub).
- Services run from a checkout. An update is a `git pull` and a restart by hand.
- Agents are started as detached processes for the agent, provision, and
  review runs, so they can outlive the service.
- The unit for systemd does not set `KillMode`. By default, systemd
  ends all processes of a unit when it stops, including detached ones. It also has
  `Restart=on-failure`, so a service that ends normally is not started again.
- One harness SDK brings files for one platform only.

## Scope

Included: releases of this repository, installation without the source code, automatic and
manual updates, going back, converting settings and state, and updating skills.

Left out: updating harnesses, `git`, or `gh`; bundling those programs;
and other places to install from, such as a language package registry
or a system package manager. The bundled runtime inside a version is part of that version and
changes only when the dispatcher version changes.

## Design

### Releases

The release workflow follows the
[rules against overlap](../decisions/20261223-tools-and-deployment-belong-to-the-repository.md):
once a day and by button, one at a time, from the newest green commit on `main`. A run
without changes to the code, the defaults, or the skills releases nothing.

The number grows by itself in its last part. The button can raise the others. The notes come
from the titles of landed pull requests.

Each release has one archive per platform, for macOS and Linux on both
processors, arm64 and x64. Intel Macs keep their archive after 2028 as well.
The archive is self-contained: it includes the bundled runtime that
version needs, the dispatcher code, production dependencies, the starter, and
the skills. After the archive is installed, the dispatcher itself needs
`git`, `gh` with a completed login, and a writable `~/.fedor`. Repository
work also needs write access through `gh` and a harness. The machine does not need a separate runtime, a package manager, or a package runner. GitHub's
attestation proves that the workflow of this repository built the archive
from `main`. A machine checks it through `gh` before it unpacks. When the
release is one executable that contains its runtime, "the bundled runtime"
in this plan means that executable.

### On the machine

```text
~/.fedor/
  bin/fedor              small starter, used by services and people
  app/
    current              number of the version in use
    1.4.0/  1.4.1/       installed versions, never changed after installation
                         each version contains its own bundled runtime
  machine/settings.json  "update": { "auto": true, "delayHours": 24, "pin": null }
```

Units start `bin/fedor` with the instance's name, so they stay the same
between versions. The starter chooses the version and starts that version's
bundled runtime by absolute path. It does not look up a runtime on `PATH`.

On a clean account a person or an agent runs the one command from
[One-command install](20261224-one-command-install.md). That command
downloads the platform archive, verifies it, and installs the starter, the
self-contained version, and the skills. The bootstrap never calls a
pre-existing dispatcher or requires a checkout of this repository, a
separate runtime, or a package runner. A skill installer may remain an extra path on a machine
that already has a runtime. Failure to verify leaves no activated version or
service.

If the command runs inside a GitHub application checkout, the installer
then runs `fedor init` from
[fedor init](20261224-fedor-init.md). If it runs elsewhere, it only
installs Fedor globally. After Fedor is on the machine, connecting a
repository is `fedor init`. The install page carries the instructions an
agent needs to finish that path. Flags given to the install command are
forwarded to `fedor init`, as
[CLI flags and help](20261224-cli-flags-and-help.md) requires.

### Commands

| Command                         | Does                                                                                        |
| ------------------------------- | ------------------------------------------------------------------------------------------- |
| `fedor autoupdate`              | Shows whether it is on, the delay, and the last check                                       |
| `fedor autoupdate on`, `off`    | Turns it on or off for the machine                                                          |
| `fedor autoupdate on --delay 0` | Sets the delay in hours                                                                     |
| `fedor update`                  | Installs the newest version now, without the delay                                          |
| `fedor update --check`          | Shows what would be installed                                                               |
| `fedor update --back`           | Returns to the earlier version if current state can be preserved, and skips the one it left |
| `fedor update --to 1.4.0`       | Installs this version and stays on it                                                       |
| `fedor update --unpin`          | Follows the releases again                                                                  |

`fedor status` shows the version, a newer one that waits for its delay, and why an update
failed.

### An update

The [restart and rollback contract](../decisions/20261223-restart-and-rollback-safety.md)
sets the invariants for the switch.

1. **Prepare.** Once an hour the machine elects one checker under its lock.
   It chooses an eligible release, verifies the archive, and installs it beside
   the active version. A durable transaction records the old and new versions,
   the services expected to restart, and progress through the switch.
2. **Pause dispatcher writes.** Stop new launches and new dispatcher-owned
   publishes, claims, landing, Ingress, and cleanup operations on the machine.
   Let short writes already in flight finish or record their unknown outcome
   for reconciliation. This includes background workers that can publish.
   Live harness sessions do not have to finish; they keep the worktree and
   write durable results that are not part of the migrated service snapshot.
3. **Switch.** Prepare and validate the migrated state separately, then
   activate the candidate version in verification mode. Restart the managed
   services that were running without enabling disabled ones or unpausing
   paused instances. Verify saved settings for installed instances that are
   not running without waiting for them to send a heartbeat.
4. **Verify and resume.** Each participating service must open its state,
   recognize live sessions and unconsumed results, and complete a read-only
   recovery tick. External unavailability is distinct from a local startup
   or migration failure. A service that cannot reconcile a task or external
   operation keeps its writes for that scope paused until it can. When all
   services pass the local verification, commit the switch and resume normal
   work.
5. **Recover or roll back.** After a crash, resume or unwind the recorded
   transaction before allowing writes. If the candidate cannot verify within
   ten minutes or fails to start three times, return to the previous version
   and compatible state. Reconcile results, live sessions, uncertain writes,
   and current GitHub state before resuming; never roll back the worktrees or
   GitHub. Do not retry the failed release automatically. For a manual
   downgrade after activation, migrate current state back without losing
   accepted results or refuse the downgrade with the reason.

On an ordinary service restart the same recovery of sessions, pending results,
and uncertain writes happens before normal work. A machine reboot can end
local sessions; a retry uses the preserved worktree and is allowed only once
the prior run is known to have ended. Keep a version while an active session
needs its files or while it is the current or previous version.

Dispatch and the collector service participate in the same machine
transaction if enabled, as do updater-managed workers that can mutate
shared state. Persist enough information to resume the same attempt, not
just the service and its PID: retain the phase/policy identity, session
handle, ownership generation, and pending operations that refer to them.
In particular, an in-progress transfer remains pending until its registered
writes are reconciled; an Ingress issue write is reconciled by problem
identifier before retrying. An unfinished outcome recovered after switch
or rollback still follows the draft publication rule.

### Withdrawing a release

A withdrawn release is marked on GitHub. Machines that still wait for the delay skip it. A
machine that already runs it installs the next version without the delay.

### When a person is needed

The new version can answer preparation or migration with a question, for
example about a setting that it cannot convert. The machine then stays on
its version. One issue with `needs-input` in a reachable repository of one
of its instances names the version and question. A persistent update failure
that needs action can use the same path. The issue has no machine names or
paths. A repository or harness outage, by itself, is not a migration failure
and does not require opening an issue about the outage; its dashboard
presentation is outside this plan.

### Different versions together

- **Sessions and services.** Persist the version and recovery handle for each
  live session. It keeps its original runner and can write an outcome that
  both versions understand, without the global starter changing its command
  contract halfway through a run.
- **Machines.** Shared records in the repository carry the number of their format. An
  instance that meets a newer format changes nothing there and takes no new tickets until it
  is updated.
- **Repository settings.** A new version understands old names in `.fedor/` and says once
  what to change. `.fedor/process.json` can name the lowest version it needs. An older
  instance takes no new tickets until it is updated.

### Skills

Setup records where it put the skills. An update replaces them there. A skill that the
operator has changed is left alone, and the status says so.

## Model

Quint module: `spec/quint/update.qnt`. Prefix: `DU`. Bounds: one machine,
two services (dispatch and collector), versions old and new, one live
session, two tasks, verification limit 2 steps and 2 failed starts.

### State

| Variable         | Meaning                                                                                                                      | Owner                        |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------- | ---------------------------- |
| `installed`      | Installed versions; `current`, `previous`, `pin`, `skipped`                                                                  | Machine file                 |
| `releases`       | Published versions, publish time, withdrawn or not                                                                           | GitHub                       |
| `txn`            | `none`, or old, new, expected services, and step: `prepared`, `barrier`, `switched`, `verifying`, `committed`, `rollingBack` | Machine file                 |
| `barrier`        | Dispatcher writes on the machine are paused                                                                                  | Machine file                 |
| `service[s]`     | `running`, `stopped`, `paused`, or `disabled`; version; mode `normal` or `verify`; failed starts                             | Machine file                 |
| `inFlight`       | Writes sent and not settled, with their task and generation (OC `ops`)                                                       | Instance durable             |
| `session[x]`     | Live or ended; starting version; recovery handle; task, attempt, generation, phase, policy                                   | Session and instance durable |
| `results`        | Durable outcomes not yet consumed                                                                                            | Instance durable             |
| `stateFormat[v]` | Local state migrated for version `v`, beside the old one                                                                     | Instance durable             |
| `blockedScope`   | Tasks whose writes stay paused until they are reconciled                                                                     | Instance durable             |
| `mutations`      | History: each write with the version of the service that sent it                                                             | Model only                   |

### Actions

- `check`: one checker under AS3 chooses an eligible release: published
  longer ago than the delay, not withdrawn, not skipped, not past a pin.
- `prepare`: installs the release beside the current one and records the
  transaction.
- `raiseBarrier`: stops new launches, publishes, claims, landing, Ingress,
  and cleanup.
- `settleInFlight`: each in-flight write finishes or is recorded as unknown.
- `migrate`, `switch`: prepares state for the new version without replacing
  the old, activates the new version in `verify` mode, restarts only the
  services that were running.
- `verifyTick(s)`: a read-only recovery tick: opens state, recognizes live
  sessions and unconsumed results. Fails locally, or meets an outside
  outage, which is not a failure.
- `startAgain(s)`: the service manager starts a service again after a failed
  start, until the failed-start limit.
- `commit`: all participating services verified; the barrier is lowered.
- `rollback`: after the verification limit or the failed-start limit;
  returns to the previous version and compatible state, and adds the new
  version to `skipped`.
- `crash`, `recover`: a crash at any step; recovery resumes or unwinds the
  recorded transaction before any write.
- `sessionEnds(x)`: writes a durable result both versions can read.
- `consume(x)`: reads a result once; an unfinished one goes through the
  draft rule.
- `reboot`: ends local sessions; a retry waits until the old run is known to
  have ended.
- `personMerge(t)`, `withdraw(v)`, `manualDowngrade(v)`, `autoupdate(on)`.

### Environment

FM1, FM2, FM4, FM5, AS3. The claims, policy, and landing modules give the
task state that the transaction must preserve.

### Invariants

- **DU-I1 `oneMutatingVersion`.** At any step, at most one version sends
  dispatcher writes on the machine, and none does between `raiseBarrier`
  and `commit` or the end of `rollback`.
- **DU-I2 `barrierHolds`.** While the barrier is up, no launch, claim,
  publish, landing, Ingress, or cleanup write starts.
- **DU-I3 `sessionsSurvive`.** No transaction step ends a live session, and
  no restart starts a second writer in its worktree.
- **DU-I4 `resultConsumedOnce`.** Each durable result is consumed exactly
  once, across a switch and a rollback.
- **DU-I5 `workIsNotRolledBack`.** A rollback changes only the executable and
  local service state; worktrees, branches, PRs, and claims are untouched.
- **DU-I6 `failedReleaseSkipped`.** A version left by rollback or
  `--back` is not installed again automatically.
- **DU-I7 `withdrawnNotInstalled`.** A release withdrawn within its delay is
  never installed.
- **DU-I8 `serviceStatePreserved`.** A disabled service stays disabled and a
  paused one stays paused through the switch and rollback.
- **DU-I9 `retryAfterRebootWaits`.** An interrupted run is retried only
  after the old run is known to have ended.
- **DU-I10 `taskStatePreserved`.** A switch or rollback keeps each task's
  attempt, generation, phase, policy, and pending handover.
- **DU-I11 `unreconciledStaysPaused`.** Writes for a task in `blockedScope`
  stay paused until it is reconciled.
- **DU-I12 `newerFormatIsReadOnly`.** An instance that meets a shared record
  of a newer format changes nothing there and claims no new ticket.
- **DU-I13 `downgradeKeepsProgress`.** A manual downgrade either keeps
  every result and write accepted since activation, or is refused and
  leaves the current version active.
- **DU-I14 `noDuplicateAfterRecovery`.** Recovery publishes no result twice
  and retries no merged work.

### Liveness

- **DU-L1 `transactionEnds`** (F1, F4). Every transaction eventually commits
  or rolls back.
- **DU-L2 `releaseArrives`** (F1, F2, F4). With automatic updates on, an
  eligible release is eventually current, unless it stops being eligible or
  the updates are turned off.

### Witnesses

- **DU-W1 `upgradeWithLiveSession`.** A session that started on the old
  version ends after the switch, and its result is published.
- **DU-W2 `rollbackCompletes`.** A release that cannot verify is rolled
  back and work continues.

### Scenarios

| ID     | Acceptance item                                                                                                                      | Checked by                             |
| ------ | ------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------- |
| DU-S1  | A new release arrives after the delay and all services run it                                                                        | Test; DU-L2                            |
| DU-S2  | Dispatch and collector switch in one transaction; disabled and paused stay so; an uncertain collector write makes no duplicate issue | Test; DU-I8                            |
| DU-S3  | A session running during the update finishes and is published                                                                        | DU-W1                                  |
| DU-S4  | A restart frees no live place and starts no second writer; after a reboot the run waits                                              | DU-I3, DU-I9, ML-I3                    |
| DU-S5  | A release that cannot verify rolls back; a result and a person's merge during verification are both kept                             | Test; DU-I14                           |
| DU-S6  | A crash before or after activation leaves one mutating version                                                                       | Tests with a crash at each step; DU-I1 |
| DU-S7  | A manual downgrade keeps progress or is refused                                                                                      | DU-I13                                 |
| DU-S8  | A pending transfer and the phase policy survive; a late unfinished outcome is consumed once, as a draft                              | DU-I10, DU-I4, SW-I8                   |
| DU-S9  | A withdrawn release is not installed                                                                                                 | DU-I7                                  |
| DU-S10 | With GitHub unreachable, services keep running their version                                                                         | Test                                   |
| DU-S11 | After `--back`, the left version is not installed again                                                                              | DU-I6                                  |
| DU-S12 | Two machines with different versions do not damage claims                                                                            | DU-I12, OC-I2                          |

### Not modeled

Archives, attestation, the bundled runtime, the starter, operating system
units, settings renames, skill files, and the release workflow.

## Steps

- [ ] Try on both systems whether agents survive a restart of the service, and set the units
      accordingly.
- [ ] Try the attestation, self-contained archives for each platform, and
      marking a release as withdrawn.
- [x] Add the release workflow, with a self-contained archive for each
      platform: bundled runtime, dispatcher code, production
      dependencies, starter, and skills.
- [x] Add the starter, make it run the bundled runtime of the active version,
      and let units use it.
- [x] Add the one-command verified bootstrap, install skills from the
      release, and install from a release instead of a commit. Directory
      detection, `gh` and harness checks, and the agent install page are
      detailed in [One-command install](20261224-one-command-install.md).
- [x] Add `fedor update` with its options, and the check of a new version.
- [x] Add the durable update transaction and write barrier across the services
      and their publishing workers.
- [x] Migrate state side by side, add local verification, and implement
      rollback with reconciliation of live sessions and uncertain writes.
- [x] Define format numbers for shared files and records, and how the
      earlier version can read outcomes from sessions started before a switch.
- [x] Add automatic updates with the delay, and `fedor autoupdate`.
- [x] Add the issue for a person.
- [x] Update skills together with the version.
- [x] Test restart, upgrade, and rollback from the previous release with a
      running session and with crashes during the switch.
- [x] Update `README.md`, `docs/architecture.md`, `docs/configuration.md`, and the skills.

## Acceptance

- [ ] On a clean machine account, the setup skill takes a new repository to a
      first ticket that becomes a pull request.
- [ ] A clean machine with `git` and a logged-in `gh`, without the source code, a separate runtime, package manager, or package runner gets
      Fedor from the one install command. From an application checkout the
      same command then runs `fedor init`.
- [x] The installed service keeps running after the machine's own runtime is
      removed or replaced, and `fedor` does not use a runtime from `PATH`.
- [x] A new release reaches a machine after the delay without a person, and all services run
      on it.
- [ ] On macOS and Linux, dispatch and its collector verify and restart in the
      same transaction. A disabled collector stays disabled, a paused one
      stays paused, and an uncertain collector write is reconciled without a
      duplicate issue.
- [ ] A session that runs during the update finishes, and its result is published. This holds
      on macOS and Linux.
- [x] A restart neither frees the place of a live session nor starts another
      writer in its worktree. After a reboot, an interrupted local run keeps
      its work and is not retried until the old run is known to have ended.
- [x] A release that cannot verify rolls back, even if it started. A result
      arrives and a person merges during verification; recovery preserves
      both, publishing no duplicate and retrying no merged work.
- [x] A crash before or after activating the candidate leaves one service
      version able to mutate state after recovery; no completed write is
      undone or blindly repeated.
- [x] A manual downgrade either preserves progress made after activation or
      leaves the current version active with an explanation.
- [x] A switch or rollback preserves a pending transfer and the active phase's
      stored policy. A late unfinished outcome is consumed once and, when
      published, appears as a draft.
- [x] A release withdrawn within the delay is not installed anywhere.
- [x] An archive that this repository's workflow did not build is refused.
- [x] With GitHub unreachable, the services keep working on their version.
- [x] `fedor autoupdate off` stops automatic updates, and `fedor update` still works.
- [x] After `fedor update --back`, the same version is not installed again by itself.
- [x] Two machines with different versions serve one repository without damaging each other's
      claims.
- [x] A renamed setting is converted, and its old file is kept.
- [x] Ten landings in a day lead to one release.

## Progress

- 2026-12-23: Draft written after the operator settled distribution and updates.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Added the proposed restart and rollback contract, including
  verification without writes and recovery without rolling back work.
- 2026-12-23: The operator accepted the restart and rollback contract.
- 2026-12-23: Added the clean-account bootstrap and connected upgrade
  verification to the Ingress service, claim recovery, and phase policies.
- 2026-12-23: The operator required a self-contained install.
  Archives carry their own runtime, and the first install no longer needs
  a package runner or a separate runtime. The plan stays approved.
- 2026-12-23: User documentation now says Fedor can run on a personal
  computer, an always-on Mac, or a Linux VPS. The plan still names macOS
  and Linux archives and does not specify VPS size, Docker, or a hosted
  Fedor service.
- 2026-12-24: The operator required one-command install, directory
  detection, `gh` and harness checks, and an install page an agent can
  follow. The first-run path now points at
  [One-command install](20261224-one-command-install.md). The plan stays
  approved.
- 2026-12-24: The install command forwards flags to `fedor init`. The
  plan stays approved.
- 2026-12-24: Added the Model section for the Quint model. Goal and scope
  are unchanged. The plan stays approved.
- 2026-12-25: Every install requires `gh`, which also verifies the
  attestation. Intel Macs keep an archive after 2028. The exclusion of a
  rewrite is removed, because there is no earlier code to rewrite. The plan
  stays approved.
- 2026-12-27: Built, and tested with stand-ins for GitHub, the harness, and the
  service manager on macOS.
  - The end-to-end tests install a release with the published command, follow a
    later one after its delay, update under a live session, return to the
    earlier version, finish a switch whose process was killed, and roll back a
    release that ends at once while a session finishes and a person merges.
  - A service becomes the new version in place. The first try showed that a
    session which ended after that stayed in the process list and looked alive.
    The new version now takes over the children of the earlier one.
  - The starter counts what it starts during a switch, because a version that
    ends at once cannot answer.
  - Records under `refs/fedor/` carry a format number.
  - A release is withdrawn by marking it as a pre-release. The workflow never
    reuses its number.
  - No setting has been renamed yet, so the table of renames is empty. The
    conversion is tested with a table of its own. The earlier files stay in
    `~/.fedor/machine/updates/`.
  - Open: no release was published, so the workflow, the attestation, and a
    clean machine were not seen. Linux was not tried at all, nor was a real
    launchd service during a switch. See G14 and G15 in `docs/gaps.md`.
- 2026-12-27: The program ran in a Linux container without a network. A process
  is now told apart from one of an earlier start of the machine, because Linux
  counts the start of a process from the start of the machine. systemd stays
  open.
- 2026-12-27: Release 0.1.0 was published. The install command confirmed its
  attestation on a Mac, connected a repository, and started its service in the
  real launchd. Open: a clean account, Linux with systemd, an update between two
  real releases, a session during it, and a withdrawn release.
- 2026-12-27: `fedor update` moved a Mac from release 0.1.0 to 0.1.1. The service
  kept its process and went on with its work. No session and no collector ran
  during the switch, so the items about them stay open, as do a clean account,
  Linux, and a withdrawn release.
- 2026-12-28: A Mac took release 0.1.2 by itself during a real session. The
  delay was set to 0 for the test and then back to 24 hours; a full wait of 24
  hours was not seen. The hourly check of the running service found the release,
  and the switch took about a minute. The dispatcher and its Sentry collector
  moved to 0.1.2 in one switch and kept their processes. The session of Cursor
  CLI that had started six seconds before the check went on in its own process,
  no second one started, and its result became a pull request. CI failed on it,
  the new version started one more session, and the checks passed. The items stay
  open for Linux, and for a disabled and a paused collector during a real switch.
  The schedule of the workflow "Release" did not start on its first night, so
  this release was started by hand. See G32 in `docs/gaps.md`.

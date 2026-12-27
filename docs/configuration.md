# Dispatcher configuration

Settings bind one dispatcher instance to one repository. Every setting has
one owner. A setting in the wrong layer, an unknown name, or a wrong value
is an error. The dispatcher reads no settings and no keys from environment
variables.

## Layers

| Layer               | Path                   | Holds                                                            |
| ------------------- | ---------------------- | ---------------------------------------------------------------- |
| Product defaults    | `defaults/`            | Values used when the repository or operator left a setting unset |
| Process description | `<repo>/SDLC.md`       | The process in ordinary language                                 |
| Repository settings | `<repo>/.fedor/`       | `SDLC.md` compiled into values                                   |
| Instance settings   | `~/.fedor/<instance>/` | One service's harness, limits, collectors, secrets               |

`SDLC.md` is the source. `.fedor/` is derived from it. No script writes
`SDLC.md`. Timeouts and retries belong to the instance.

## Repository files

| File                  | Holds                                                                         |
| --------------------- | ----------------------------------------------------------------------------- |
| `.fedor/process.json` | Base branch, labels, CI block, review, landing, ship paths, base branch rules |
| `.fedor/project.json` | `provisionCommand`, `formatCommand`, `prepushCommand`, instruction files      |
| `.fedor/ingress.json` | Sentry, Grafana, and Aikido scope, thresholds, noise, and the start rule      |

CI is a block that can be off. The default is off. When it is on,
`ci.workflow` and `ci.job` name the workflow and job.

Default label roles: `go`, `plan-required`, `approved`, `land`,
`1. claimed`, `2. plan`, `3. review`, `needs-input`, `blocked`.

`.fedor/process.json`:

<!-- settings: process.json -->

| Setting                             | Default         | Meaning                                                                                  |
| ----------------------------------- | --------------- | ---------------------------------------------------------------------------------------- |
| `baseBranch`                        | `main`          | Branch that tasks start from and land in                                                 |
| `startCommand`                      | `/go`           | Comment that starts a ticket in a repository without a start label                       |
| `labels.go`                         | `go`            | Starts a ticket                                                                          |
| `labels.planRequired`               | `plan-required` | The ticket needs an approved plan first                                                  |
| `labels.approved`                   | `approved`      | The plan is approved                                                                     |
| `labels.land`                       | `land`          | Asks to merge                                                                            |
| `labels.claimed`                    | `1. claimed`    | The dispatcher has the ticket                                                            |
| `labels.plan`                       | `2. plan`       | The plan is being written or waits                                                       |
| `labels.review`                     | `3. review`     | The pull request waits                                                                   |
| `labels.needsInput`                 | `needs-input`   | A person has to answer                                                                   |
| `labels.blocked`                    | `blocked`       | The ticket is not taken                                                                  |
| `ci.enabled`                        | `false`         | Whether the dispatcher waits for checks. Landing needs it                                |
| `ci.workflow`                       | empty           | Name of the workflow with the checks                                                     |
| `ci.job`                            | empty           | Name of the job that has to pass                                                         |
| `review.enabled`                    | `false`         | A separate review before a pull request is ready                                         |
| `landing.method`                    | `queue`         | `queue` is the merge queue of the dispatcher, `pull-request` an ordinary merge on GitHub |
| `landing.mode`                      | `command`       | `command` waits for a person, `auto` lands within the limits of `ship`                   |
| `ship.uiPathPrefixes`               | empty           | A change here waits for a person                                                         |
| `ship.forbiddenPathPrefixes`        | empty           | A change here waits for a person                                                         |
| `ship.forbiddenPathExact`           | empty           | A change of one of these files waits for a person                                        |
| `ship.forbiddenPathSubstrings`      | empty           | A change of a path with one of these texts waits for a person                            |
| `ship.testPathPrefixes`             | empty           | A change without a file here waits for a person                                          |
| `ship.dependencyFiles`              | empty           | A change of one of these files waits for a person                                        |
| `ship.dependabotLockfileOnly`       | `true`          | A Dependabot update lands by itself only when `dependencyFiles` are lock files           |
| `minVersion`                        | empty           | Lowest release of the dispatcher that may take tickets here                              |
| `baseBranchRules.protected`         | empty           | The base branch is protected                                                             |
| `baseBranchRules.pushRestricted`    | empty           | Only some accounts may push to it                                                        |
| `baseBranchRules.requiredChecks`    | empty           | Checks that GitHub requires                                                              |
| `baseBranchRules.requiredApprovals` | empty           | Approvals that GitHub requires                                                           |
| `baseBranchRules.codeOwnerReview`   | empty           | A code owner has to approve                                                              |
| `baseBranchRules.nativeMergeQueue`  | empty           | The merge queue of GitHub is required                                                    |
| `baseBranchRules.linearHistory`     | empty           | Merge commits are not allowed                                                            |
| `baseBranchRules.mergeMethods`      | empty           | Ways to merge that are allowed                                                           |
| `baseBranchRules.pushEnvironment`   | empty           | Variables that the hooks of the repository need when the dispatcher pushes               |

<!-- end of settings -->

Both landing methods need CI.

`auto` also needs three lists under `ship`, and an empty list is an error:

1. At least one path or file under `forbiddenPathPrefixes`,
   `forbiddenPathExact`, `forbiddenPathSubstrings`, or `uiPathPrefixes`.
2. `testPathPrefixes`.
3. `dependencyFiles`.

A Dependabot update is measured the other way round: it lands by itself only
when it changes nothing but files from `dependencyFiles`. With
`dependabotLockfileOnly` these must be lock files.

`baseBranchRules` holds the rules that `SDLC.md` names, such as
`requiredApprovals` or `pushRestricted`. They win over what GitHub shows.
`pushEnvironment` names the variables that the repository's own hooks need
when the dispatcher pushes the base branch or `merge-queue`.

`.fedor/project.json`:

<!-- settings: project.json -->

| Setting            | Default         | Meaning                                        |
| ------------------ | --------------- | ---------------------------------------------- |
| `provisionCommand` | empty           | Prepares a new worktree                        |
| `formatCommand`    | empty           | Formats the change before it is published      |
| `prepushCommand`   | empty           | Has to succeed before a push                   |
| `agentsFiles`      | `["AGENTS.md"]` | Instructions that the agent gets in the prompt |

<!-- end of settings -->

## Instance files

```text
~/.fedor/<repo>-<hash>/
  instance.json
  settings/service.json
  settings/harness.json
  settings/ingress.json
  AGENTS.md
  notes.md
  secrets.env
  history/
  state/
  logs/
  worktrees/
  metrics/current.prom
```

`AGENTS.md` holds the operator's own instructions for this instance and
starts empty. `state/` holds what the service remembers, and no setting.
`fedor status` shows the last base branch rules read from GitHub and where
they disagree with the process. `fedor tune` writes the harness, the model,
the slot limit, and the session permissions.

`~/.fedor/machine/settings.json` belongs to the whole machine:

| Key                 | Default | Meaning                                                                    | Written by                                          |
| ------------------- | ------- | -------------------------------------------------------------------------- | --------------------------------------------------- |
| `maxSessions`       | 5       | Agent sessions of all instances together. A lower number stops none        | `--machine-sessions` of `init` and `tune`           |
| `githubReserve`     | 20      | Percentage of the GitHub budget below which no instance takes a new ticket | `fedor tune --github-reserve`                       |
| `selfImprovement`   | `false` | One session a day that works on the dispatcher's own repository            | `fedor tune --self-improvement on` or `off`         |
| `update.auto`       | `true`  | Install new releases without a person                                      | `fedor autoupdate on` or `off`, `init --autoupdate` |
| `update.delayHours` | 24      | How old a release must be before that                                      | `fedor autoupdate on --delay`                       |
| `update.pin`        | empty   | Version that the machine stays on                                          | `fedor update --to` and `--unpin`                   |

An unknown key in it is an error. No session starts while it cannot be read.

The program itself is in `~/.fedor/app/<version>/fedor`, one directory for each
installed version. `~/.fedor/bin/fedor` is a small starter that runs the version
named in `~/.fedor/app/current`. Services and people use the starter.
`machine/update.json` holds the state of updates, `machine/update.log` what the
automatic ones printed, and `machine/skills.json` which skill files Fedor wrote.
An operator does not edit them.

`minVersion` in `.fedor/process.json` names the lowest release that may take
tickets in the repository, such as `1.4.0`. An older installed dispatcher
finishes its tasks and takes no new ticket. A build from a checkout has no
number and is not held back.

When a setting gets another name in a release, the earlier name keeps working.
An update rewrites the files of the instances. For `.fedor/`,
`fedor tune check` and the dispatcher log say what to rename in a pull request.

The hash is short, random, created once, and never recalculated.
`~/.fedor/worktrees` is not an instance.

`settings/service.json`:

<!-- settings: service.json -->

| Setting                         | Default              | Meaning                                                                                                                                                              |
| ------------------------------- | -------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `maxSlots`                      | `5`                  | Tasks that this instance has at once                                                                                                                                 |
| `takeLabels`                    | empty                | Labels of the tickets that this instance takes                                                                                                                       |
| `ciHoldMs`                      | `120000`             | How long a push may stay without a run of CI                                                                                                                         |
| `runTimeoutMin`                 | `120`                | Longest agent session                                                                                                                                                |
| `tickIntervalMs`                | `60000`              | Time between two heartbeats of the dispatcher                                                                                                                        |
| `ingressTickIntervalMs`         | `300000`             | Time between two heartbeats of the collectors                                                                                                                        |
| `formatTimeoutMs`               | `120000`             | Longest run of `formatCommand`                                                                                                                                       |
| `reviewRounds`                  | `3`                  | How often a blocking review sends the work back before a person decides                                                                                              |
| `landingQuietMs`                | `60000`              | How long a merge without an answer waits before it is looked up as lost                                                                                              |
| `ciWatchdogMs`                  | `1800000`            | How long a run of CI may go on before it counts as stuck                                                                                                             |
| `healEveryTicks`                | `5`                  | Heartbeats between two checks for self-heal. Zero turns it off                                                                                                       |
| `healStrikes`                   | `2`                  | How often a failure comes back before self-heal starts                                                                                                               |
| `healCooldownMs`                | `1800000`            | Pause between two self-heal sessions                                                                                                                                 |
| `recovery`                      | `true`               | Runs the recovery skill for stopped tasks                                                                                                                            |
| `processIssues`                 | `false`              | One issue a day about the largest problem of the process                                                                                                             |
| `instructionsFile`              | empty                | File with the instructions of the operator, instead of `AGENTS.md` of the instance                                                                                   |
| `accessTtlMs`                   | `60000`              | How long an answer about write access is kept                                                                                                                        |
| `retries.default.count`         | `10`                 | Retries before a person is asked                                                                                                                                     |
| `retries.default.firstPauseMin` | `5`                  | Pause before the first retry. Each next one is longer                                                                                                                |
| `retries.default.maxPauseMin`   | `1440`               | Longest pause, a day at most                                                                                                                                         |
| `retries.<kind>`                | as `retries.default` | The same three values for one kind: `agent-run`, `planning`, `provision`, `prepush`, `conflict`, `check-failed`, `ci-infra`, `ci-missing`, `ci-unresolved`, `source` |

<!-- end of settings -->

Names that end in `Ms` are milliseconds, and names that end in `Min` are
minutes. Retries belong to the instance. No pause may be longer than one day.
The kind `source` has three retries by default.

Every change by `fedor tune` or self-heal keeps the earlier files in
`history/settings/`. `fedor tune --undo` takes back the last change that is
still in effect, also a change of the sources, and starts or stops the service
of the collectors to match. It does not touch `AGENTS.md`.

`takeLabels` lists the labels of the tickets that this instance takes. It is
empty by default. Set it with `fedor init --take-labels docs,ui` or
`fedor tune --take-labels docs,ui`; `none` empties it. An instance with the
role `general` also takes the tickets that no other instance takes. The roles
are not a setting: they are records in the repository.

`settings/harness.json` belongs to the harness of this instance:

<!-- settings: harness.json -->

| Setting         | Default      | Meaning                                                                                  |
| --------------- | ------------ | ---------------------------------------------------------------------------------------- |
| `kind`          | `cursor-cli` | `cursor-cli`, `claude-code`, `codex`, or `bb`. Cursor is reached only through Cursor CLI |
| `command`       | empty        | The program, when it is not the usual one of this kind                                   |
| `extraArgs`     | empty        | Arguments that are added to every run                                                    |
| `model`         | empty        | The model. Empty leaves the choice to the harness                                        |
| `reviewKind`    | empty        | The harness of the separate reviewer. Empty means the same one                           |
| `reviewModel`   | empty        | The model of the reviewer                                                                |
| `strongerModel` | empty        | The model that self-heal may turn to                                                     |
| `ghCommand`     | `gh`         | The `gh` program                                                                         |
| `permissions`   | `narrow`     | `narrow` or `full`. The reviewer is always narrow                                        |
| `bb.provider`   | empty        | Provider that BB uses                                                                    |
| `bb.projectId`  | empty        | Project in BB. Empty means the one with this checkout                                    |
| `bb.serverUrl`  | empty        | Address of the BB server                                                                 |

<!-- end of settings -->

`fedor init`, and `fedor tune` with a new harness, model, or permissions, run
one short session in an empty directory. The settings are written only when
that session could edit a file and run a command. `fedor tune --harness` with
another kind clears `command`, `extraArgs`, and the models of the earlier one.
`fedor tune check` only looks whether the harness is installed and logged in.

`settings/ingress.json` says what this instance collects. See
[Collectors](#collectors).

`secrets.env` holds optional keys such as `CURSOR_API_KEY`. The target
checkout `.env` is not loaded.

A name that does not exist is an error, also inside an object. The message says
the file, the setting, and the closest known name. A service that starts with
such a mistake does no work, writes the error to its log and to
`fedor status`, and reads the files again on each heartbeat. A service that is
already running goes on with the last valid settings and shows the error in the
same places.

The tables on this page come from the program:
`go test ./internal/config -run Tables -update` writes them, and a test fails
when they are old.

The running loop reads these files on each heartbeat. A change to labels,
the base branch, the CI block, or retries takes effect without a restart.
A phase that is already running keeps the policy version saved at phase
entry.

When `SDLC.md` or `.fedor/process.json` on the base branch changes, the
loop keeps the last matched pair, runs the script check, and starts one
read-only agent comparison. The heartbeat does not wait for that
comparison. The saved result lives in the instance
`state/sdlc-check.json`. `fedor tune check` hashes that same base-branch
pair and reports whether the saved result is current. A local edit is
not the live process. The check itself does not start an agent. Without
an instance, the check takes the owner and repository from the `origin`
remote. It reports whether `gh` can write, whether the configured labels
and base branch exist, whether the CI block agrees with the workflows
that have run, and the base branch rules. When the pair no longer
matches, the running service keeps the last matched pair and may open a
pull request that updates `.fedor/` only.

## Collectors

`.fedor/ingress.json` in the repository says where to look:

<!-- settings: ingress.json -->

| Setting                   | Default                | Meaning                                                        |
| ------------------------- | ---------------------- | -------------------------------------------------------------- |
| `sentry.host`             | `https://sentry.io`    | Address of Sentry                                              |
| `sentry.org`              | empty                  | Organization. Required                                         |
| `sentry.project`          | empty                  | Project. Required                                              |
| `sentry.minEvents`        | `1`                    | Fewer events give no issue yet                                 |
| `sentry.start`            | `manual`               | `auto` starts the issue, `manual` waits for a person           |
| `sentry.noise`            | empty                  | Patterns. A problem whose title or place matches gets no issue |
| `grafana.url`             | empty                  | Address of Grafana                                             |
| `grafana.app`             | empty                  | Application whose alerts count                                 |
| `grafana.project`         | empty                  | Project of the alerts. It may stay empty                       |
| `grafana.infraAlertNames` | empty                  | Alerts whose issues never start by themselves                  |
| `grafana.appAlertNames`   | empty                  | When it is set, only these alerts may start by themselves      |
| `grafana.start`           | `manual`               | As for `sentry`                                                |
| `grafana.noise`           | empty                  | As for `sentry`                                                |
| `aikido.repoName`         | empty                  | Name of the repository in Aikido                               |
| `aikido.severities`       | `["critical", "high"]` | Levels that give an issue                                      |
| `aikido.start`            | `manual`               | As for `sentry`                                                |
| `aikido.noise`            | empty                  | As for `sentry`                                                |
| `brokenBase.start`        | `manual`               | As for `sentry`                                                |

<!-- end of settings -->

`settings/ingress.json` of the instance says whether to look:

<!-- settings: instance-ingress.json -->

| Setting              | Default | Meaning                                      |
| -------------------- | ------- | -------------------------------------------- |
| `maxOpen`            | `20`    | Collected issues that may be open            |
| `checkEveryMin`      | `60`    | Minutes between two checks of a source       |
| `sentry.enabled`     | `false` | Whether this instance collects from Sentry   |
| `grafana.enabled`    | `false` | Whether it collects from Grafana             |
| `aikido.enabled`     | `false` | Whether it collects from Aikido              |
| `brokenBase.enabled` | `false` | Whether it watches the base branch. Needs CI |

<!-- end of settings -->

`fedor tune --sources` writes the four switches. The collectors read through
the harness of the instance, so `fedor tune --harness` with another kind first
reads the sources that are on through it, and changes nothing when one does
not answer. With `auto` in `start` the
issue gets the start label, or the start command where no label is used.

`brokenBase` works only with CI on.

## Defaults

Product defaults live in `defaults/`. The default `SDLC.md` and the default
`.fedor/` files are a pair. Starter copies for a repository live in
`templates/`.

## Several instances

Each instance has its own directory, settings, worktrees, and state. The
instance follows from `--instance`, a slot worktree, or a checkout that
exactly one instance uses. If the choice is not unique, the command changes
nothing and says why.

Several instances may serve one repository. `fedor init` in a repository that
already has one asks whether to add another. With `--json` it needs
`--take-labels`, `--roles`, or both. `fedor tune --roles landing` moves a role
to this instance. `fedor status` lists the instances on other machines too.
`fedor tune check` names roles without a holder, labels of an instance that
GitHub does not have, and issues with `1. claimed` that no instance owns.
`fedor remove` needs an instance without tasks, and passes its roles to the
only other active instance or to the one in `--roles-to`. How they share the
work: [architecture](architecture.md#several-instances).

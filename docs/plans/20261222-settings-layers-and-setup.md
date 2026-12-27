---
title: Settings layers and service setup
summary: Give every setting one home, add SDLC.md, and let an operator connect a repository and start a dispatcher instance through one scripted skill.
status: done
updated: 2026-12-27
part_of: 20261222-dispatcher-target-architecture.md
requires: []
decisions:
  - 20261222-settings-layers.md
  - 20261223-sdlc-and-config-split.md
  - 20261223-sdlc-changes-at-phase-boundaries.md
  - 20261223-minimal-first-start-without-labels-or-ci.md
  - 20261223-instance-identity-and-limits.md
  - 20261223-dispatchers-on-one-machine.md
  - 20261223-one-command-and-strict-settings.md
  - 20261223-minimal-self-contained-runtime.md
  - 20261223-released-command-names.md
  - 20261224-one-command-install.md
  - 20261224-fedor-init.md
  - 20261224-tune-command.md
  - 20261224-cli-flags-and-help.md
  - 20261224-cli-for-agents-and-people.md
  - 20261224-sdlc-overrides-github-repository-settings.md
  - 20261224-repository-rules-read-when-configuring.md
  - 20261224-dev-server-belongs-to-the-application.md
---

# Settings layers and service setup

## Goal

An operator with a GitHub repository runs one skill and ends with a working
dispatcher instance. The skill checks what is there, helps to create what is
missing, and starts the service. Every setting it writes has one clear place
and an effect.

## Current state

Later on 2026-12-25, `fedor init`, the service install, setup that creates
labels and the pull request, `fedor status`, and the fleet commands were
added. The paragraph below was written before that.

Checked on 2026-12-25 in this checkout. Layers, instance paths, secrets
from the instance, `fedor tune check`, the GitHub branch-rule reader,
default `SDLC.md`, starter `templates/` files, and `fedor daemon run` are
present. The loop uses configured labels, the base branch, the CI block,
and the policy version at phase entry. Missing labels halt claiming.
When the base-branch pair changes, the loop keeps the last matched pair,
runs the script check, and starts one agent comparison without waiting.
`fedor tune check` hashes that same base-branch pair. When the pair no
longer matches, the running service may open a pull request that updates
`.fedor/` only. Without an instance, `fedor tune check` takes the owner
and repository from the `origin` remote, and reports write access,
labels, the base branch, and CI agreement. `fedor init`, service
install, setup scripts, and `fedor status` are still open. Connecting a
repository stays with [fedor init](20261224-fedor-init.md). One-command
install stays with [One-command install](20261224-one-command-install.md).

The notes below are the comparison from 2026-12-22 and 2026-12-23, before
the previous implementation was removed.

- There are two layers, and they exclude each other. When `FEDOR_CONFIG_DIR` is
  set, `<repo>/.fedor/` is not read.
- The instance has no name of its own. The service label, state, and worktrees
  come from the checkout's directory name.
- The unit keeps only `FEDOR_REPO_ROOT`, `PATH`, and `FEDOR_CONFIG_DIR`.
  Keys and other variables are lost.
- The target's `.env` is loaded into the dispatcher,
  so the project can change its settings, and application secrets reach agents.
- `labels` and `ciGate` can be configured but have no effect. The code uses
  fixed label names, the branch `main`, the workflow `Quality`, and the job
  `check`. A setup skill built on this would write settings that do nothing.
- CI cannot be turned off. Without a green `Quality` run, work does not move on.
- The daemon creates, renames, and deletes labels when it starts
  (`ensureDispatchLabels`).
- Settings are cached for the life of the process, so a change needs a restart.
- Services run from the checkout of this repository, so switching its branch changes
  the code that the next agents run on.
- Installation checks nothing except that `REPO` is set.
- The default harness is `cursor-sdk`, which needs an API key and is not a CLI.
  The CLI adapters are `cursor-cli` and `bb`.
- The self-heal prompt allows edits to the dispatcher's own code.
- Some tests write to the real `~/.fedor/worktrees` and leave directories there.

## Scope

Included: the layers, the instance and its directory, `SDLC.md` and its match
with `.fedor/`, readiness checks, the setup skill and its scripts, starting the
service, and the limits of self-heal.

Left to other plans: new harness adapters
([CLI harness adapters](20261223-cli-harness-adapters.md)), landing methods,
review rules, owned claims, and shared limits between instances.
Moving the existing `lampa-classes` service is not part of this plan. The
operator removed it on 2026-12-26 and will ask for it separately.

## Design

The decisions listed in the header define the layers, the split between
`SDLC.md` and `.fedor/`, CI and label behavior, and the instance. This section
adds what is needed to build them.

### Instance directory

```text
~/.fedor/<repo>-<hash>/
  instance.json      repository, checkout path, dispatcher version, declined items
  settings/          structured settings of this service
  AGENTS.md          the operator's instructions that specialize this service
  notes.md           notes for agents, written by self-heal
  secrets.env        keys, readable only by the user
  history/           earlier versions of settings and instructions
  state/             registry, queue, lock, heartbeat, result of the SDLC check
  logs/
  worktrees/
  metrics/current.prom
```

The same text is copied to `~/.fedor/machine/metrics/<instance>.prom`.
See [Prometheus metrics](20261224-prometheus-metrics.md).

`~/.fedor/worktrees` already exists and is not an instance. The list of instances
is every directory that has an `instance.json`.

### Installed version

Services run from `~/.fedor/app/<version>/`, not from a checkout. Setup
installs a version there from a commit of this repository, with its
dependencies, and all services on the machine use the same one. Until
[Distribution and updates](20261223-distribution-and-updates.md) adds
releases, that installed tree may still call the runtime that setup used, and
setup may still require a local runtime on a development machine. The released
install is self-contained: the version directory carries its own runtime,
and a new user does not install a runtime. Running setup again installs
a newer version and restarts the services when no session is running.

### Where each existing setting goes

Every setting has exactly one owner. The files are renamed, so that the file name
shows what is inside. This table follows
[How SDLC.md and .fedor/ divide the process](../decisions/20261223-sdlc-and-config-split.md).

| New place                        | Settings that exist today                                                                                                                                                                                                                                                                                 | To be added                                                                                 |
| -------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| `.fedor/process.json`            | `labels`, `ciGate` workflow and job names, all of `ship-gate.json`                                                                                                                                                                                                                                        | CI on or off, base branch, start command, `baseBranchRules`; later landing, review required |
| `.fedor/project.json`            | `provisionCommand`, `formatCommand`, `prepushCommand`, `agentsFiles`, `extraIncludes`. `devCommand` and `stopDevCommand` are removed: the [dev server belongs to the application](../decisions/20261224-dev-server-belongs-to-the-application.md)                                                         |                                                                                             |
| `.fedor/ingress.json`            | Sentry `host`, `org`, `project`, `minEvents`; Grafana `url`, `app`, project name, alert names; Aikido `repoName`, `severities`                                                                                                                                                                            | `start` per source: `manual` (default) or `auto`, owned by stage 6                          |
| Instance `settings/service.json` | `maxSlots`, `ciHoldMs`, `runTimeoutMin`, `tickIntervalMs` for both services, landing delays, CI watchdog, self-heal and improve schedules, `DISPATCH_NOTIFY_HOOK`                                                                                                                                         | Limits that are fixed in code today, such as the format timeout                             |
| Instance `settings/harness.json` | `agent.kind`, `command`, extra arguments, all of `bb`, `model`, `reviewModel`, the stronger model, `gh` and Codex paths                                                                                                                                                                                   | Reviewer's harness, permissions                                                             |
| Instance `settings/ingress.json` | `enabled` for each collector, `maxOpen`                                                                                                                                                                                                                                                                   |                                                                                             |
| Instance `secrets.env`           | `CURSOR_API_KEY`, optional                                                                                                                                                                                                                                                                                |                                                                                             |
| Removed                          | `maxResumes`, which the retry table replaced; `capacityPhases`, `apiKeyEnv`, `labels.renames`, `useBaseWhenMissing`; `serviceName` and `worktreesBase`, which follow from the instance; `statusContext`, `deploy.defaultBranch`, and `quality.workflowName`, which repeat the base branch and CI settings |                                                                                             |
| Removed by a later stage         | `deploy` (stage 1); the consumer vendor gate, `INTAKE_MCP_CONFIG`, the Sentry and Grafana tokens, quality `baselineFiles` and `jobNamePattern` (stage 6). They keep their present place until then                                                                                                        |                                                                                             |

Three placements are less obvious:

- `minEvents` and `severities` are numbers, but they decide which signals deserve a
  ticket. That is the same for everyone, so they are in the repository.
- `maxOpen` limits how much work one service brings in, so it is in the instance.
- The repository says where signals come from, and the instance says whether it
  collects them. Later, two instances will not open the same tickets.

The dispatcher reads no settings and no keys from environment variables. A command can
change a setting for one run with an option, and tests pass their values directly. See
[one command and strict settings](../decisions/20261223-one-command-and-strict-settings.md).

### Default labels and process values

Ordinary setup, when the repository has no labels of its own, creates only these
nine names. Later work reuses the same names. Minimal setup creates none.

| Role          | Default name    | Who sets it on a ticket                              |
| ------------- | --------------- | ---------------------------------------------------- |
| Start         | `go`            | A person with write access                           |
| Plan required | `plan-required` | A person with write access                           |
| Plan approved | `approved`      | A person with write access. `/approve` does the same |
| Land          | `land`          | A person with write access. `/land` does the same    |
| Claimed       | `1. claimed`    | Fedor                                                |
| Plan          | `2. plan`       | Fedor                                                |
| Review        | `3. review`     | Fedor                                                |
| Needs input   | `needs-input`   | Fedor                                                |
| Blocked       | `blocked`       | Fedor                                                |

When a ticket is claimed, the start label is removed. After merge, `land` is
removed. Other labels of the team are left alone. Target setup does not create
`4. ready`, `mq-dropped`, `dispatch-improve`, `source:sentry`, `source:grafana`,
`source:aikido`, `source:quality`, `ship:auto`, or `ship:review`.

If matching labels already exist, setup keeps those names and maps them to the
roles. The repository then shows its own names.

Default values that the repository or the operator may leave unset:

| Setting                        | Default                                                                       |
| ------------------------------ | ----------------------------------------------------------------------------- |
| Base branch                    | `main`                                                                        |
| CI block                       | Off                                                                           |
| Separate review                | Off                                                                           |
| Landing method                 | `queue`                                                                       |
| Landing mode                   | `command`                                                                     |
| Project commands               | Empty; an empty command skips the step                                        |
| Instance `AGENTS.md`           | Empty; the instance is a generalist                                           |
| Unattended session permissions | Narrowest mode that can edit files, run project commands, and use the network |
| Collector `start`              | `manual`                                                                      |
| Process-improvement issues     | Off                                                                           |
| Recovery skill                 | On                                                                            |

The default `SDLC.md` and the default `.fedor/` files are a pair and must pass
the same consistency check. The default `SDLC.md` says, in ordinary language:

- a ticket is ready when a person with write access sets `go`, or comments `/go`;
- a ticket with `plan-required` waits for a plan and for `approved` or `/approve`;
- a pull request branches from `main`, solves one ticket, and links it;
- CI is off until the repository turns it on; with CI off a person merges on GitHub;
- separate review is off unless the repository turns it on; the agent still checks
  its own work before the pull request;
- landing waits for a person's command unless the repository turns on automatic
  landing together with CI and the path lists;
- collected issues wait for a person unless that source has `start: auto`.

### Start without labels

When setup maps or creates labels, the start rule is the configured start label
from a person with write access. When the repository uses no labels, and after
the one-time minimal pass, work starts on a command. The default start command
is the GitHub comment `/go` from a person with write access. `/go` is not a
tenth label. A repository may name another start command in `.fedor/process.json`.
The same access check applies as for the start label.

CLI names for pause, resume, and remove are in
[Settings and docs match](20261223-settings-and-docs-match.md#the-command).

### What agents receive

Every session that works on a ticket, including a review, gets in this order:

1. `SDLC.md`, or the default one. The dispatcher passes it itself, because a harness
   does not load it automatically.
2. The repository's own instructions.
3. The operator's instructions for this instance.
4. The notes from self-heal.

An earlier item wins over a later one.

### Specialization

The third item makes an instance a specialist, for example in interface work or in
fixing production errors. It is `AGENTS.md` in the instance directory, created
empty when the instance is created. While it is empty, the instance works as a
generalist. `instructionsFile` in `settings/service.json` can point to another file
on the machine, so that several instances can share one.

The file is read when a session starts, so a change needs no restart. Status shows
which file is connected and whether it is empty. If the file cannot be read, the
service starts no new sessions and tells the operator, because work without the
specialization could be wrong.

Worktrees are inside the instance directory, so a harness that looks for `AGENTS.md`
in parent directories may load this file by itself. Whether each harness does so is
to be checked, and the file must not reach a session twice.

The file changes how an instance works, not which tickets it takes. Choosing tickets
by specialization matters once a repository can have several instances, and belongs
to stage 3 of the umbrella plan.

Cursor CLI reads `AGENTS.md` from the directories above the worktree, also
above the root of the git repository. This was checked on 2026-12-26. For it
the prompt names the file and does not repeat its text. Other harnesses get
the text.

### Self-heal

The service looks for a failure that came back `healStrikes` times in an agent
run, planning, worktree preparation, or the checks before publication. A wait
for an answer, CI, or a merge is healthy. It starts one session at a time,
once for each problem of an attempt, with a pause of `healCooldownMs`.

The session runs in `state/self-heal/` with narrow permissions and writes a
proposal. The service checks it and applies only the run timeout, the format
timeout, the retries, the model, and one added note. Any other field refuses
the whole proposal. A cause in the repository becomes an issue there without a
label. A defect of the dispatcher is reported in the status and the log.

Each change, also one by `fedor tune`, keeps the earlier settings and notes in
`history/settings/`. `fedor tune --undo` takes back the last one in effect and
keeps the files it replaced. A change that a person took back is named to the
next session, so that it is not proposed again.

### Readiness checks

Stage 0 delivers the initial `fedor` entry point: setup, instance selection,
and starting or inspecting the service installed by setup. It can dispatch
to the existing command implementations. The setup skill and later stages
use that entry point as soon as the relevant commands exist.
[Stage 7](20261223-settings-and-docs-match.md) moves the remaining commands
and removes the old entry points; it does not introduce `fedor` for the
first time.

`fedor tune check` runs without an agent and prints a report for people, or
JSON for the skill. It reports whether the SDLC comparison by an agent is current,
but does not run it.

| Check                                                              | Level       | When it is missing                                                                                                                                             |
| ------------------------------------------------------------------ | ----------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GitHub repository and a local checkout                             | Required    | Help to create or clone it                                                                                                                                     |
| `gh` installed, logged in, and allowed to write to this repository | Required    | Stop and tell the person or agent to install `gh` and log in first                                                                                             |
| A supported harness that completes a short trial run through a CLI | Required    | If one is ready, use it. If several are ready, ask which, or take `--harness`. If none is ready, stop and tell the person or agent to install and log in first |
| `git` and a writable `~/.fedor`                                    | Required    | Explain how to fix it                                                                                                                                          |
| A local runtime, until a self-contained release is installed       | Required    | Needed only for the pre-release install from a commit                                                                                                          |
| launchd or systemd                                                 | Desirable   | Offer to run in the foreground                                                                                                                                 |
| `SDLC.md`                                                          | Desirable   | Draft it from existing documents, or use the default                                                                                                           |
| `.fedor/` present and valid                                        | Desirable   | Compile it from `SDLC.md`, or use the defaults                                                                                                                 |
| A suitable set of ticket labels                                    | Desirable   | Map or create the nine roles, start by `/go`, or choose minimal setup with CI off                                                                              |
| CI that runs on pull requests                                      | Desirable   | If CI is present, `fedor init` takes it. If it is absent, leave the CI block off unless the person asks to add a workflow                                      |
| Tests and linters, and documented commands for them                | Desirable   | Find the commands, or offer a minimal setup                                                                                                                    |
| Agent instructions                                                 | Desirable   | Create a minimal `AGENTS.md`                                                                                                                                   |
| The application starts in a separate worktree                      | Desirable   | Help to write the preparation command                                                                                                                          |
| The harness reaches the chosen Ingress sources                     | Desirable   | Help to connect them, or leave the collector off                                                                                                               |
| Everything agrees                                                  | Consistency | Show each mismatch and offer a fix                                                                                                                             |

"Everything agrees" covers at least:

- `.fedor/` matches `SDLC.md`, and no setting is in the wrong layer.
- Configured labels and the base branch exist on GitHub.
- When CI is on, the configured workflow and job really ran. When a repository has
  CI but the block is off, the report says so.
- Project commands run in a trial worktree.
- Where the dispatcher's own queue is used, CI runs on pushes to
  `merge-queue`, and the account may push to the base branch. Stage 9
  adds the check for GitHub's native queue requirement and the checks
  for ordinary PR merges.
- The base branch rules from GitHub agree with `SDLC.md`, as described
  below.

### Base branch rules

The dispatcher needs the rules of the base branch: who may push, which
checks and approvals are required, whether GitHub's native merge queue is
required, and which merge methods are allowed. It takes them from GitHub
when it can read them and from `SDLC.md`, and `SDLC.md` wins, as
[SDLC.md overrides GitHub repository settings](../decisions/20261224-sdlc-overrides-github-repository-settings.md)
and [Repository rules are read when the configuration is prepared](../decisions/20261224-repository-rules-read-when-configuring.md)
require. Stage 9 uses the result; this stage reads, combines, stores, and
reports it.

Today the dispatcher reads no branch protection, ruleset, or merge
setting, and land and mq-failure set `ALLOW_MAIN_PUSH`, the hook
convention of one consumer repository.

**The rules.** The list is closed: a new rule needs a change to this plan.

| Rule                | GitHub source                                                                                                  | What stage 9 does with it                                                                                                                                    |
| ------------------- | -------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `protected`         | branch endpoint                                                                                                | Context for the report                                                                                                                                       |
| `pushRestricted`    | ruleset `update` and `pull_request`, classic `restrictions`, and classic reviews that also bind administrators | The queue cannot fast-forward the base branch; setup offers the `pull-request` method                                                                        |
| `requiredChecks`    | ruleset `required_status_checks`, classic `required_status_checks`                                             | Landing waits for them. Checks missing from the CI settings are reported                                                                                     |
| `requiredApprovals` | ruleset `pull_request`, classic `required_pull_request_reviews`                                                | Landing waits for that many approvals. Setup warns when the `gh` account cannot approve its own pull request                                                 |
| `codeOwnerReview`   | the same                                                                                                       | Landing waits for a code owner                                                                                                                               |
| `nativeMergeQueue`  | ruleset `merge_queue`                                                                                          | Both methods refuse to land                                                                                                                                  |
| `linearHistory`     | ruleset `required_linear_history`, classic `required_linear_history`                                           | No merge commits                                                                                                                                             |
| `mergeMethods`      | repository endpoint                                                                                            | Methods the `pull-request` landing may use                                                                                                                   |
| `pushEnvironment`   | none                                                                                                           | Variables the repository's hooks expect when the dispatcher pushes the base branch or `merge-queue`, such as `ALLOW_MAIN_PUSH`. Only `SDLC.md` can name them |

**State of a rule read from GitHub.**

- **known**: GitHub returned the value.
- **absent**: GitHub said the rule is not there: `404 Branch not protected`,
  or an empty list of rules.
- **unknown**: GitHub refused or failed: `403`, a network error, or a
  `protected: true` branch whose protection the readable rulesets do not
  explain while classic protection cannot be read.

`unknown` is never treated as `absent`.

**Reading GitHub.** One read, in this order. Each request records its own
result, so a later failure keeps the earlier ones.

1. `gh api repos/{owner}/{repo}`: default branch, merge methods, and the
   account's `permissions`.
2. `gh api repos/{owner}/{repo}/branches/{base}`: the `protected` flag.
3. `gh api repos/{owner}/{repo}/rules/branches/{base}`: active ruleset rules.
   This needs metadata read, not admin.
4. `gh api repos/{owner}/{repo}/branches/{base}/protection`: classic
   protection, only when `permissions.admin` is true. Without admin this
   request is skipped.

The account needs write access, not admin, so classic protection is often
unreadable. A ruleset applies to the account unless GitHub reports a
bypass for it.

**Reading `SDLC.md`.** `SDLC.md` states rules in words, for example "only
the merge queue pushes to `main`, with `ALLOW_MAIN_PUSH=1`" or "two
approvals before merge". The agent compiles each such statement into
`.fedor/process.json`:

```json
{
  "baseBranchRules": {
    "requiredApprovals": 2,
    "pushEnvironment": { "ALLOW_MAIN_PUSH": "1" }
  }
}
```

A rule `SDLC.md` does not mention is left out. The comparison of `SDLC.md`
and `.fedor/` covers this section like any other. Nothing read from GitHub
is written into `.fedor/`.

**Combining.** For each rule:

1. `SDLC.md` names it: the effective value is from `SDLC.md`. If GitHub's
   value is known and differs, record a mismatch.
2. `SDLC.md` is silent, GitHub's value is known or absent: use GitHub's.
3. `SDLC.md` is silent, GitHub's value is unknown: the rule stays unknown.

`SDLC.md` decides what the dispatcher does; it does not lift a rule that
GitHub enforces. When `SDLC.md` is stricter, the dispatcher enforces the
stricter rule itself. When it is looser, GitHub refuses the write, and
stage 9 reports that refusal as the mismatch. An unknown
`nativeMergeQueue` stops landing until it is known or `SDLC.md` names it.
Other unknown rules do not stop landing: GitHub enforces them.

**When.** The rules are read and combined while the configuration is
prepared and checked against `SDLC.md`: in `fedor init`, in `fedor tune`
and `fedor tune check`, and in the comparison that runs when the pair on the
base branch changes. The result is saved in the instance `state/` with the
result of the SDLC check: base branch, time of the read, the account's
permissions, and each rule with its state, value, and source (`sdlc`,
`github`, or `unknown`). The service does not read the rules again on
start or on a schedule. Stage 9 adds one exception that the
[native queue decision](../decisions/20261223-native-merge-queue-out-of-scope.md)
requires.

**Report.** `fedor tune check` lists every rule with its effective value,
its source, and each mismatch, in text and JSON. A mismatch, or an unknown
rule that stops landing, is a consistency finding with an offered fix:
usually a sentence for `SDLC.md`, or admin read access for the account.
`fedor status --instance <name>` shows the time of the read and the rules
that stop landing.

### The setup skill

The documented way to create an instance is `fedor init` from an
application checkout, then `skills/dispatcher-setup`. The one install
command runs `fedor init` after it installs Fedor from such a checkout.
Until a self-contained release exists, the skill may still be obtained
with a skill installer. After that release, the one-command installer installs
the skills. Scripts do everything that can be decided by rules. The agent
does what needs judgement.

`fedor init` applies the checks, the warning about running dispatchers,
the three SDLC outcomes, and CI adoption in
[fedor init](20261224-fedor-init.md). Setup starts only after those
required checks pass. If one harness is ready, setup uses it. If several
are ready, setup asks which one to use, unless `--harness` already named
one. `fedor tune` continues or changes an instance that already exists.
Every choice those commands ask also has a flag, as
[CLI flags and help](20261224-cli-flags-and-help.md) requires.

| Scripts                                                  | Agent                                                       |
| -------------------------------------------------------- | ----------------------------------------------------------- |
| Run the checks and detect programs, logins, and services | Explain the results and ask about choices                   |
| Create labels and write files from templates and answers | Read existing documents and draft `SDLC.md`                 |
| Validate `.fedor/` and its names                         | Compile `SDLC.md` into `.fedor/`, and compare their meaning |
| Open the pull request with repository files              | Propose test, linter, and preparation commands              |
| Create the instance, write settings, install, and start  | Recommend a configuration and agree on it with the operator |

Sequence:

1. **Check.** Run all checks and find instances already serving the repository.
2. **Required items.** Fix them together. The skill does not continue without
   them.
3. **Process.** If a ready `SDLC.md` and `.fedor/` already exist, take
   them. If the repository is already set up well, offer to create the
   configuration from what it has. Otherwise offer the base process. The
   person can refuse.
4. **Other desirable items.** For each missing one, create a minimal version or
   decline it. Declined items are saved, are shown in the status, and use the
   dispatcher's defaults.
5. **Repository settings.** Compile `.fedor/`, and compare it with `SDLC.md`.
6. **Repository changes.** Put new files in one pull request. Labels are created
   after the operator confirms the list. Ordinary setup without existing labels
   offers the nine default names above.
7. **Instance.** Suggest the harness, model, slot limit, Ingress, and
   notifications from what was found, and agree on them. Offer to fill in the
   instance's `AGENTS.md`, or to connect another file.
8. **Install.** Write the instance directory and install the service paused. A
   paused service observes but does not claim.
9. **Verify.** Check the heartbeat, GitHub access, the harness as seen from
   inside the service, and a trial worktree.
10. **Start.** Claiming turns on after the pull request is merged. With nothing to
    merge, it turns on at once. The skill shows how to give the service a first
    ticket, see its status, pause claiming with `fedor pause`, resume it with
    `fedor resume`, and remove the instance with `fedor remove`.

`fedor init` connects a repository that has no instance yet. `fedor tune`
can be run again at any time. It continues an unfinished setup, or checks
and changes an existing instance. `daemon install` refuses to run for an
instance whose required checks have not passed.

### Minimal setup and first start

The skill offers an explicit minimal path when the repository writer declines
labels and CI. It records that choice as authorization for one initial pass
over open issues without linked work. It does not create labels or a CI
workflow, and it does not infer a choice from absent files or labels. Required
checkout, GitHub access, and harness checks still run. With no setup PR to
wait for, start after verification.

Stage 0 records and reports the choice. Until the backlog pass in
[Choosing work](20261223-choosing-work.md) is available, this mode still
supports starting tickets by command. Stage 4 consumes the explicit
authorization only once and owns the end-to-end first-run acceptance.
With CI off, publication is still available and people merge on GitHub.
The handoff from setup to stage 4 identifies the stable GitHub repository
and the writer's recorded choice. A rerun of setup reads the existing
choice and pass state; it does not reset a consumed authorization or
turn an existing repository SDLC into minimal mode.

### Applying SDLC changes

Read `SDLC.md` and the repository process settings as one version from the
repository's process source, not a worktree. Keep the last active version
while a new pair is invalid or its consistency check is pending; activate
the matched pair together once it validates. The heartbeat never waits for
an agent to finish the comparison.

When the pair on the base branch no longer matches, the running service keeps
the last matched pair, tells the operator, names the sentence and the setting,
and may open a pull request that brings `.fedor/` to the already written
`SDLC.md`. It never rewrites `SDLC.md`. A local edit or an unmerged pull
request is not the live process.

Store the selected policy version when a unit of work enters a phase. A
new unit immediately gets the active version. A unit already in a phase
finishes it under its stored version, including any retry or restart.
Select the latest active version at the next phase boundary and revalidate
what it requires. If the boundary would require changing the target of an
open PR or otherwise moving incompatible work, preserve the current state
and report why the phase cannot begin. Retain the old snapshot while it is
still referenced.

The saved validation result names the exact input revision or digest. If
another edit arrives while the comparison runs, a late result for the
previous inputs cannot activate the newer pair or replace a pair already
activated after it. Save the selected policy with the phase transition
before launching work in that phase. A retry or restart reads that record;
it does not reselect the phase's policy.

### When labels disappear

The service checks its configured labels on each heartbeat. If one is missing, it
stops claiming and stops moving tasks between phases. Running sessions may finish,
and their results stay in the worktrees. Finishing and saving the work of a closed
issue continue. The operator is told which labels are missing. Work
continues once the labels are back or the settings are changed. A failed request
to GitHub does not count as a missing label.

## Model

Quint module: `spec/quint/policy.qnt`. Prefix: `SL`. Only the rules that
decide behavior at run time are modeled: SDLC versions at phase
boundaries, missing labels, and the minimal setup authorization. Bounds:
three edits of the process pair, two tasks, phases `plan`, `implement`,
`review`, `landing`.

### State

| Variable        | Meaning                                                                            | Owner                               |
| --------------- | ---------------------------------------------------------------------------------- | ----------------------------------- |
| `pair`          | Revisions of `SDLC.md` and `.fedor/` on the base branch, in the order they arrived | GitHub                              |
| `validation[r]` | For revision `r`: `pending`, `valid`, `invalid`, or `mismatch(sentence, setting)`  | Instance durable                    |
| `active`        | The active policy version                                                          | Instance durable                    |
| `snapshots`     | Retained policy versions                                                           | Instance durable                    |
| `task[t]`       | Phase, the policy version saved at entry, and whether its session was launched     | Instance durable                    |
| `labels`        | Configured labels that exist on GitHub, or `unknown` after a failed request        | GitHub                              |
| `halted`        | Claiming and phase changes are stopped because a label is missing                  | Instance volatile                   |
| `authorization` | Minimal setup authorization: absent, recorded, consumed                            | GitHub repository identity, durable |

### Actions

- `edit(r)`: a merge to the base branch changes the pair.
- `validate(r)`: the script check and the agent comparison end, at any
  later step, with a result for exactly revision `r`.
- `activate(r)`: `r` is valid, it is the newest revision with a result, and
  no later revision was activated.
- `enterPhase(t, p)`: saves `active` with the phase before launching work.
  If the new policy requires moving incompatible work, such as retargeting
  an open PR, the task keeps its state and reports why.
- `retry(t)`, `restart`: read the saved version and never reselect it.
- `release(v)`: drops a snapshot that no task references.
- `labelDeleted(l)`, `labelRestored(l)`, `labelReadFails`: the environment.
- `setupMinimal(u)`: an explicit choice by a writer records the
  authorization. `setupRerun` and any other path record nothing.

### Environment

FM1, FM2, FM4, FM6. Agent comparisons can finish in any order.

### Invariants

- **SL-I1 `phaseKeepsVersion`.** A task in a phase uses the version saved
  at entry, through retries, restarts, transfers, and version switches.
- **SL-I2 `newWorkGetsActive`.** A task entering its first phase saves the
  version active at that step.
- **SL-I3 `onlyValidPairsActive`.** `active` is always a valid pair.
  Pending, invalid, and mismatched revisions never become active.
- **SL-I4 `lateResultCannotActivate`.** A result for revision `r` never
  activates `r` after a later revision was activated, and never activates a
  later revision.
- **SL-I5 `referencedSnapshotKept`.** Every version saved on a task is in
  `snapshots`.
- **SL-I6 `boundaryRevalidates`.** On entry to a phase, evidence is checked
  against the new version. Work that would have to move is kept with a
  reason and does not enter.
- **SL-I7 `policySavedBeforeLaunch`.** No session of a phase starts before
  that phase's version is saved.
- **SL-I8 `missingLabelHalts`.** While a configured label is missing, no
  ticket is claimed and no task changes phase. A failed request alone does
  not halt. Finishing and saving the work of a closed issue are not halted.
- **SL-I9 `authorizationOnlyByChoice`.** The authorization is recorded only
  by an explicit minimal choice, at most once per repository identity.

### Liveness

- **SL-L1 `labelsBackResume`** (F1, F2). After the labels are restored,
  claiming and phase changes resume, unless a label is deleted again before
  the service sees it.
- **SL-L2 `validPairActivates`** (F1). The newest valid revision eventually
  becomes active when no newer one arrives.

### Witnesses

- **SL-W1 `twoVersionsRunTogether`.** One task finishes a phase under the
  old version while a new task runs under the new one.

### Scenarios

| ID    | Acceptance item                                                                                                         | Checked by                |
| ----- | ----------------------------------------------------------------------------------------------------------------------- | ------------------------- |
| SL-S1 | Only an explicit minimal choice records the authorization                                                               | SL-I9                     |
| SL-S2 | Deleting a label stops the service; restoring it resumes and loses nothing                                              | Test; SL-I8, SL-L1        |
| SL-S3 | A contradicting `SDLC.md` keeps the last matched pair                                                                   | SL-I3                     |
| SL-S4 | A change during a phase: new units get it, a retry keeps the saved one after restart, the next phase checks the new one | Test; SL-I1, SL-I2, SL-W1 |
| SL-S5 | Two edits during validation: a late result for the first does not win                                                   | SL-I4                     |

### Not modeled

Setup dialogs, the content of `SDLC.md` and `.fedor/`, the label names, the
instance directory and its files, and how the comparison of meaning works.

## Steps

- [x] Load all layers together. In the schema, declare the one owner of each
      setting, and split the files as described above. Make tests use a temporary home.
- [x] Add the instance: its name, directory, paths, `--instance`, and a list of
      instances on the machine.
- [x] Load secrets from the instance, and stop loading the target's `.env`.
- [x] Make the dispatcher use the configured labels and base branch.
      Read `.fedor/` and `SDLC.md` together without a restart. Persist the
      policy version for each running phase and use the active version only
      for new work or when entering the next phase. Ingress
      collectors get the same in [Clean boundaries](20261223-clean-boundaries.md).
- [x] Make CI a block that can be turned off, with everything that depends on it,
      and change the default to off. The loop skips CI waits when the block is off, and `fedor init`
      writes the block explicitly.
- [x] Replace label creation at start with a check that stops the service.
- [x] Add the default `SDLC.md` and a template with the nine label roles, `/go`,
      CI off, review off, and landing by command; pass `SDLC.md`, the
      instance's `AGENTS.md`, and its notes to every session.
- [x] Create only those nine labels on ordinary setup, map existing names, and
      remove the start label on claim.
- [x] Add the comparison of `SDLC.md` and `.fedor/`: the script part, the agent
      part, and the saved result.
- [x] Add the initial `fedor` entry point and `fedor tune check` with the
      human-readable report and JSON output.
- [x] Read the base branch rules from GitHub with the three states, and test
      the reader with recorded `200`, `404`, `403`, and empty responses, with
      and without admin.
- [x] Add `baseBranchRules` to `.fedor/process.json` and the default
      `SDLC.md`, combine them with GitHub's rules, save the result with the
      SDLC check, and show rules and mismatches in `fedor tune check` and
      `fedor status`.
- [x] Add the scripts that create labels, files, and the pull request.
- [x] Install the dispatcher as a version, and run services from it. Keep
      the layout ready for a self-contained release: the version directory
      is the only place services run from.
- [x] Add the scripts that create, install, verify, pause, and start an instance.
- [x] Record explicit minimal setup without creating labels or CI; expose
      the recorded first-run choice to the backlog selection in stage 4. Stage 4 does not use the
      recorded choice yet.
- [x] Limit self-heal to the instance directory, with history and undo.
- [x] Write the `dispatcher-setup` skill. Update the README, `docs/`, the root
      `SKILL.md`, and `dispatch-loop`. Remove `PROFILE` from the documented path.
      Start that skill from `fedor init`. The call from the
      installer belongs to [One-command install](20261224-one-command-install.md).

## Acceptance

- [x] The installed version can run the setup, instance, and service commands
      used by this stage without waiting for the CLI consolidation in stage 7.
- [x] The same works for a repository with another base branch, CI workflow, and
      label names.
- [x] Without any one required item, setup stops and says how to fix it.
      Missing `gh` or a missing harness produces the install-and-login
      instruction from [One-command install](20261224-one-command-install.md).
      One ready harness is used without a question. Several ready harnesses
      produce a question.
- [x] With every desirable item declined, the instance still starts, and its
      status lists what was declined. A ticket started by command becomes a pull
      request, nothing waits for CI, and a merge by a person completes the task.
- [x] Only an explicit minimal choice records first-run backlog authorization.
      Re-running setup or encountering missing configured labels does not create it.
- [x] Deleting a configured label stops the service with a notice. Restoring it
      resumes work, and nothing is lost.
- [x] A changed rule in `SDLC.md` that contradicts `.fedor/` is reported once,
      with the sentence and the setting. The service keeps the last matched
      pair and may open a pull request that updates `.fedor/` only.
- [x] Ordinary setup without existing labels creates only `go`, `plan-required`,
      `approved`, `land`, `1. claimed`, `2. plan`, `3. review`, `needs-input`,
      and `blocked`. Claiming removes `go`. A later start without labels uses
      `/go` from a person with write access.
- [x] On a repository without protection, every rule read from GitHub is
      `absent`. With a ruleset that requires the native queue, an account
      without admin still reads it. With classic protection and no admin,
      the affected rules are `unknown`, and the report names the fix.
- [x] When `SDLC.md` requires two approvals and GitHub one, the effective
      value is two, and `fedor tune check` shows the mismatch. No value read
      from GitHub appears in `.fedor/`.
- [x] The service reads the base branch rules only while the configuration
      is prepared and checked, not on start or on a schedule.
- [x] A heartbeat makes no LLM call to read the process.
- [x] When process settings change during an active phase, a new unit uses the
      newly validated version, a retry of the old phase uses its saved version
      even after restart, and entry to the next phase checks the new policy.
- [x] Two process edits arrive while validation is pending. A late validation
      for the first edit cannot activate the second or replace its active
      snapshot after it passes its own check.
- [x] A new instance has an empty `AGENTS.md`. Text added to it reaches the next
      session once, without a restart, and self-heal never changes it.
- [x] Two repositories with the same directory name run side by side.
- [x] Switching the branch in a checkout of this repository does not affect a running
      service.
- [x] An interrupted setup continues from where it stopped.
- [x] A test fails when a setting has no owner or no reader.

## Progress

- 2026-12-22: Draft written from the operator's description of the layers and the
  setup process.
- 2026-12-23: The operator answered the open questions. `SDLC.md` became the
  source for `.fedor/`, CI is off by default, missing labels stop the service, and
  the instance uses a hash in its name and the existing checkout.
- 2026-12-23: The operator moved timeouts and retries to the instance, and settled
  what happens on a mismatch and which permissions agents get. Added the placement
  of every existing setting for review.
- 2026-12-23: The operator accepted the split and the placement of settings, and
  asked for a custom instructions file for each instance. It is the instance's own
  `AGENTS.md`, created empty. No open questions remain.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: The operator agreed that services run from an installed version, which
  adds one step to this plan. It stays approved.
- 2026-12-23: Settings for deployment, the consumer package manager, MCP
  access, and code quality moved to the list of removed ones, after the
  decisions for stage 6. The plan stays approved.
- 2026-12-23: The operator dropped environment variables altogether. The plan stays
  approved.
- 2026-12-23: Defined the minimal setup choice and when a new SDLC version
  takes effect. Stage 4 owns the initial backlog pass.
- 2026-12-23: Assigned the initial `fedor` entry point to setup and added
  reusable handoff and validation checks for later stages.
- 2026-12-23: The operator required a self-contained runtime install for the
  released product. Pre-release setup may still use a local runtime. The
  plan stays approved.
- 2026-12-23: User documentation now answers the first-run question for a
  person who does not know SDLC: setup drafts or uses the default process,
  and fully automatic work still needs explicit CI, start, and landing
  settings. The default `SDLC.md` text is still unwritten.
- 2026-12-23: User documentation now says an existing team process with its
  own labels, tests, and review is mapped, not replaced. Setup already
  plans to map or create labels and to draft `SDLC.md` from existing
  documents.
- 2026-12-23: User documentation now says a running service notices a
  changed `SDLC.md` and `.fedor/` on the repository's default branch
  without a restart, keeps the last matched pair while a new pair is
  pending or mismatched, and does not treat a local or unmerged edit as
  the live process.
- 2026-12-23: User documentation now explains the detection itself: the
  service stores a fingerprint of both files, skips an unchanged pair,
  and on a change runs the script check and one agent comparison of
  meaning without making the queue wait for that comparison.
- 2026-12-23: User documentation now lists the label roles Fedor sets and
  the command labels people set. The default label names after the rewrite
  are still unwritten, except roles already named in plans such as
  `1. claimed`, `needs-input`, and `blocked`.
- 2026-12-23: User documentation now says that after install and ordinary
  setup the repository can have only `go`, `plan-required`, `approved`,
  `land`, `1. claimed`, `2. plan`, `3. review`, `needs-input`, and
  `blocked`. Later work reuses those names. Minimal setup still creates
  none. The default `SDLC.md` prose is still unwritten.
- 2026-12-23: User documentation now says remarks on finished work are
  written as a GitHub comment from a person with write access, preferably
  on the pull request. The same attempt continues. `/retry` is not used
  for this. Requested changes on GitHub hold the merge. A land command
  already given stays in force after the fix. The default `SDLC.md` prose
  is still unwritten.
- 2026-12-23: User documentation now has a daily-work example: open an
  issue and start it, review the pull request, comment on findings, and
  hand the change to landing on the base branch. Deploy after that merge
  stays a repository CI step. The default `SDLC.md` prose is still
  unwritten.
- 2026-12-23: Compared the user pages with this plan. Recorded the nine
  default labels, the default process values, the required default
  `SDLC.md` content, `/go` as the start command when labels are not used,
  and the offer of a pull request when `SDLC.md` and `.fedor/` diverge.
  The shipped default `SDLC.md` file is still unwritten; its required
  content is now in this plan.
- 2026-12-23: The operator accepted `/go` and the instance commands
  `pause`, `resume`, and `remove` as the contract.
- 2026-12-24: The operator required one-command install. Setup now starts
  from that command when it runs in an application checkout, and the
  required `gh` and harness checks follow
  [One-command install](20261224-one-command-install.md). The plan stays
  approved.
- 2026-12-24: Connecting a repository is now `fedor init`. Ready SDLC
  configuration is taken as it is. Existing CI is adopted. Changing an
  existing instance stays with `fedor tune`. The plan stays approved.
- 2026-12-24: The instance directory includes `metrics/current.prom`, copied
  to the machine metrics directory. The plan stays approved.
- 2026-12-24: Harness, configuration, and the other setup choices can
  also be given as flags. The plan stays approved.
- 2026-12-24: The operator asked to include the base branch rules in this
  stage: they are read from GitHub while the configuration is prepared and
  checked, combined with `SDLC.md`, which wins, and reported. Stage 9 uses
  them. The `gh` requests were tried with an admin account on an
  unprotected branch; reading without admin follows GitHub's documentation
  and is not yet tried. The plan stays approved.
- 2026-12-24: The dev server belongs to the application, so `devCommand`
  and `stopDevCommand` leave `.fedor/project.json`. The plan stays approved.
- 2026-12-24: Added the Model section for the Quint model, covering SDLC
  versions at phase boundaries, missing labels, and the minimal setup
  authorization. Goal and scope are unchanged. The operator settled that a
  missing label stops claiming and phase changes, while finishing and saving
  the work of a closed issue continue. The plan stays approved.
- 2026-12-25: Cursor SDK is no longer a harness, as
  [Cursor runs only through its CLI](../decisions/20261225-cursor-runs-only-through-its-cli.md)
  says. `CURSOR_API_KEY` is optional. The plan stays approved.
- 2026-12-25: Work started in the main checkout at the operator's request.
  Layers, instance paths, secrets loading, `fedor tune check`, and the
  GitHub branch-rule reader landed. Label, CI, missing-label halt, policy
  version, and instruction-bundle types have unit tests. The dispatcher
  loop, setup scripts, `fedor init`, `fedor status`, agent comparison of
  `SDLC.md`, and service install are still open.
- 2026-12-25: Default `SDLC.md` and starter `templates/` files are present.
  Passing those texts into a live session still waits for the dispatcher
  loop. Stale `templates/.fedor` fragments and `templates/examples/` were
  removed so they cannot be loaded as live config. Instance
  `settings/service.json` now holds `accessTtlMs` and `retries` next to
  `maxResumes`. The plan stays in progress.
- 2026-12-25: Combined verification. Empty `templates/examples/`
  directories were removed. Architecture, skills, and user pages now say
  install, `fedor init`, and the loop are not in this checkout yet. The
  plan stays in progress.
- 2026-12-25: The dispatcher loop now reads configured labels, the base
  branch, the CI block, and the policy version. Missing labels halt
  claiming and phase changes on heartbeat, with no LLM call. Sessions
  receive `SDLC.md`, repository instructions, instance `AGENTS.md`, and
  notes. Claiming removes `go`. Setup, `fedor init`, install, Ingress
  collectors, and `lampa-classes` remain open. The plan stays in progress.
- 2026-12-25: Combined verification. Missing labels halt claiming and
  write the names to the instance log. The agent comparison of `SDLC.md`
  and `.fedor/`, setup, `fedor init`, and live GitHub acceptance stay
  open. The plan stays in progress.
- 2026-12-25: The loop now compares `SDLC.md` and `.fedor/` with the
  script check and one read-only agent session. The heartbeat does not
  wait. A late result for an older digest does not activate.
  `fedor tune check` reports whether the saved comparison is current.
  `skills/dispatcher-setup` describes the readiness check, start, and
  pause that this checkout can do. `fedor init`, one-command install,
  setup scripts that create labels, service install, `fedor status`, and
  moving `lampa-classes` stay open. No instance is configured under
  `~/.fedor/`. The plan stays in progress.
- 2026-12-25: Combined verification of the third wave. The loop now reads
  `SDLC.md` and `.fedor/process.json` from the base branch only. A local
  edit is not the live process. A mismatch is written once to the instance
  log with the sentence and the setting. `make ci` passed. Live GitHub
  acceptance, `fedor init`, setup scripts, service install, a pull request
  that repairs `.fedor/`, and moving `lampa-classes` stay open. The plan
  stays in progress.
- 2026-12-25: `fedor tune check` now hashes `SDLC.md` and
  `.fedor/process.json` from the base branch, the same pair the loop
  uses. A local edit does not change that digest. When the pair no longer
  matches, the running service keeps the last matched pair and may open a
  pull request that updates `.fedor/` only. `fedor tune check` also
  reports whether the configured labels exist on GitHub. Live GitHub
  acceptance of a running instance, `fedor init`, setup scripts that
  create labels, service install, `fedor status`, and moving
  `lampa-classes` stay open. The plan stays in progress.
- 2026-12-25: Without an instance, `fedor tune check` reads the owner
  and repository from the `origin` remote. Live check on this checkout:
  required items passed; `gh` can write; `main` exists; the nine
  dispatcher labels are missing; the CI block is off and GitHub currently
  lists no workflow; `main` is unprotected. No instance is configured
  under `~/.fedor/`. A live repair pull request was not tried. Ordinary
  setup that creates labels stays with `fedor init`. The plan stays in
  progress.
- 2026-12-25: Combined verification of the fourth wave. `fedor tune check`
  and the loop hash the same `origin/<base>` pair of `SDLC.md` and
  `.fedor/process.json`. A local edit does not change that digest. Repair
  now inspects committed and uncommitted paths against the base branch,
  refuses a pull request that changes `SDLC.md` or any file outside
  `.fedor/`, and can open a pull request when the session already
  committed `.fedor/` only. Live GitHub acceptance of a running instance,
  a live repair pull request, `fedor init`, setup scripts that create
  labels, service install, `fedor status`, and moving `lampa-classes`
  stay open. The plan stays in progress.
- 2026-12-25: The first loop did not take a ticket to a pull request when
  the built program was run against a fake GitHub: earlier steps were marked
  done from unit tests alone. The loop was rewritten. `fedor init` now
  creates missing labels, opens the setup pull request, installs the service
  from a kept copy of the program, and turns claiming on after the merge.
  Every single call to `git` and `gh` was refused once in turn, and setup
  still finished without a second pull request. `fedor status` shows the base
  branch rules.
  Checked with fake GitHub and harness programs only. No instance was
  connected to a live repository, and no real harness session was started.
  `fedor init --dry-run` was tried on this repository. Self-heal, Ingress,
  and moving `lampa-classes` stay open. The plan stays in progress.
- 2026-12-25: Live trial at the operator's request on the private repository
  `hemantic/fedor-live-trial`, with Cursor CLI. `fedor init` created nine
  labels, took the workflow `Tests` and its job `check`, and opened the setup
  pull request. A ticket with `go` did not start before that merge. It then
  became a pull request, a remark was answered in the same pull request after
  CI passed, and a merge ended the task with no branch or worktree left.
  The agent comparison of `SDLC.md` returned `valid`.
  One defect was found: the first ticket ran under the defaults, with CI off,
  while the merged pair was still being compared. Claiming now starts only
  when the merged pair is active. That fix has tests, and was not repeated
  live. The loop ran in the foreground; no login service was installed. A
  second account, the minimal path, other names, and `lampa-classes` were not
  tried. The plan stays in progress.
- 2026-12-26: Added self-heal with history and undo. Every acceptance
  criterion except two was checked by a test; new scenarios cover a process
  change during a phase and a restart, a mismatch after a matched pair, a
  label deleted during work, and settings without an effect. Defects found
  and fixed: with a label missing, a finished run was still published and
  moved to review; Cursor got the instance's `AGENTS.md` twice; the test for
  settings without a reader accepted a setting that was only loaded.
  `maxResumes` had no effect and was removed. Real Cursor CLI wrote a valid
  self-heal proposal for a made-up failure; self-heal was not tried on a live
  repository.
  Open: setup by the skill on a clean machine account; moving
  `lampa-classes`; Ingress collectors, which
  [Clean boundaries](20261223-clean-boundaries.md) builds; and an issue in
  the dispatcher's repository for a defect found by self-heal. The
  [instance decision](../decisions/20261223-instance-identity-and-limits.md)
  asks for that issue. It would publish text about a private project in
  another repository, so the operator has to settle it. The plan stays in
  progress.
- 2026-12-26: The operator had both old `lampa-classes` services stopped. They
  had no active slots, claims, or queue items, and had never claimed a task.
  Their files stay in place, and their start at login is off. No instance
  replaces them yet: the repository has no CI for pull requests, only a
  workflow that also deploys. A rehearsal of `fedor init` there found three
  open defects: it does not see a service of the old program, `--dry-run`
  fetches the base branch, and the message for `--ci` without CI contradicts
  itself. All three were fixed the same day, see
  [fedor init](20261224-fedor-init.md).
- 2026-12-26: The operator removed the move of `lampa-classes` from this plan,
  with its step and its acceptance criterion. The CI step is complete without
  it: the only existing installation is stopped, and `fedor init` writes its
  CI settings explicitly when it is connected.
- 2026-12-26: The operator closed this plan with three items moved to the
  plans that build their parts: configured labels and base branch in Ingress
  to [Clean boundaries](20261223-clean-boundaries.md), the installer's call
  of `fedor init` to [One-command install](20261224-one-command-install.md),
  and the check of the setup skill on a clean machine account to
  [Distribution and updates](20261223-distribution-and-updates.md). Not tried
  live: a second account, the minimal path, and other label names.
- 2026-12-26: Corrected the source of `pushRestricted` while building stage 9. A
  ruleset with `non_fast_forward` refuses only force pushes, and the queue never
  needs one. A ruleset with `pull_request` refuses every direct push.

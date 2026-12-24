---
title: fedor init
summary: After Fedor is installed, fedor init connects a repository: it checks gh, harness, and the checkout, warns about running dispatchers, adopts existing SDLC and CI, and lets the person refuse a new configuration.
status: approved
updated: 2026-12-25
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
  - 20261223-cli-harness-adapters.md
  - 20261224-one-command-install.md
decisions:
  - 20261222-settings-layers.md
  - 20261223-sdlc-and-config-split.md
  - 20261223-minimal-first-start-without-labels-or-ci.md
  - 20261223-instance-identity-and-limits.md
  - 20261223-released-command-names.md
  - 20261224-one-command-install.md
  - 20261224-fedor-init.md
  - 20261224-tune-command.md
  - 20261224-cli-flags-and-help.md
  - 20261224-cli-for-agents-and-people.md
  - 20261225-cursor-runs-only-through-its-cli.md
---

# fedor init

## Goal

A person who already has Fedor on the machine opens an application
checkout, runs `fedor init`, and gets a dispatcher for that repository.
The command reuses a ready configuration when the repository already has
one, and otherwise offers to create it. An agent given the setup page can
do the same work.

## Current state

Checked on 2026-12-24 by reading the documents and the current checkout.
Nothing was run.

- User pages now say connecting a repository is `fedor init`, and
  changing an existing instance is `fedor tune`.
- `docs/user/commands.md` lists `fedor init`, `fedor tune`, and
  `fedor tune check`.
- [Released command names](../decisions/20261223-released-command-names.md)
  does not name `fedor init`.
- [Settings layers and service setup](20261222-settings-layers-and-setup.md)
  already drafts `SDLC.md`, maps labels, and treats CI as desirable. It
  still leaves CI off by default even when the repository already has CI,
  and only reports that mismatch.
- [One-command install](20261224-one-command-install.md) starts repository
  setup from the install command when that command runs in a checkout.
- The previous checkout had no `fedor` command. Services were installed
  with install scripts that required a repository path.

## Scope

Included: the `fedor init` command, its required checks, the warning about
running dispatchers, the three SDLC outcomes, adopting existing CI, the
person's refusal, the setup page for people and for agents, and the tests
that keep that page true.

Left out: installing Fedor onto a machine that does not have it yet
([One-command install](20261224-one-command-install.md)); changing
parameters of an instance that already exists; owned claims and a second
instance for the same repository.

## Design

The [fedor init](../decisions/20261224-fedor-init.md) decision is the
contract. This section is the work that implements it.

### When the command runs

`fedor init` runs after Fedor is on the machine. The person or the agent
opens the application checkout and runs:

```bash
fedor init
```

The command reads the working directory. It does not ask for `REPO`. The
directory must be a local checkout of a GitHub repository, with the same
rule as the installer: a slot worktree is not the operator's checkout, and
a git directory without a GitHub remote is not an application checkout.

If Fedor is not on the machine, `fedor init` is not available. The person
first runs the one install command.

When the one install command runs from an application checkout, it
installs Fedor and then runs `fedor init` for that checkout. When Fedor is
already installed, connecting another repository is `fedor init` alone.

### Required checks

`fedor init` runs these checks without skipping them:

| Check                                          | When it fails                                                                                                                             |
| ---------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| The directory is a GitHub application checkout | Stop and say to run the command from that checkout                                                                                        |
| `gh` is present and logged in                  | Stop and tell the person or agent to install `gh` and run `gh auth login`                                                                 |
| `gh` can write to this repository              | Stop and name the missing access                                                                                                          |
| A known harness is ready                       | If one is ready, use it. If several are ready, ask which. If none is ready, stop and tell the person or agent to install and log in first |

Known harnesses and readiness are the same as in
[One-command install](20261224-one-command-install.md): Cursor CLI, Claude
Code, Codex, and BB, each after a CLI trial run.

Login stays with the person. After the missing item is fixed, the same
`fedor init` is run again.

Each question has a flag, as
[CLI flags and help](20261224-cli-flags-and-help.md) requires:
`--harness`, `--config ready|from-repository|base|minimal|refuse`, and
`--ci` or `--no-ci`. When those flags answer the questions, `fedor init`
does not prompt. `--json` prints the shared result, including the offer
when a choice is still missing. A person at a terminal can answer the
same questions in the dialogue.

### Dispatchers already running

Before it creates anything, `fedor init` looks at dispatchers already
running on this machine.

- If this repository already has an instance, `fedor init` does not change
  its parameters and does not add a second instance. It warns, names the
  instance, and says that changing parameters is done with `fedor tune`.
- If other repositories already have running dispatchers, `fedor init`
  warns that those dispatchers are running, then continues connecting this
  repository.

The warning names the instances it found. It does not stop a first
connection of a repository that has no instance yet.

### SDLC configuration

`fedor init` then reads the checkout and the GitHub repository: `SDLC.md`,
`.fedor/`, labels, the default branch, existing documents, and the
repository's current GitHub settings that setup already knows how to map.

It chooses one of three outcomes:

1. **Ready configuration.** `SDLC.md` and `.fedor/` are present, valid, and
   agree with each other, and the names they use exist on GitHub. `fedor
   init` takes that configuration. It does not draft a replacement.
2. **Repository already set up well.** There is no ready Fedor
   configuration, but the repository already has a usable process: for
   example documents, labels, a default branch, or review rules. `fedor
   init` offers to create `SDLC.md` and `.fedor/` from what it found. The
   person confirms or asks for a change.
3. **Neither.** `fedor init` offers to set the repository up from scratch
   for the base process: the default `SDLC.md` and the matching default
   `.fedor/`.

The person can refuse the offered configuration. A refusal is recorded.
`fedor init` does not write files the person declined. If the person
refuses every offered configuration, `fedor init` stops without creating
an instance, unless the person explicitly chooses the existing minimal
path without labels and without CI.

Ready configuration is taken without rewriting it. Creating configuration
still goes through one setup pull request, as the instance decision
requires.

### CI

`fedor init` checks whether the repository already has CI that runs on
pull requests.

- If CI is present, `fedor init` takes it: the dispatcher CI block is
  turned on, and the workflow and job names are mapped from what already
  runs.
- If CI is absent, the CI block stays off. `fedor init` does not create a
  CI workflow unless the person later asks for one.

The person can refuse adopting CI together with a refused configuration.
A repository that already has CI and a ready configuration keeps that CI
unless the ready `.fedor/` already says otherwise.

When CI is taken, landing still follows the repository rules: with CI on,
automatic landing stays off until the repository turns it on.

### After those checks

The rest of instance creation stays in
[Settings layers and service setup](20261222-settings-layers-and-setup.md):
labels, project commands, the paused service, verification, and start.
`fedor init` is the command that begins that path. `fedor tune` continues
or changes an instance that already exists. `fedor tune check` still
prints the readiness report.

### The setup page

`docs/user/setup.md` is the page for connecting a repository. It shows
`fedor init`, the required checks, the warning about running dispatchers,
the three SDLC outcomes, CI adoption, and the person's right to refuse.

The page also contains an instruction block for an agent:

- Read this page. Prefer the raw Markdown address of the same file when
  the HTML page is noisy.
- If Fedor is not installed, follow the install page first.
- `cd` to the application checkout the person named. If the checkout is
  unclear, ask.
- Run `fedor init` from that checkout.
- If the command asks to set up `gh` or a harness, help the person do
  that, then run `fedor init` again.
- If the person already named the harness, pass `--harness`. If the
  command asks which harness to use, ask the person. Do not choose for
  them.
- If the person already chose the configuration or CI, pass `--config`
  and `--ci` or `--no-ci`.
- If the command warns that dispatchers are already running, tell the
  person. If they wanted to change parameters of an existing instance,
  use `fedor tune`, not `fedor init`.
- If the command offers to create configuration, show the offer to the
  person and pass back their answer with `--config`, including a refusal.
- Do not write `SDLC.md` or `.fedor/` by hand around `fedor init`.
- At the end, report whether the repository was connected, which
  configuration was taken or created, whether CI was adopted, and the next
  step from this page.

## Steps

- [ ] Add `fedor init` to the released CLI, scoped to the working
      directory's GitHub checkout.
- [ ] Add the required checks for checkout, `gh`, and harness, with the
      same selection rules as install.
- [ ] Detect running dispatchers, warn, and send parameter changes to
      `fedor tune`.
- [ ] Implement the three SDLC outcomes: take a ready configuration,
      offer to create one from the repository, or offer the base process.
- [ ] Record a refusal and stop without writing declined files.
- [ ] Detect existing CI and adopt it; leave the CI block off when CI is
      absent.
- [ ] Make the one-command installer call `fedor init` after installing
      Fedor from an application checkout.
- [ ] Write the person and agent instructions on `docs/user/setup.md`,
      and add `fedor init` to the command inventory.
- [ ] Add `--harness`, `--config`, `--ci`, and `--no-ci`, and skip the
      matching prompt when the flag is present.
- [ ] Add tests for the checks, the warning, the three SDLC outcomes, a
      refusal, CI present, CI absent, a second run against an existing
      instance, and a non-interactive run with those flags.

## Acceptance

- [ ] With Fedor already installed, `fedor init` from an application
      checkout starts connecting that repository.
- [ ] Without `gh`, without write access, or without a ready harness,
      `fedor init` stops and says what to set up first.
- [ ] With one ready harness, `fedor init` uses it and does not ask. With
      several, it asks, or uses `--harness` without asking. With none, it
      stops.
- [ ] `fedor init --harness <name> --config <choice> --ci` or `--no-ci`
      finishes without a prompt. Without those flags, a non-interactive
      run changes nothing and names the missing flag.
- [ ] If this repository already has a running dispatcher, `fedor init`
      warns, changes no parameters, and names `fedor tune`.
- [ ] If other dispatchers are running, `fedor init` warns and can still
      connect a repository that has no instance yet.
- [ ] A repository with a ready `SDLC.md` and `.fedor/` keeps that
      configuration.
- [ ] A repository that is already set up well, but has no Fedor
      configuration, is offered a configuration based on what it already
      has.
- [ ] A repository with neither is offered the base process.
- [ ] The person can refuse the offered configuration, and declined files
      are not written.
- [ ] If the repository already has CI, `fedor init` turns the CI block on
      and maps that CI. If it has no CI, the CI block stays off.
- [ ] An agent given the setup page address can run `fedor init --json`
      and finish after the person answers its questions.
- [ ] A person at a terminal can finish `fedor init` from the prompts
      alone.

## Progress

- 2026-12-24: Draft written from the operator's `fedor init` requirements.
  Work has not started. The plan stays `draft` until the operator
  approves it.
- 2026-12-24: The operator renamed the command that changes an existing
  instance from `fedor setup` to `fedor tune`.
- 2026-12-24: Each question `fedor init` asks also has a flag. The names
  are in [CLI flags and help](20261224-cli-flags-and-help.md). The plan
  stays `draft`.
- 2026-12-24: The operator approved the plan. The install command from an
  application checkout runs `fedor init`, and a refusal of every offered
  configuration stops without creating an instance unless the person
  chooses the minimal path. Work has not started.
- 2026-12-25: Cursor SDK is no longer a harness, so the exception for it is
  removed. The plan stays approved.

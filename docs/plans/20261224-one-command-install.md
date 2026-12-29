---
title: One-command install
summary: A person or an agent installs Fedor with one command; from an application checkout the same command then runs fedor init for that repository.
status: in_progress
updated: 2026-12-28
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
  - 20261223-cli-harness-adapters.md
  - 20261223-distribution-and-updates.md
decisions:
  - 20261223-minimal-self-contained-runtime.md
  - 20261223-one-command-and-strict-settings.md
  - 20261223-instance-identity-and-limits.md
  - 20261224-one-command-install.md
  - 20261224-fedor-init.md
  - 20261224-cli-flags-and-help.md
  - 20261224-cli-for-agents-and-people.md
  - 20261225-cursor-runs-only-through-its-cli.md
  - 20261225-every-install-requires-gh.md
  - 20261225-intel-macs-stay-supported.md
  - 20261228-installer-provides-the-command.md
---

# One-command install

## Goal

A person runs one command and gets Fedor on the machine. If that command
runs inside an application checkout, the same run then calls `fedor init`
for that application. An agent given only the install page address
does the same work correctly. Connecting a repository after Fedor is
already installed is [fedor init](20261224-fedor-init.md).

## Current state

Checked on 2026-12-24 by reading the documents and the current checkout.
Nothing was installed.

- User install is still the archive path in `docs/user/install.md`: download,
  verify, unpack, `fedor setup`.
- The previous checkout installed a service with install scripts that
  required `REPO` or `FEDOR_REPO_ROOT`. Those scripts did not inspect the
  working directory, `gh`, or a harness.
- There is no release, no platform archive, and no install script.
- [Distribution and updates](20261223-distribution-and-updates.md) still
  describes a person downloading, verifying, and unpacking the archive.
- [Settings layers and service setup](20261222-settings-layers-and-setup.md)
  starts repository setup after `fedor` is already on the machine, and
  treats missing `gh` or harness as items the setup skill helps to fix.
- Known harnesses in the plans are Cursor CLI, Claude Code, Codex, and BB.
  Readiness requires a CLI trial run.

## Scope

Included: the one-command installer, directory detection, `gh` and harness
checks, the handoff into global install or application setup, the install
page for people and for agents, and the tests that keep that page true.

Left out: bundling or updating `git`, `gh`, or a harness; Windows; a hosted
Fedor service; changing how setup writes `SDLC.md`, labels, or the instance
after the required checks pass. Those remain in the setup and distribution
plans.

## Design

The [one-command install](../decisions/20261224-one-command-install.md)
decision is the contract. This section is the work that implements it.

### The command

The install page publishes one command. The intended form is:

```bash
curl -fsSL https://github.com/hemantic/fedor-the-developer/releases/latest/download/install.sh | sh
```

`install.sh` is a release asset. It detects macOS or Linux and arm64 or
x64, checks that `gh` is present and logged in, downloads the matching
archive, verifies through `gh` the attestation from this repository's
workflow on `main`, unpacks it, and runs the bundled
installer. It does not call a runtime, a package manager, a package runner,
or a checkout of this repository. Failure to verify leaves no activated
version and no service.

The working directory of the person or the agent is the directory of the
call. The installer reads that directory. It does not ask for `REPO`.

Until releases exist, this path is unavailable. Development of the
dispatcher still uses a checkout and a local runtime.

### What counts as a repository

The directory of the call is an application checkout when all of these
are true:

- it is inside a git work tree;
- that work tree has a GitHub remote;
- the checkout is the operator's working copy of that repository, or a
  directory inside it.

The installer then uses the root of that checkout. It does not clone a
second copy. A slot worktree is not the operator's checkout: if the
command runs there, the installer uses the main checkout of the same
repository when it can find it, and otherwise treats the directory as not
an application checkout and says why.

A git directory with no GitHub remote is not an application checkout.
The installer then installs Fedor globally and says that repository setup
needs a GitHub checkout.

This repository, `fedor-the-developer`, is a GitHub checkout like any
other. Running the command there installs Fedor and offers dispatcher
setup for this repository.

### Two outcomes

**Global install.** Fedor is placed on the machine: starter, self-contained
version, skills, and `~/.fedor`. No instance is created. The installer
prints how to connect a repository later: open that checkout and run
`fedor init`.

**Application install.** The installer first makes sure Fedor is on the
machine, then runs `fedor init` for that checkout. If an instance for
that repository already exists on this machine, `fedor init` does not
add a second one. It warns and says that changing parameters is done
with `fedor tune`.

Running the command again is safe. A finished global install stays in
place. An unfinished application setup continues from where it stopped.

### The command in a shell

[The installer provides the command](../decisions/20261228-installer-provides-the-command.md).
The installer adds `~/.fedor/bin` to the `PATH` in the profile of the shell that
`SHELL` names: `.zshenv` for zsh; `.bashrc` and the first login file for bash; a
file in `conf.d` for fish; `.profile` for others. When `~/.local/bin` or `~/bin`
is on the `PATH` of the running terminal, it also puts a link there, so that this
terminal finds the command at once. Otherwise it prints the line for this
terminal, and prints it again after `fedor init`.

### Checks

The installer runs these checks without an agent.

| Check                                                 | Global install                                                                  | Application install                        |
| ----------------------------------------------------- | ------------------------------------------------------------------------------- | ------------------------------------------ |
| macOS or Linux, supported processor                   | Required                                                                        | Required                                   |
| HTTPS download, unpacking, `git`, writable `~/.fedor` | Required                                                                        | Required                                   |
| Release attestation, verified through `gh`            | Required                                                                        | Required                                   |
| `gh` present and logged in                            | Required. Install nothing, and tell how to install `gh` and run `gh auth login` | The same                                   |
| `gh` can write to this repository                     | Not applicable                                                                  | Required. Stop and name the missing access |
| Known harnesses                                       | Detect and report                                                               | Required, with the selection rules below   |

Known harnesses are Cursor CLI, Claude Code, Codex, and BB.

Harness selection on an application install:

1. Collect the known harnesses that are installed, logged in, and complete
   a short CLI trial run.
2. If that list has one entry, use it. Do not ask.
3. If it has several, ask which one to use. Do not pick silently.
4. If it is empty, stop and say which harnesses were looked for, and how
   to install and log in to one of them.

A global install does not ask which harness to use. It reports what it
found, so a later application setup already knows the machine.

Login to `gh` or to a harness stays with the person. The installer can
start `gh auth login` or the harness login command. It does not complete
a browser or device login by itself.

When a required check fails, the installer changes no repository files,
creates no instance, and prints the next action in ordinary language.
After the person fixes that item, the same one command is run again.

### After the required checks

After those checks the installer runs `fedor init`. That command owns
the warning about running dispatchers, the three SDLC outcomes, adopting
existing CI, and the person's refusal. The rest of instance creation
stays in the setup skill. This plan only decides when `fedor init`
begins, which checkout it uses, and which harness it starts with.

If exactly one harness was ready, setup uses it and does not ask again.
If the person already chose among several, setup keeps that choice.
The installer forwards flags to `fedor init`, including `--harness`,
`--config`, and `--json`, so a fully specified install does not prompt
and an agent can read the result. See
[CLI flags and help](20261224-cli-flags-and-help.md) and
[CLI for agents and people](../decisions/20261224-cli-for-agents-and-people.md).

### The install page

`docs/user/install.md` is the page whose address a person copies to an
agent. The page has two readers.

For a person it shows the one command, the directory rule, the `gh` and
harness checks, and what to do when a check stops.

For an agent it contains a complete instruction block:

- Read this page. Prefer the raw Markdown address of the same file when
  the HTML page is noisy.
- Do not install a runtime, a package manager, or a package runner. Do not clone this repository. Do not
  use a skill installer or an install script.
- If the person named an application, `cd` to that checkout. If the person
  only asked to install Fedor, run the command from the current directory.
  If it is unclear whether an application should be connected, ask.
- Run the one command from that directory. Do not replace it with a
  manual download unless the page says the one command is unavailable.
- If the installer asks to set up `gh`, help the person install it and
  log in, then run the same command again. Do not invent a token flow.
- If the installer asks to set up a harness, help the person install and
  log in to a supported one, then run the same command again.
- If the person already named the harness, pass `--harness` with the
  install command. If the installer asks which harness to use, ask the
  person and pass that choice back. Do not choose for them.
- If the person already chose the configuration or CI, pass `--config`
  and `--ci` or `--no-ci` the same way.
- Do not skip verification. Do not disable attestation.
- When login needs a browser or a device code, stop and let the person
  finish it.
- At the end, report whether the result was a global install or an
  application setup, and the next step from this page.

The same rules are installed with the skills, so an agent that already
has Fedor can also follow them. The page remains sufficient on its own:
an agent that has never seen this repository must be able to finish from
the page alone.

Stage 7 keeps a test that the documented command, the agent block, and
the stop messages exist on the released install path.

## Steps

- [x] Publish `install.sh` with each release, and make it download, verify,
      and unpack the platform archive.
- [x] Make the installer read the working directory and choose global
      install or application setup.
- [x] Add the `gh` check before anything is installed, and the stop that asks
      to install and log in.
- [x] Add detection of known harnesses, automatic use of a single ready
      harness, the question when several are ready, and the stop when none
      is ready.
- [x] After a successful application install, run `fedor init` for that
      checkout.
- [x] Write the person and agent instructions on `docs/user/install.md`,
      and install the same agent rules with the skills.
- [x] Add tests for directory detection, the two outcomes, the `gh` stop,
      the three harness cases, a failed attestation, and a second run.
- [x] Update `docs/user/`, `docs/architecture.md`, `README.md`, and the
      setup and distribution plans' first-run steps.
- [x] Make every new terminal find `fedor` by its name, and cover it with an
      end-to-end test that starts the shells of the machine.

## Acceptance

- [ ] On a clean macOS account and a clean Linux account, with no separate runtime,
      package manager, or package runner, and with `gh` logged in, the one
      command installs Fedor.
- [x] The same command run outside a GitHub checkout installs Fedor
      globally and creates no instance.
- [x] The same command run inside an application checkout installs Fedor
      if needed and then runs `fedor init` for that checkout.
- [x] Without `gh`, or with `gh` not logged in, nothing is installed from any
      directory, and the installer says to install `gh` and log in first.
- [x] Without a ready harness, a global install still finishes.
- [x] With one ready harness, application setup uses it and does not ask.
- [x] With several ready harnesses, application setup asks which one to
      use and does not continue without an answer. `--harness` answers
      that question without a prompt.
- [x] Flags given to the install command reach `fedor init`. A fully
      specified application install does not prompt.
- [x] With no ready harness, application setup does not start, and the
      installer says to install and log in to a supported harness first.
- [x] An archive that this repository's workflow did not build is refused,
      and no version is activated.
- [ ] An agent given only the install page address can finish a global
      install, and can finish an application install after the person
      completes any login the installer asked for.
- [ ] After the install, a new terminal on macOS and on Linux runs `fedor` by
      its name, without a manual step.
- [x] A second run does not create a second instance for the same
      repository on the same machine.

## Progress

- 2026-12-24: Draft written from the operator's install requirements.
  Work has not started. The plan stays `draft` until the operator
  approves it.
- 2026-12-24: The operator confirmed the install command, that a
  repository here is a local GitHub checkout, and that a missing `gh` or
  harness still allows the global install to finish. The operator
  approved the plan. Work has not started.
- 2026-12-24: Connecting a repository after Fedor is installed is now
  `fedor init`. The install command from an application checkout installs
  Fedor and then runs that command.
- 2026-12-24: The installer forwards CLI flags to `fedor init`, so a
  fully specified install does not prompt. The plan stays approved.
- 2026-12-25: Every install now requires `gh`, present and logged in, and
  verifies the attestation through it. This replaces the 2026-12-24 note
  that a missing `gh` still allows a global install. A missing harness still
  does. Cursor SDK is removed. The plan stays approved.
- 2026-12-27: Built and tested with a stand-in for GitHub, together with
  [Distribution and updates](20261223-distribution-and-updates.md). The script
  downloads through `gh`, so only the script itself needs `curl`. Wrong flags
  stop it before anything is installed. The trial run of a harness belongs to
  `fedor init`; the installer itself reports which harnesses are installed and
  logged in. Open until the first release: a clean macOS and a clean Linux
  account, and an agent that has only the address of the page.
- 2026-12-27: The script was tried in an Alpine container, with a stand-in for
  GitHub. A clean account and a real release stay open.
- 2026-12-27: The published command installed release 0.1.0 from an application
  checkout on a Mac that is not clean, and `fedor init` opened the setup pull
  request. Open: clean accounts on both systems, and an agent that has only the
  page.
- 2026-12-28: The operator ran the documented `fedor init` after an install and
  the shell did not find `fedor`. The installer now sets up the command itself.
  Tested on macOS with zsh, bash, and sh. Open: Linux, fish, and a published
  release with this change.

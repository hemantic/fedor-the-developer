---
name: fedor-the-developer
description: >-
  Local GitHub-issue dispatch and Ingress collectors for agent worktrees. Use when
  installing or operating fedor services, claiming issues labeled
  go, configuring dispatcher settings, or wiring harness-agnostic agent task
  loops in Cursor, BB, or Claude Code.
---

# Fedor the Developer

Local dispatcher: claim GitHub issues, open slots, run a harness session,
and sync phase labels. Ingress collectors turn outside problems
into issues.

The dispatcher coordinates on GitHub. It does not edit application code
itself. Code changes happen in a slot worktree through the configured harness.

Read [README.md](README.md) and [docs/architecture.md](docs/architecture.md)
for the system map.

## Install

Installation and setup for operators are on
[docs/user/install.md](docs/user/install.md) and
[docs/user/setup.md](docs/user/setup.md). This checkout builds
`dist/fedor`. That program connects a repository with `fedor init`,
changes an instance with `fedor tune`, reports readiness with
`fedor tune check`, shows `fedor status`, `fedor why`, and the local page of
`fedor dashboard`, runs the loop as a login service or with
`fedor daemon run`, controls it with `pause`, `resume`, `start`, `stop`,
`enable`, `disable`, and `remove`, passes a task to a chat and back with
`handoff` and `release`, resets retries with `fedor retry`, and merges
finished work on `fedor land`. The Ingress collectors run as a second
service of an instance (`fedor tune --sources`). The machine follows the
releases by itself (`fedor autoupdate`) or on `fedor update`. `install.sh`
installs a release with one command.

## Companion skills

| Skill              | When                                                      |
| ------------------ | --------------------------------------------------------- |
| `dispatch-loop`    | Operate the dispatch loop in this checkout                |
| `dispatcher-setup` | Connect a repository, check readiness, change an instance |
| `issue-worker`     | Work inside a claimed worktree / handoff                  |
| `blocked-recovery` | Look at tasks that stopped and let them go on             |
| `ingress-loop`     | Collect outside problems as issues                        |

`ci-gate` and `review-changes` belong to the target repo (`.agents/skills/`,
`.cursor/skills/`). They are not shipped from this repository.

## Configuration

Each setting has one owner:

1. product defaults in `defaults/`
2. `<repo>/SDLC.md` and `<repo>/.fedor/`
3. `~/.fedor/<instance>/settings/` and `secrets.env`

The dispatcher reads no settings from the environment. Details:
[docs/configuration.md](docs/configuration.md).

## Adapters

- **GitHub:** `gh` CLI (`ghCommand` in instance `settings/harness.json`)
- **Harness:** `cursor-cli`, `claude-code`, `codex`, or `bb`, chosen in
  instance `settings/harness.json`

The adapter is a property of the running dispatcher instance. Cursor is
reached only through Cursor CLI.

## Repo rules

Agents changing this dispatcher follow [AGENTS.md](AGENTS.md).
Slot agents in a target repository read that repository's `AGENTS.md` (and
paths in `.fedor/project.json` `agentsFiles`) when present; otherwise they
use `defaults/prompts/base-agents.md`.

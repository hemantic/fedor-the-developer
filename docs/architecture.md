# Dispatcher architecture

This document describes how the dispatcher works with each part of
application development, and how that work is configured.

## Parts of the system

### GitHub repository

The repository is the shared board for one application. It holds the git
remote, issues, pull requests, CI runs, commit statuses, labels, and comments.

Dispatchers and human developers coordinate there:

- An issue is the usual unit of requested work.
- Labels mark readiness, phase, and operator decisions (`go`, `plan-required`,
  `approved`, `land`, `needs-input`, `blocked`, and the numbered phase labels).
- A pull request carries the implementation and links back with `Fixes #<n>`.
- CI is the gate the dispatcher waits on before review and land.
- Comments carry operator instructions, `/approve`, `/land`, `/retry`, and
  dispatcher status.

Several dispatchers may watch the same repository. They share this GitHub
state. Each dispatcher still has its own process, settings, slots, and local
state directory.

The dispatcher talks to GitHub through the configured GitHub adapter, today
the `gh` CLI.

### Project tree

The project tree is the application checkout: source, tests, docs, and the
instructions stored with that code (`AGENTS.md`, project skills, Make targets,
and so on).

The dispatcher does not treat that tree as its own workspace:

- It resolves the main checkout path (`FEDOR_REPO_ROOT`).
- It creates a slot worktree from that repository.
- It passes issue text, SDLC excerpts, and project instruction paths into the
  harness prompt.
- The harness session reads files, edits files, runs project commands, and
  writes `.dispatch/outcome.json`.

The one install command reads the directory from which it was run. From a
GitHub application checkout it installs Fedor and then runs `fedor init` for
that application. From any other directory it only installs Fedor on the
machine. After Fedor is installed, `fedor init` connects a repository: it
checks `gh`, the harness, and the checkout, warns when dispatchers are
already running, takes a ready SDLC configuration and existing CI when they
are present, and lets the person refuse a new configuration. Changing
parameters of an existing instance is `fedor tune`. Install and `fedor init`
do not rewrite the consumer repository except through the setup pull
request. A repository may still carry an optional `.fedor/` overlay with
SDLC and Ingress settings.

### SDLC

SDLC is the repository's working agreement: which tickets to watch, how to
move them, how pull requests transfer work, how CI is named, how conflicts
are handled, and which project commands prepare a worktree.

The dispatcher loads that agreement from merged config
(`state-machine.json`, `labels.json`, `ship-gate.json`, `prompts.json`) and
from files named in `prompts.agentsFiles`.

From those rules it:

- decides which issues are ready to claim
- opens a slot and chooses plan vs implement
- advances phase labels as the pull request and CI move
- starts a fresh side session for a CI failure, prepush failure, or
  conflict, and continues the slot's primary session for everything else
  ([Primary and side sessions in a slot](decisions/20261224-primary-and-side-sessions-in-a-slot.md))
- parks the slot when the operator must answer
- lands through the merge queue when the repository uses that path

Default labels and the phase machine live in `defaults/state-machine.json`.
A repository overlay replaces the knobs that differ for that application.

### Harness

A harness is the wrapper through which an LLM works with code. Cursor, BB,
Claude Code, Coder, and similar tools are harnesses.

The dispatcher owns adapters, not the harness itself:

| Adapter kind | Harness                                                                                        |
| ------------ | ---------------------------------------------------------------------------------------------- |
| `cursor-sdk` | Cursor agent SDK                                                                               |
| `cursor-cli` | Cursor CLI (`agent`)                                                                           |
| `bb`         | BB, with `adapters.agent.bb.provider` selecting the model backend such as Codex or Claude Code |

The adapter is chosen in dispatcher settings for that process
(`adapters.json`, often via `FEDOR_CONFIG_DIR` or `<repo>/.fedor/`). It is
not discovered from files the slot agent edits as product code.

The dispatcher creates the git worktree. The harness attaches to that
directory. For BB, the thread uses `--environment <worktree>` so BB does not
own or delete the worktree.

A running service keeps one adapter kind. Changing harness means changing
process settings and restarting or reinstalling the service.

### MCP and harness tools

MCP servers and other harness tools are how a session reaches systems outside
the worktree: GitHub, Sentry, Grafana, Aikido, browsers, and project-specific
servers.

Two callers use them:

- The slot agent, inside the harness, while implementing or investigating.
- Ingress collectors in the intake daemon, which call named MCP servers
  (`sentry`, `grafana`, `aikido`) with the scope from dispatcher settings.

Collectors treat remote payloads as untrusted input. They do not store
long-lived API tokens in the repository. Optional REST tokens are a fallback
when the MCP server is not configured.

### Ingress

Ingress is the set of rules that turn outside signals into work the
dispatcher can claim. This repository implements Ingress in `@fedor/intake`.

Default Ingress is GitHub issues labeled for dispatch. Additional collectors
are enabled per dispatcher:

| Collector                | Typical signal                           | Result                                                 |
| ------------------------ | ---------------------------------------- | ------------------------------------------------------ |
| GitHub issues            | Operator or another tool opened a ticket | Dispatch claims `go`                                   |
| Sentry                   | Unresolved production errors             | Issue with `source:sentry`                             |
| Grafana                  | Firing alerts in scope for this app      | App alerts can take `go`; infra alerts wait for review |
| Aikido                   | Open critical/high findings for the repo | Review issue                                           |
| Quality                  | Baseline growth or red Quality on main   | Intake issue                                           |
| Dependabot / `ship:auto` | Qualifying pull requests                 | Ship gate may enqueue land                             |

A plugin Ingress source should end as GitHub work the SDLC already
understands: an issue, a label, or a pull request. The dispatcher then uses
the same slot path.

Collectors that need remote APIs go through harness MCP tools. Scope
(Sentry org and project, Grafana app labels, Aikido repo name) comes from
`intake.json` for that dispatcher, not from dispatcher source code.

### Dispatcher settings

Settings are the unique parameter set for one service. They answer:

- which checkout (`FEDOR_REPO_ROOT`)
- which SDLC overlay (`FEDOR_CONFIG_DIR` or `<repo>/.fedor/`)
- which harness adapter
- which Ingress collectors and their scope
- capacity, models, timeouts, service labels, worktree home

Merge order:

1. Skill defaults in `defaults/`
2. Overlay from `FEDOR_CONFIG_DIR` or `<repo>/.fedor/` (overlay wins)

Environment variables override selected knobs (`DISPATCH_MAX_IN_FLIGHT`,
`DISPATCH_MODEL`, `CURSOR_API_KEY`, and others listed in
`skills/dispatch-loop`).

Settings that identify the process — repository path, config directory,
harness adapter — belong to the service environment. They stay outside the
project tree the slot agent edits.

### Dispatcher service

The service is a long-lived process: launchd on macOS, systemd `--user` on
Linux, or `daemon run` in the foreground.

On heartbeat (`tickIntervalMs`, default 60s for dispatch) it:

1. Takes the process lock.
2. Observes GitHub, CI, worktrees, and harness runs.
3. Runs `decide` for each slot and performs the chosen actions.
4. Claims new `go` issues while capacity remains.
5. Periodically self-heals and, on the improve schedule, proposes process
   fixes.

Intake is a companion service with its own heartbeat. One repository usually
runs one dispatch service and one intake service. Service labels are derived
from the checkout directory so two repositories on one machine do not share a
unit.

The service starts from this dispatcher repository. It does not invoke a
`scripts/dispatch` copy inside the target.

### Slot

A slot is the unit of work for one issue. It usually owns:

- a git worktree and branch `<issue>-<slug>`
- `.dispatch/slot.json` (phase, owner, agent ids)
- a harness session
- inbox, briefing, and `outcome.json` files

Capacity counts slots in `provisioning`, `plan`, `implement`, `publishing`,
and `awaiting_ci`. Chat handoff, review, landing, `needs_input`, `blocked`,
and `awaiting_approve` do not occupy a capacity slot.

The harness session implements. The dispatcher publishes, watches CI, and
moves labels. A person can take the slot in chat (`handoff`) and later
release it back to the harness.

Worktrees live under `~/.fedor/worktrees/<app>/` by default, or
`~/.cursor/worktrees/<app>/` when `worktreesBase` is `cursor`.
`FEDOR_WORKTREES_BASE` overrides the home.

### Machine

The machine is the host OS and filesystem that runs dispatcher processes.

One machine can run many dispatchers for different repositories. Each needs:

- its own `FEDOR_REPO_ROOT`
- its own service label
- its own worktree home and state directory
- credentials for GitHub and the chosen harness

Each instance rewrites `~/.fedor/<instance>/metrics/current.prom` in
Prometheus text format and copies it to
`~/.fedor/machine/metrics/<instance>.prom`. Fedor does not run Prometheus
or ship a dashboard. The operator collects those files. The names and
meanings are on [metrics](user/metrics.md).

Two dispatchers on one machine must not share a worktree registry for the
same checkout unless the operator has stopped the other service. Two
machines can run dispatchers against the same GitHub repository; GitHub
labels and pull requests are the shared coordination state.

## How a piece of work moves

1. Ingress or a person creates a GitHub issue.
2. The issue becomes ready (`go`, or an explicit start).
3. A dispatcher with free capacity claims it and opens a slot.
4. The harness session works in the slot worktree.
5. `outcome.json` asks the dispatcher to publish, wait, or park.
6. CI, review, and land follow the repository SDLC.
7. After land, the next tick marks the issue ready and removes the worktree.

The dispatcher keeps this loop running. People still decide product
questions, approve plans when required, and land work when the SDLC asks
for a human.

## Related docs

- [user/README.md](user/README.md) — user documentation for operators and teams
- [configuration.md](configuration.md) — fragments, profiles, environment
- [decisions/](decisions/README.md) — choices that direct later work
- [plans/](plans/README.md) — planned and running changes to the dispatcher
- [../README.md](../README.md) — install and run
- [../AGENTS.md](../AGENTS.md) — instructions for agents changing this dispatcher
- [../packages/dispatch/README.md](../packages/dispatch/README.md)
- [../packages/intake/README.md](../packages/intake/README.md)

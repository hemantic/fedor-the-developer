# fedor-the-developer

Local dispatcher for agent-driven application work. One long-lived service
watches a GitHub repository, takes work from configured Ingress sources, and
runs each task in a slot through a harness. The dispatcher coordinates; the
harness is what reads and edits code.

User documentation for operators and small teams:
[docs/user/README.md](docs/user/README.md). Those pages describe the program of
this checkout.

## How application work is split

Application development has several distinct parts. The dispatcher treats each
part as a separate surface and talks to it in a specific way.

| Part                  | What it is                                                                                | How the dispatcher uses it                                                                                                                                     |
| --------------------- | ----------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GitHub repository     | Code remote, issues, pull requests, CI, statuses, comments                                | Coordination surface. Dispatchers and people move work with labels, comments, PRs, and CI results.                                                             |
| Project tree          | Code, docs, and project instructions in the checkout                                      | Context for a slot. The dispatcher never edits this tree itself. It asks the harness to load context and change files.                                         |
| SDLC                  | How this repository accepts, moves, reviews, and lands work                               | Rules the dispatcher uses to open slots, change phases, and hand work through pull requests.                                                                   |
| Harness               | Wrapper through which an LLM works with code: Cursor, BB, Claude Code, Coder, and similar | Execution surface. Adapters live in this dispatcher checkout. The adapter for a running service is chosen outside the project tree.                            |
| MCP and harness tools | Servers and tools available inside the harness                                            | How a slot, and Ingress collectors, reach GitHub, Sentry, Grafana, Aikido, and other systems.                                                                  |
| Ingress               | Rules for accepting new work                                                              | Default source is GitHub issues. Plugins can add pull requests, monitor alerts, Sentry, Aikido, and other feeds. Collectors run through the harness MCP tools. |
| Dispatcher settings   | The unique parameter set for one service                                                  | Which repository, which Ingress sources, which harness adapter, which SDLC knobs.                                                                              |
| Dispatcher service    | Long-lived process                                                                        | Wakes on heartbeat, decides what to take, handles problems, starts work sessions.                                                                              |
| Slot                  | Unit of work for one task                                                                 | Usually one git worktree, one issue, one harness session.                                                                                                      |
| Machine               | Host OS and filesystem                                                                    | One machine can run many dispatchers, each bound to its own repository.                                                                                        |

Several dispatchers can work on the same application in the same repository
under the same SDLC. They may share a machine or run on different machines.
Each dispatcher process chooses its harness adapters and Ingress sources.

The dispatcher does not replace the repository, the SDLC, or the harness. It
keeps those parts in motion.

## Runtime shape

```text
machine
  dispatcher service  (heartbeat)
    settings: repo + SDLC overlay + harness adapter + Ingress
    GitHub: issues, PRs, CI, comments
    Ingress collectors → new issues
    slots
      worktree of the project tree
      harness session
        LLM + MCP tools
```

When the dispatcher loop runs, on each heartbeat the service:

1. Reads `SDLC.md` and `.fedor/` from the base branch. When that pair
   changes, the last matched pair stays active until the script check and
   the agent comparison agree. The heartbeat does not wait for that
   comparison. When the pair no longer matches, the service may open a
   pull request that updates `.fedor/` only.
2. Reads GitHub and local slot state.
3. Claims ready issues, provisions a worktree, and starts a harness session.
   A claim is a record under `refs/fedor/` in the repository, and it names
   one instance.
4. Publishes finished work, waits for CI when that block is on, and parks a
   slot when a person is needed. A failed CI run gives the slot the run id,
   failed check names, and failed logs.
5. Stops claiming when a configured label is missing, and writes that notice
   to the instance log.

With CI on, finished work is a draft until its checks pass, and until the
separate review is clear when that block is on. A person then asks to merge
with `fedor land`, `/land`, or the `land` label, and the service merges the
exact commit that passed. With CI off, a person merges on GitHub. Ingress
collectors open issues about problems in Sentry, Grafana, and Aikido, and about
a broken base branch.

Details: [docs/architecture.md](docs/architecture.md),
[docs/configuration.md](docs/configuration.md).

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

Install the newest release. From the main checkout of an application, the same
command then connects that repository:

```bash
curl -fsSL https://github.com/hemantic/fedor-the-developer/releases/latest/download/install.sh | sh
```

To run a build of this checkout instead:

```bash
make build
cd ../example-app
/path/to/fedor-the-developer/dist/fedor init
```

## Run a dispatcher

The installed service watches one target repository. Settings live in files
only. The dispatcher reads no settings and no keys from the environment.
Unknown or misplaced settings are errors, and the message names the closest
known name.

Each instance is named `<repo>-<hash>` and keeps its files under
`~/.fedor/<instance>/`. Two repositories with the same directory name can
run side by side. Several instances may serve one repository, on one machine
or on several. `fedor init --take-labels docs` adds another one.

## Configuration layers

| Layer               | Path                   |
| ------------------- | ---------------------- |
| Product defaults    | `defaults/`            |
| Process description | `<repo>/SDLC.md`       |
| Repository settings | `<repo>/.fedor/`       |
| Instance settings   | `~/.fedor/<instance>/` |

`.fedor/process.json` is `SDLC.md` compiled for the algorithm.
`.fedor/project.json` holds project commands. `.fedor/ingress.json` holds
Ingress addresses and thresholds. Instance `settings/service.json`,
`settings/harness.json`, and `settings/ingress.json` hold one service's
limits, harness, and collector switches. Keys live in `secrets.env`.

Copy starter files from `templates/`. CI is off by default. The default
label roles are `go`, `plan-required`, `approved`, `land`, `1. claimed`,
`2. plan`, `3. review`, `needs-input`, and `blocked`.

## Skills

Root `SKILL.md` plus `skills/dispatch-loop`, `issue-worker`, `ingress-loop`,
`blocked-recovery`.
These are for the operator. Project process skills such as `ci-gate` and
`review-changes` stay in the target repository. The dispatcher does not copy
them into a worktree.

Agents working on this dispatcher follow [AGENTS.md](AGENTS.md). Agents
working inside a target slot follow that repository's `AGENTS.md`, or
`defaults/prompts/base-agents.md` when the target has none.

## Development

The operator chose the stack on 2026-12-25. Plans and decisions stay free of
tool names; this section is where they are named.

| Part               | Choice                                                                      |
| ------------------ | --------------------------------------------------------------------------- |
| Language           | Go 1.27, standard library first                                             |
| Outside programs   | `gh`, `git`, and the harness, started as processes                          |
| Machine locks      | `flock` on files under `~/.fedor`                                           |
| Release            | One executable per platform: macOS and Linux, arm64 and x64                 |
| Terminal           | `golang.org/x/term` for the text dashboard, `golang.org/x/sys` in its tests |
| Linter             | `golangci-lint`: complexity at most 15, and every state handled             |
| Formatter          | `dprint` for every language here                                            |
| Tests and coverage | `go test`, with a statement coverage baseline in CI                         |
| Dashboard page     | TypeScript without a framework, built by `esbuild` through `go tool`        |
| Dashboard gates    | Node 22: `tsc`, ESLint, `node --test`, Playwright with axe                  |
| Model traces       | `quint-connect-go`, to be tried on `spec/quint/claims.qnt` first            |
| Model checks       | Quint 0.35.1, and Java 21 for `quint verify`                                |

Go fits because every harness is an outside program, Intel Macs stay
supported after 2028, and the operating system releases a lock when its
process dies.

Pinned development tools: Go 1.27.5, `dprint` 0.67.2, `golangci-lint` 2.16.0,
and `gofumpt` 0.12.0. `dprint` uses `gofumpt` to format Go.

```bash
make hooks   # tracked pre-commit hook for this checkout
make ci      # format, lint, build, unit tests, e2e, coverage
make build   # writes dist/fedor
make dashboard # every gate of the page; needs Node and a browser
make model   # formal model; run it after a change to spec/quint/
```

`make hooks` sets `core.hooksPath` in this checkout only. The hook runs
format check, lint, build, and unit tests. Coverage and end-to-end tests stay
in CI. The formal model is not checked in CI, so run `make model` by hand.

Building needs no Node: `esbuild` is a tool in `go.mod`. Only the gates of the
page do. They run in their own CI job. Their rules are in
[dashboard/AGENTS.md](dashboard/AGENTS.md).

## Non-goals

- Does not modify consumer repositories automatically.
- Does not edit application code except through a harness session in a slot.

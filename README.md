# fedor-the-developer

Local dispatcher for agent-driven application work. One long-lived service
watches a GitHub repository, takes work from configured Ingress sources, and
runs each task in a slot through a harness. The dispatcher coordinates; the
harness is what reads and edits code.

User documentation for operators and small teams:
[docs/user/README.md](docs/user/README.md). Those pages describe the product
specified by accepted decisions and approved plans.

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

On each tick the service:

1. Reads GitHub and local slot state.
2. Collects Ingress signals and opens or updates issues when configured.
3. Claims ready issues, provisions a worktree, and starts a harness session.
4. Publishes finished work, waits for CI, reviews, and lands through the
   repository merge path.
5. Parks a slot when it needs a person, a retry budget is spent, or setup failed.

Details: [docs/architecture.md](docs/architecture.md),
[docs/configuration.md](docs/configuration.md).

## Install

Install and connect a repository with the product commands on
[docs/user/install.md](docs/user/install.md) and
[docs/user/setup.md](docs/user/setup.md). This checkout currently holds the
documents, defaults, skills, and Quint specs. It does not ship a runnable
dispatcher.

## Run a dispatcher

The installed service watches one target repository. Settings come from
skill defaults, an optional profile under `templates/examples/<name>`, or
`<repo>/.fedor/`. `FEDOR_CONFIG_DIR` from the launch environment wins over
`<repo>/.fedor/`. The target repository is not modified by install.

Each instance gets its own service labels: `com.<app>.dispatch`,
`com.<app>.intake`, and `com.<app>.dispatch-improve`, where `<app>` is the
checkout directory name.

## Configuration layers

| Layer          | Path                                                |
| -------------- | --------------------------------------------------- |
| Skill defaults | `defaults/*.json`                                   |
| Named profile  | `templates/examples/<name>/` via `FEDOR_CONFIG_DIR` |
| Repo overlay   | `<repo>/.fedor/*.json`                              |

Copy starter overlays from `templates/.fedor/`. A fuller example lives in
`templates/examples/example/`. `templates/examples/lampa-classes/` shows a
Cursor CLI harness adapter.

Key knobs: SDLC labels, timeouts, CI gate, project commands, harness adapter
(`cursor-sdk` / `cursor-cli` / `bb`), Ingress collectors, ship-gate paths.
For BB, copy `templates/.fedor/adapters.bb.json` into the process config and
set `adapters.agent.bb.provider` (for example `codex` or `claude-code`).

## Skills

Root `SKILL.md` plus `skills/dispatch-loop`, `issue-worker`, `intake-loop`.
These are for the operator. Project process skills such as `ci-gate` and
`review-changes` stay in the target repository. The dispatcher does not copy
them into a worktree.

Agents working on this dispatcher follow [AGENTS.md](AGENTS.md). Agents
working inside a target slot follow that repository's `AGENTS.md`, or
`defaults/prompts/base-agents.md` when the target has none.

## Non-goals

- Does not modify consumer repositories automatically.
- Does not edit application code except through a harness session in a slot.

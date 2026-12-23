---
name: fedor-the-developer
description: >-
  Local GitHub-issue dispatch and Ingress intake for agent worktrees. Use when
  installing or operating fedor dispatch/intake daemons, claiming issues labeled
  go, configuring dispatcher settings, or wiring harness-agnostic agent task
  loops in Cursor, BB, or Claude Code.
---

# Fedor the Developer

Local dispatcher: claim GitHub issues, open slots, run a harness session,
sync phase labels, and optionally open tickets from Ingress collectors plus
auto-ship gated pull requests.

The dispatcher coordinates on GitHub. It does not edit application code
itself. Code changes happen in a slot worktree through the configured harness.

Read [README.md](README.md) and [docs/architecture.md](docs/architecture.md)
for the system map.

## Install

```bash
# Skills CLI (Cursor + Claude Code)
npx skills add <owner>/fedor-the-developer -a cursor -a claude-code

# Or Microsoft APM
apm install
```

From this repo (development):

```bash
npm install
node packages/dispatch/cli.js status
node packages/intake/cli.js status
```

Point at a target checkout with `FEDOR_REPO_ROOT=/path/to/repo` when needed.

## Companion skills

| Skill           | When                                              |
| --------------- | ------------------------------------------------- |
| `dispatch-loop` | Install/operate the dispatch daemon               |
| `issue-worker`  | Work inside a claimed worktree / handoff          |
| `intake-loop`   | Ingress signals → issues, ship gate, deploy train |

`ci-gate` and `review-changes` belong to the target repo (`.agents/skills/`,
`.cursor/skills/`). They are not shipped from this package.

## Configuration

Merge order (overlay wins):

1. skill `defaults/<name>.json`
2. `FEDOR_CONFIG_DIR/<name>.json` or `<repo>/.fedor/<name>.json`

Fragments: `state-machine.json`, `adapters.json`, `intake.json`, `ship-gate.json`, `prompts.json`, `labels.json`.

See `templates/` for a starter `.fedor/` overlay and `templates/examples/example/`
for a complete profile. Details: [docs/configuration.md](docs/configuration.md).

## Adapters

- **GitHub:** `gh` CLI (`adapters.github.command`, or `FEDOR_GH_COMMAND`)
- **Harness:** `cursor-sdk` (default, needs `CURSOR_API_KEY`), `cursor-cli` (`adapters.agent.command` / `FEDOR_AGENT_COMMAND`), or `bb` ([getbb.app](https://getbb.app); set `adapters.agent.bb.provider`, optional `FEDOR_BB_COMMAND`)

The adapter is a property of the running dispatcher service.

## Repo rules

Agents changing this dispatcher follow [AGENTS.md](AGENTS.md).
Slot agents in a target repository read that repository's `AGENTS.md` (and
paths in `prompts.agentsFiles`) when present; otherwise they use
`defaults/prompts/base-agents.md`.

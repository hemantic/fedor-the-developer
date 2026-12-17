---
name: fedor-the-developer
description: >-
  Local GitHub-issue dispatch and signal intake for agent worktrees. Use when
  installing or operating fedor dispatch/intake daemons, claiming issues labeled
  go, configuring .fedor JSON overlays, or wiring harness-agnostic agent task
  loops in Cursor or Claude Code.
---

# Fedor the Developer

Harness-agnostic control plane: claim GitHub issues, provision worktrees, run
agents (Cursor SDK or CLI), sync phase labels, and optionally open tickets from
pluggable Sentry/Grafana/Aikido/Dependabot modules plus auto-ship gated PRs.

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

| Skill           | When                                      |
| --------------- | ----------------------------------------- |
| `dispatch-loop` | Install/operate the dispatch daemon       |
| `issue-worker`  | Work inside a claimed worktree / handoff  |
| `intake-loop`   | Signals → issues, ship gate, deploy train |

`ci-gate` and `review-changes` belong to the target repo (`.agents/skills/`,
`.cursor/skills/`). They are not shipped from this package.

## Configuration

Merge order (repo wins):

1. `<repo>/.fedor/<name>.json`
2. skill `defaults/<name>.json`

Fragments: `state-machine.json`, `adapters.json`, `intake.json`, `ship-gate.json`, `prompts.json`, `labels.json`.

See `templates/` for a starter `.fedor/` overlay and a Zetique-shaped example.

## Adapters

- **GitHub:** `gh` CLI (`adapters.github.command`, or `FEDOR_GH_COMMAND`)
- **Agent:** `cursor-sdk` (default, needs `CURSOR_API_KEY`), `cursor-cli` (`adapters.agent.command` / `FEDOR_AGENT_COMMAND`), `bb` ([getbb.app](https://getbb.app); set `adapters.agent.bb.provider`, optional `FEDOR_BB_COMMAND`), or `claude-code` (local `claude -p`; copy `templates/.fedor/adapters.claude.json`, optional `FEDOR_CLAUDE_COMMAND`). Claude Code does not use `CURSOR_API_KEY` or Cursor model ids.

## Repo rules

Agents read `AGENTS.md` (and paths in `prompts.agentsFiles`) when present; otherwise they use `defaults/prompts/base-agents.md`.

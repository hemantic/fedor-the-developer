# fedor-the-developer

Harness-agnostic GitHub issue **dispatch** + signal **intake** for local agent
worktrees. Extracted from the Zetique CRM control plane; usable from Cursor,
Claude Code, and other agentskills-compatible harnesses.

## What it does

- **Dispatch:** claim issues labeled `go`, provision git worktrees, run agents
  (Cursor SDK, BB, or Claude Code), publish, wait for CI, Codex review, and land through a
  merge queue. Includes metrics, self-heal, and a daily improve job.
- **Intake:** Pluggable Sentry/Grafana/Aikido/Dependabot modules → issues;
  quality signals; `ship:auto` enqueue; optional deploy train. Auth for
  Sentry/Grafana/Aikido is the harness MCP server config.

## Install

```bash
# Skills CLI
npx skills add <owner>/fedor-the-developer -a cursor -a claude-code

# Microsoft APM (this repo has apm.yml)
apm install
```

Development checkout:

```bash
npm install
npm test
npm run typecheck
npm run lint
```

## CLI

The dispatcher process starts in this repo. `REPO` is the checkout it operates
on. `PROFILE` selects `templates/examples/<name>` (default `zetique`) so the
target repo does not need a `.fedor/` directory.

```bash
npm install
# macOS: launchd. Linux: systemd --user. Does not stop a daemon installed from the target repo.
make dispatch-install REPO=/path/to/zetique-crm
make dispatch-status REPO=/path/to/zetique-crm
make dispatch-fleet                                  # every dispatcher on this machine
make dispatch-dashboard                              # live web view, http://127.0.0.1:4317
make dispatch-foreground REPO=/path/to/zetique-crm   # no service manager
make dispatch-uninstall REPO=/path/to/zetique-crm
```

Another target is the same command with `PROFILE=<name>` and a sibling of
`templates/examples/zetique`. A checkout can also carry its own
`<repo>/.fedor/` overlay; `FEDOR_CONFIG_DIR` from the launch script wins.

```bash
node packages/dispatch/cli.js land <issue>
node packages/intake/cli.js daemon install
```

## Configuration

| Layer          | Path                   |
| -------------- | ---------------------- |
| Skill defaults | `defaults/*.json`      |
| Repo overlay   | `<repo>/.fedor/*.json` |

Copy starter overlays from `templates/.fedor/`. A Zetique-shaped example lives in
`templates/examples/zetique/`.

Key knobs: state-machine labels/timeouts/CI gate/`provisionCommand`, adapters
(`gh` path, `cursor-sdk` / `cursor-cli` / `bb` / `claude-code`), intake collectors,
ship-gate paths. For BB, copy `templates/.fedor/adapters.bb.json` into
`<repo>/.fedor/adapters.json` and set `adapters.agent.bb.provider` (for example
`codex` or `claude-code`). For Claude Code itself, copy
`templates/.fedor/adapters.claude.json` (`kind: claude-code`). That path does
not use `CURSOR_API_KEY`; auth is the `claude` CLI.

## Packages

| Package           | Role                              |
| ----------------- | --------------------------------- |
| `@fedor/core`     | Config merge, paths, lock         |
| `@fedor/dispatch` | Daemon, decide, provision, agents |
| `@fedor/intake`   | Signals, ship, deploy             |

## Skills

Root `SKILL.md` plus `skills/dispatch-loop`, `issue-worker`, `intake-loop`.
These are for the operator (install into Cursor or Claude with `npx skills`).
Project process skills such as `ci-gate` and `review-changes` stay in the
target repo. The dispatcher does not copy them into a worktree.

## Non-goals (v0.1)

- Does not modify consumer repos (including zetique-crm) automatically.
- No npm publish required — Git + APM / `npx skills` is enough.

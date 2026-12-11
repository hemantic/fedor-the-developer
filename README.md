# fedor-the-developer

Harness-agnostic GitHub issue **dispatch** + signal **intake** for local agent
worktrees. Extracted from the Zetique CRM control plane; usable from Cursor,
Claude Code, and other agentskills-compatible harnesses.

## What it does

- **Dispatch:** claim issues labeled `go`, provision git worktrees, run Cursor
  SDK agents, publish, wait for CI, Codex review, and land through a merge
  queue. Includes metrics, self-heal, and a daily improve job.
- **Intake:** Sentry/Grafana/quality signals → issues; `ship:auto` enqueues
  land; Dependabot; optional deploy train.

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

```bash
export FEDOR_REPO_ROOT=/path/to/your/repo   # optional if cwd is the repo
node packages/dispatch/cli.js daemon install
node packages/dispatch/cli.js status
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
(`gh` path, `cursor-sdk` vs `cursor-cli`), intake collectors, ship-gate paths.

## Packages

| Package           | Role                              |
| ----------------- | --------------------------------- |
| `@fedor/core`     | Config merge, paths, lock         |
| `@fedor/dispatch` | Daemon, decide, provision, agents |
| `@fedor/intake`   | Signals, ship, deploy             |

## Skills

Root `SKILL.md` plus `skills/dispatch-loop`, `issue-worker`, `intake-loop`,
`ci-gate`, `review-changes`.

## Non-goals (v0.1)

- Does not modify consumer repos (including zetique-crm) automatically.
- No npm publish required — Git + APM / `npx skills` is enough.

# Dispatcher configuration

Settings bind one dispatcher service to one repository, one SDLC overlay, one
harness adapter, and a set of Ingress collectors.

## Process identity

Set these in the service environment, outside the project tree:

| Variable               | Role                                                   |
| ---------------------- | ------------------------------------------------------ |
| `FEDOR_REPO_ROOT`      | Target checkout the dispatcher watches                 |
| `FEDOR_CONFIG_DIR`     | Optional profile directory. Wins over `<repo>/.fedor/` |
| `FEDOR_WORKTREES_BASE` | Absolute override for the worktree home                |
| `CURSOR_API_KEY`       | Cursor SDK harness                                     |
| `FEDOR_AGENT_COMMAND`  | Cursor CLI binary                                      |
| `FEDOR_BB_COMMAND`     | BB binary                                              |
| `FEDOR_GH_COMMAND`     | GitHub CLI binary                                      |

`make dispatch-install REPO=... PROFILE=...` writes `FEDOR_REPO_ROOT` and,
when `PROFILE` is set, `FEDOR_CONFIG_DIR` into the launchd or systemd unit.

## Config fragments

Each fragment is a JSON file. Missing overlay keys keep the skill default.

| File                 | Part of the system                                                                      |
| -------------------- | --------------------------------------------------------------------------------------- |
| `state-machine.json` | SDLC phases, capacity, CI gate, project commands, worktree home, dispatch service label |
| `labels.json`        | SDLC label names                                                                        |
| `adapters.json`      | GitHub adapter and harness adapter                                                      |
| `intake.json`        | Ingress collectors, scope, intake service label, optional deploy train                  |
| `ship-gate.json`     | Which pull requests may auto-land                                                       |
| `prompts.json`       | Which project instruction files a slot agent must read                                  |

Starter overlay: `templates/.fedor/`.
Complete example: `templates/examples/example/`.
Cursor CLI harness example: `templates/examples/lampa-classes/`.

## SDLC knobs

In `state-machine.json`:

- `maxSlots` — capacity
- `labels` — `go`, phase labels, `needs-input`, `blocked`
- `ciGate` — workflow, check, and status context names
- `provisionCommand`, `devCommand`, `formatCommand`, `prepushCommand` —
  project commands the dispatcher may run around a slot. `null` skips the step
- `worktreesBase` — `fedor` (`~/.fedor/worktrees`) or `cursor`
  (`~/.cursor/worktrees`)
- `serviceName` — optional explicit launchd/systemd label. Empty derives
  `com.<app>.dispatch` from the checkout directory

Project commands belong to the target repository. The dispatcher only stores
the command string. When `composerVendorGate` is true, the vendor check
receives `FEDOR_PHP` and `FEDOR_SCRIPT_ROOT`.

## Harness adapter

In `adapters.json`:

```json
{
  "github": { "kind": "gh-cli", "command": "gh" },
  "agent": { "kind": "cursor-sdk", "command": "cursor", "apiKeyEnv": "CURSOR_API_KEY" }
}
```

`agent.kind` is `cursor-sdk`, `cursor-cli`, or `bb`. For BB also set
`adapters.agent.bb.provider`. See `templates/.fedor/adapters.bb.json`.

The adapter is fixed for the installed service. Slot agents do not switch
harness by editing application files.

## Ingress

In `intake.json`, each collector has `enabled` and the scope it needs:

- Sentry: `org`, `project`, `host`
- Grafana: `url`, `app`, `composeProject`, `infraAlertNames`, `appAlertNames`
- Aikido: `repoName`, `severities`
- Quality: workflow and baseline files
- Deploy train: `command`, `healthUrl`, `promqlProbe`, `publishWorkflowName`

Leave a collector disabled until its scope is filled. Collectors call the
named MCP servers from the harness environment. Optional REST fallbacks:
`SENTRY_AUTH_TOKEN`, `GRAFANA_SERVICE_ACCOUNT_TOKEN`.

Environment overrides for scope: `SENTRY_ORG`, `SENTRY_PROJECT`,
`INTAKE_GRAFANA_APP`, `INTAKE_GRAFANA_COMPOSE_PROJECT`, `AIKIDO_REPO_NAME`.

## Several dispatchers

To run more than one dispatcher:

- Point each service at its repository with `FEDOR_REPO_ROOT`.
- Give each service its own labels (the default directory-based names do this).
- Keep worktree homes distinct, or stop the other service before sharing a
  registry.
- Choose harness and Ingress per process.

Dispatchers that share a repository share GitHub SDLC state. They should use
the same label names and CI gate so they do not fight over phase.

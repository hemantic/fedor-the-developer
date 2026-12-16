# @fedor/intake

Signal intake and ship gate ported from Zetique CRM `scripts/intake`: pluggable
Sentry / Grafana / Dependabot inputs, quality scan, `ship:auto` enqueue onto the
dispatch merge queue, optional deploy train.

```bash
export FEDOR_REPO_ROOT=/path/to/target/checkout
node packages/intake/cli.js daemon install
node packages/intake/cli.js status
```

Launchd label defaults to `com.<app>.intake` (`intake.serviceName` in
`.fedor/intake.json`). The Zetique profile sets `com.zetique-crm.intake`.
State sits next to dispatch: `~/.fedor/worktrees/<app>/.intake` (or
`~/.cursor/worktrees/<app>/.intake` when the profile uses `worktreesBase: cursor`).

## Modules

External inputs are toggled in `intake.json`:

| Module       | Config key              | Access                                      |
| ------------ | ----------------------- | ------------------------------------------- |
| Sentry       | `sentry.enabled`        | Harness MCP server (`sentry.server`)        |
| Grafana      | `grafana.enabled`       | Harness MCP server (`grafana.server`)       |
| Aikido       | `aikido.enabled`        | Harness MCP server (`aikido.server`) via `aikido_issues_list` |
| Dependabot   | `dependabot.enabled`    | GitHub via `gh` (same as dispatch)          |

Auth for Sentry/Grafana/Aikido lives in the harness MCP definition (`mcp.json`:
stdio `env` or HTTP `headers`). Intake never stores or refreshes OAuth tokens.
Scope (org, project, Grafana `app` labels, Aikido `repoName`) is also in
`intake.json` — see `templates/examples/zetique/intake.json`.

Ship rules are the current Zetique policy in `lib/ship-gate.js`.

Operator skill: `skills/intake-loop`.

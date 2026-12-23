# @fedor/intake

Ingress for the dispatcher: Sentry, Grafana, Aikido, and quality signals
become GitHub issues; `ship:auto` enqueues land; Dependabot; optional deploy
train.

Collectors call harness MCP servers. Scope comes from dispatcher settings
(`intake.json`): Sentry org and project, Grafana app labels, Aikido repo
name. Defaults leave every collector disabled until a profile enables it.

```bash
export FEDOR_REPO_ROOT=/path/to/target/checkout
node packages/intake/cli.js daemon install
node packages/intake/cli.js status
```

Launchd label defaults to `com.<app>.intake` (`intake.serviceName` in
`.fedor/intake.json`). State sits next to dispatch:
`~/.fedor/worktrees/<app>/.intake` (or `~/.cursor/worktrees/<app>/.intake`
when the profile uses `worktreesBase: cursor`).

Ship rules live in `lib/ship-gate.js` and `ship-gate.json`. Aikido runs when
the profile sets `intake.aikido.enabled`. The daemon calls the `aikido` MCP
server with `aikido_issues_list`, the tool named by the `aikido-issues`
skill. Sign in with that server's `aikido_login` tool (`/aikido:setup`). No
Aikido token is stored in the repo.

Operator skill: `skills/intake-loop`.
System map: [docs/architecture.md](../../docs/architecture.md).

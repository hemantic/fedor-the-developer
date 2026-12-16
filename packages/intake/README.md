# @fedor/intake

Signal intake and ship gate ported from Zetique CRM `scripts/intake`: Sentry,
Grafana, quality scan, `ship:auto` enqueue onto the dispatch merge queue,
Dependabot, optional deploy train.

```bash
export FEDOR_REPO_ROOT=/path/to/target/checkout
node packages/intake/cli.js daemon install
node packages/intake/cli.js status
```

Launchd label defaults to `com.<app>.intake` (`intake.serviceName` in
`.fedor/intake.json`). The Zetique profile sets `com.zetique-crm.intake`.
State sits next to dispatch: `~/.fedor/worktrees/<app>/.intake` (or
`~/.cursor/worktrees/<app>/.intake` when the profile uses `worktreesBase: cursor`).

Ship rules are the current Zetique policy in `lib/ship-gate.js`. Project
sources (Sentry org, Grafana alerts) are `sources.js`. Aikido open issue
groups are polled when the profile sets `intake.aikido.enabled`. The Zetique
profile does, for repo `zetique-crm`. Set `AIKIDO_CLIENT_ID` and
`AIKIDO_CLIENT_SECRET` in the daemon environment. The secret is not stored
in the repo.

Operator skill: `skills/intake-loop`.

# @fedor/dispatch

Local GitHub issue dispatcher, ported from the current Zetique CRM control
plane (`scripts/dispatch`): claim `go`, provision worktrees, run Cursor SDK
agents, publish, wait for Quality, review with Codex, and land through the
merge queue. A red train classifies the Quality failure, may format-repair the
candidate once, and sends shared `origin/main` failures to a supervisor agent.
Multi-PR trains bisect only when combining the queued PRs likely caused the
failure. Self-heal, metrics, and the daily improve job come with it.

```bash
npm install   # from the skill repo
export FEDOR_REPO_ROOT=/path/to/target/checkout
node packages/dispatch/cli.js daemon install
node packages/dispatch/cli.js status
node packages/dispatch/cli.js health
node packages/dispatch/cli.js why <issue>
node packages/dispatch/cli.js land <issue>
node packages/dispatch/cli.js queue
```

`daemon install` writes `~/Library/LaunchAgents/com.fedor.dispatch.plist` and a
daily `com.fedor.dispatch-improve` job. Override the label with
`.fedor/state-machine.json` `serviceName`.

State directory: `~/.fedor/worktrees/<app>/.dispatch`. Set
`"worktreesBase": "cursor"` to use `~/.cursor/worktrees` instead. Env vars
(`DISPATCH_MAX_IN_FLIGHT`, `DISPATCH_MODEL`, `DISPATCH_CODEX_REVIEW_MODEL`, …)
override the JSON knobs. Phase logic lives in `lib/decide.js`.

Operator skill: `skills/dispatch-loop`.

# @fedor/dispatch

Local GitHub issue dispatcher, ported from the current Zetique CRM control
plane (`scripts/dispatch`): claim `go`, provision worktrees, run Cursor SDK
agents, publish, wait for Quality, review with Codex, and land through the
merge queue. A red train classifies the Quality failure, may format-repair the
candidate once, and sends shared `origin/main` failures to a supervisor agent.
Multi-PR trains bisect only when combining the queued PRs likely caused the
failure. Self-heal, metrics, and the daily improve job come with it.

```bash
npm install   # from this repo
make dispatch-install REPO=/path/to/target/checkout PROFILE=zetique
make dispatch-status REPO=/path/to/target/checkout
node packages/dispatch/cli.js health
node packages/dispatch/cli.js why <issue>
node packages/dispatch/cli.js land <issue>
node packages/dispatch/cli.js queue
```

`make dispatch-install` runs this package's `cli.js` and points it at `REPO`.
On macOS it writes `~/Library/LaunchAgents/com.fedor.dispatch.plist` (label from
the profile). On Linux it writes a systemd user service and a daily improve
timer. The Zetique profile keeps `worktreesBase: cursor` and
`provisionCommand: make setup-worktree`, and uses service name
`com.fedor.dispatch` so it does not replace `com.zetique.dispatch`. Stop the
target repo's daemon before both loops share that worktree state.

State directory: `~/.fedor/worktrees/<app>/.dispatch`. Set
`"worktreesBase": "cursor"` to use `~/.cursor/worktrees` instead. Env vars
(`DISPATCH_MAX_IN_FLIGHT`, `DISPATCH_MODEL`, `DISPATCH_CODEX_REVIEW_MODEL`, …)
override the JSON knobs. Phase logic lives in `lib/decide.js`.

Operator skill: `skills/dispatch-loop`.

# @fedor/dispatch

Local GitHub issue dispatcher, ported from the current Zetique CRM control
plane (`scripts/dispatch`): claim `go`, provision worktrees, run agents
(Cursor SDK by default, BB via `adapters.agent.kind: bb`, or Claude Code via
`adapters.agent.kind: claude-code`), publish, wait for
Quality, review with Codex, and land through the merge queue. A red train
classifies the Quality failure, may format-repair the candidate once, and sends
shared `origin/main` failures to a supervisor agent.
Multi-PR trains bisect only when combining the queued PRs likely caused the
failure. Self-heal, metrics, and the daily improve job come with it.

```bash
npm install   # from this repo
make dispatch-install REPO=/path/to/target/checkout PROFILE=zetique
make dispatch-status REPO=/path/to/target/checkout
make dispatch-fleet
node packages/dispatch/cli.js fleet
node packages/dispatch/cli.js fleet com.zetique-crm.dispatch
node packages/dispatch/cli.js health
node packages/dispatch/cli.js why <issue>
node packages/dispatch/cli.js land <issue>
node packages/dispatch/cli.js queue
```

`make dispatch-install` runs this package's `cli.js` and points it at `REPO`.
Each project gets its own unit. The default labels are `com.<app>.dispatch`,
`com.<app>.intake`, and `com.<app>.dispatch-improve`, where `<app>` is the
checkout directory name. The Zetique profile sets `com.zetique-crm.dispatch`
and `com.zetique-crm.intake`, keeps `worktreesBase: cursor`, and keeps
`provisionCommand: make setup-worktree`. A shared `com.fedor.dispatch` label
is ignored so two projects cannot install the same unit. Installing writes a
new plist or systemd unit; it does not reload a unit that is already loaded
under the old shared name. Stop that old unit by hand before relying on the
new label. On Linux the improve timer is a separate oneshot beside dispatch.

`fleet` (and `make dispatch-fleet`) lists every dispatcher on the machine from
launchd/systemd units plus `~/.fedor/dispatchers.json`. It does not need
`REPO` or the current checkout. Pass a label or unique path suffix for the
full per-repo `status` of one dispatcher. `--queue` adds the GitHub `go`
queue (off by default).

`make dispatch-dashboard` (or `node packages/dispatch/cli.js dashboard`) serves
a read-only page at <http://127.0.0.1:4317> for every dispatcher on the
machine. Local state streams about once a second. The GitHub `go` queue
refreshes in the background, about every 30 seconds, so a slow `gh` cannot
stall the page. There is no authentication; keep the bind address on localhost.

State directory: `~/.fedor/worktrees/<app>/.dispatch`. Set
`"worktreesBase": "cursor"` to use `~/.cursor/worktrees` instead. Env vars
(`DISPATCH_MAX_IN_FLIGHT`, `DISPATCH_MODEL`, `DISPATCH_CODEX_REVIEW_MODEL`, …)
override the JSON knobs. Phase logic lives in `lib/decide.js`.

Operator skill: `skills/dispatch-loop`.

### BB agent backend

Set `"kind": "bb"` under `adapters.agent` and fill `adapters.agent.bb.provider`
(required). Fedor still creates the git worktree; BB attaches a thread with
`--environment <worktree>` so it does not own or delete that directory. Binary
resolution: `FEDOR_BB_COMMAND`, then `adapters.agent.bb.command`, then `bb` on
`PATH`, then `~/.bb/bin/bb`. See `templates/.fedor/adapters.bb.json`.

### Claude Code agent backend

Set `"kind": "claude-code"` (`templates/.fedor/adapters.claude.json`). Each turn
is `claude -p` in the worktree. A new chat passes `--session-id`; a follow-up
passes `--resume` with that id, which is `agentId` in the slot. The model is
`adapters.agent.claude.model` (empty keeps the CLI default). Cursor catalog ids
and `strongerModel` are not forwarded. Default permission mode is
`bypassPermissions` (unattended, same role as BB `full`). Binary resolution:
`FEDOR_CLAUDE_COMMAND`, then `adapters.agent.claude.command`, then `claude` on
`PATH`, then `~/.local/bin/claude`. Auth is the Claude CLI, not
`CURSOR_API_KEY`. Post-publish review stays on the Codex CLI.

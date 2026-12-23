# @fedor/dispatch

Local GitHub issue dispatcher: claim `go`, provision worktrees, run a harness
session (`cursor-sdk` by default, `cursor-cli`, or BB via
`adapters.agent.kind: bb`), publish, wait for the configured CI gate, review,
and land through the merge queue.

The dispatcher coordinates on GitHub and in local slot state. The harness is
what reads and edits the project tree.

A red train classifies the CI failure, may format-repair the candidate once,
and sends shared `origin/main` failures to a supervisor agent. Multi-PR trains
bisect only when combining the queued PRs likely caused the failure.
Self-heal, metrics, and the daily improve job come with it.

```bash
npm install   # from this repo
make dispatch-install REPO=/path/to/target/checkout
make dispatch-status REPO=/path/to/target/checkout
node packages/dispatch/cli.js health
node packages/dispatch/cli.js why <issue>
node packages/dispatch/cli.js land <issue>
node packages/dispatch/cli.js queue
```

`make dispatch-install` runs this package's `cli.js` and points it at `REPO`.
Each project gets its own unit. The default labels are `com.<app>.dispatch`,
`com.<app>.intake`, and `com.<app>.dispatch-improve`, where `<app>` is the
checkout directory name. A profile may set `serviceName`, `worktreesBase`,
and `provisionCommand`. A shared `com.fedor.dispatch` label is ignored so two
projects cannot install the same unit. Installing writes a new plist or
systemd unit; it does not reload a unit that is already loaded under the old
shared name. Stop that old unit by hand before relying on the new label. On
Linux the improve timer is a separate oneshot beside dispatch.

State directory: `~/.fedor/worktrees/<app>/.dispatch`. Set
`"worktreesBase": "cursor"` to use `~/.cursor/worktrees` instead. Env vars
(`DISPATCH_MAX_IN_FLIGHT`, `DISPATCH_MODEL`, `DISPATCH_CODEX_REVIEW_MODEL`, …)
override the JSON knobs. Phase logic lives in `lib/decide.js`.

Operator skill: `skills/dispatch-loop`.
System map: [docs/architecture.md](../../docs/architecture.md).

### Harness adapters

Set `adapters.agent.kind` to `cursor-sdk`, `cursor-cli`, or `bb`. For BB fill
`adapters.agent.bb.provider` (required). Fedor still creates the git worktree;
BB attaches a thread with `--environment <worktree>` so it does not own or
delete that directory. Binary resolution: `FEDOR_BB_COMMAND`, then
`adapters.agent.bb.command`, then `bb` on `PATH`, then `~/.bb/bin/bb`. See
`templates/.fedor/adapters.bb.json`.

The adapter is chosen for the dispatcher process and stored outside the
project tree the slot agent edits.

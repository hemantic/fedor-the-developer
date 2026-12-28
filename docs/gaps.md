# Gaps, contradictions, and blockers

This file lists what did not fit while the plans were carried out: places
where documents disagree, questions that no document answers, and work that
could not be done or checked here. Each entry says what was done instead, so
the work could go on. An entry that needs the operator says so.

An entry is not a decision. When the operator settles one, record the answer
in [decisions](decisions/README.md) and close the entry here.

| Field | Meaning                                                   |
| ----- | --------------------------------------------------------- |
| Kind  | `contradiction`, `gap` (nothing answers it), or `blocker` |
| State | `open` (needs the operator), `worked around`, or `closed` |

## Entries

### G1. Stage 3 and stage 6 wait for each other

- Kind: contradiction. State: closed.
- [Owned claims](plans/20261223-owned-claims.md) has a step about collectors,
  which only exist after stage 6. Stage 6 requires stage 4, and stage 4
  requires stage 3 to be `done`.
- Done instead: stage 4 started when every other item of stage 3 was
  checked. The step is carried out together with stage 6.

### G2. Codex was not tried with a login

- Kind: blocker. State: open.
- [CLI harness adapters](plans/20261223-cli-harness-adapters.md) asks for real
  runs of both new harnesses. Codex 0.172.0 is installed on this machine and
  nobody is logged in to it.
- Done instead: the start and the refusal without a login were recorded from
  the real program. Continuing a session, a denied permission, and the usage
  limit follow its help text and are tested with a fake program.
- Needed: `codex login`, then `fedor tune --harness codex` on a test
  repository. The trial run shows at once whether the adapter is right.

### G3. BB is not installed here

- Kind: blocker. State: closed.
- Done instead: the adapter was written from the public source of BB and is
  tested with a fake program. It never talked to a BB server.
- The trial run makes a BB project for its temporary directory, which has to be
  removed by hand. An instance with `bb.projectId` uses that project instead.
- On 2026-12-27 a real BB 0.52.0 passed the trial run and took a ticket to a
  pull request with green checks. Two things stood in the way. The BB
  application puts its program in `~/.bb/bin`, where Fedor did not look; now it
  does. And without `bb.provider` BB used a provider that nobody was logged in
  to, which the message did not say; now it names the command that shows why.

### G31. Another harness stops the reading of a source

- Kind: gap. State: closed.
- The collectors read through the harness of the instance. After
  `fedor tune --harness`, the new one may have no login to the outside system.
  Fedor accepted the change without a word about it, and the next read failed.
- Seen on 2026-12-27 after a change from Cursor CLI to Claude Code. `fedor status`
  named the reason, and no false issue was opened.
- Now `fedor tune --harness` reads the sources that are on through the new
  harness first. When one does not answer, nothing changes, and the message says
  how to connect it or to change the harness without it.

### G30. An agent commits a lock file that only changed its name

- Kind: gap. State: worked around.
- A `package.json` without a name takes the name of its directory. When an agent
  runs `npm` in a worktree, `package-lock.json` gets the name of the worktree,
  and the change reaches the pull request. It also keeps the pull request from
  landing by itself, because it touches dependencies.
- Done instead: a comment on the pull request asked the agent to restore the
  file, and it did so in the same session.
- On 2026-12-28 the `package.json` of that repository got a name. Another
  repository without one needs the same, or a rule for agents in its own
  instructions.

### G4. No harness showed a real usage limit

- Kind: gap. State: worked around.
- The accounts were not at their limit, so only the event for an allowed
  request of Claude Code was seen. The text and the time of a real refusal
  are read from the documented fields and by words such as "usage limit".
- An unknown text counts as an ordinary failed run and spends a retry.

### G5. Cursor CLI does not say that a session is lost

- Kind: gap. State: worked around.
- `--resume` with an unknown name starts an empty session under that name and
  reports no error. Claude Code refuses.
- Done instead: every continued session is told to read `.dispatch/task.md`
  when it does not have its earlier messages.

### G6. Readiness means two things

- Kind: contradiction. State: worked around.
- The adapter plan calls a harness ready only after a trial run. The command
  help says that `fedor tune check` starts no agent.
- Done instead: listing the ready harnesses and `fedor tune check` look at the
  installation and the login. `fedor init` and `fedor tune` run the trial for
  the one that was chosen, before anything is written.

### G7. The formal model is checked only for short traces

- Kind: gap. State: worked around.
- `quint verify` runs with the Java 21 of Homebrew on this machine. It proves
  the invariants of eight modules for every trace of three steps, and those of
  `choosing` and `dispatcher` for two steps. Three steps of these two do not
  finish in ten minutes.
- The liveness properties of the nine modules hold in all states of small
  bounds: one or two tasks, and a few disturbances. That is no proof for larger
  ones.
- X-L1, that every task ends or waits for a person, was not checked in the
  composition of all modules. It is too large for the checker. The properties
  that it combines hold in their own modules.
- Done instead: scenario tests, broken variants, and random simulation cover
  longer traces. A committed transfer needs more than three steps.
- The operator accepted X-L1 as a known limit on 2026-12-28. A longer run on a
  strong machine could still cover longer traces.

### G8. Blockers that the account cannot read were not tried

- Kind: gap. State: worked around.
- No private repository without access was at hand, so it is not known whether
  GitHub counts such a blocker, leaves it out, or hides its name.
- Done instead: when fewer names than counted blockers can be read, the ticket
  stays blocked and says so. If GitHub leaves the blocker out of the count
  too, the dispatcher cannot know about it and takes the ticket.

### G9. `/take` on a closed pull request is not answered

- Kind: gap. State: worked around.
- [Choosing work](plans/20261223-choosing-work.md) asks for a refusal with a
  reason. The dispatcher reads only open issues and pull requests on every
  heartbeat; reading closed ones would cost requests for a rare case.
- Done instead: nothing is taken, and no comment appears. After the pull
  request is opened again, a new `/take` works.

### G10. Little was seen of the real Dependabot

- Kind: gap. State: open.
- On 2026-12-27 Fedor took two real updates in a connected repository. One that
  changes only a lock file passed CI and the merge queue and landed without a
  person. The other changes a manifest and waits for `/land`, as it should.
- Not seen: how soon Dependabot makes an update again after a merge, and an
  update that conflicts.

### G11. Live sources were not read

- Kind: blocker. State: open for the other sources.
- [Clean boundaries](plans/20261223-clean-boundaries.md) asks for a trial with
  each source in each harness. On this machine the login of the one Sentry
  server in Claude Code has expired. The session said so, with
  `"answered": false` and the reason, after four turns and about $0.09. No
  Aikido server is connected.
- Cursor CLI reaches an MCP server without a person only after the operator
  approved it, or with a flag that approves every server. The dispatcher does
  not use that flag. A read through Cursor was therefore not tried.
- Codex and BB have no list of servers that was seen here, so their session
  finds out itself whether the source is reachable.
- Done instead: the whole path is tested with a stand-in for the harness, and
  `fedor tune --sources` reads a new source once before it is turned on.
- Needed: a login to Sentry, Grafana, or Aikido in the harness, and
  `fedor tune --sources <name>` on a test repository.
- On 2026-12-27 a real Sentry project was read through Cursor CLI, see G28.
  Grafana, Aikido, and the other harnesses were not tried.

### G12. Automatic start is not asked about in setup

- Kind: contradiction. State: worked around.
- The plan wants setup to ask about automatic start. That choice is
  `start` in `.fedor/ingress.json`, which belongs to the repository and changes
  only through a pull request. Setup knows no scope of a source either, so it
  cannot write that file.
- Done instead: `fedor init` asks which of the sources that the repository
  describes to collect. The start rule stays with the repository.

### G13. No connected repository was changed

- Kind: gap. State: open.
- Two steps ask to write today's commands, lists, and noise patterns into the
  `.fedor/` of connected repositories before the built-in ones go. The old
  dispatcher is no longer in this checkout, and no connected repository is
  reachable from here.
- Needed: when such a repository is connected again, its operator writes its
  commands, ship lists, and noise patterns into its own `.fedor/`.

### G14. A withdrawn release was not tried

- Kind: gap. State: open.
- Release 0.1.0 was published on 2026-12-27 by the workflow "Release". The one
  command installed it on a Mac, after GitHub confirmed the attestation, and
  connected a repository.
- Updates between real releases were seen on a Mac: 0.1.1 by command, and 0.1.2
  by the automatic check.
- Not seen: an install on a clean account and on Linux, and a release that is
  marked as a pre-release.

### G15. A real service manager was not tried

- Kind: blocker. State: open.
- On Linux, the program ran in a container without a network, and the install
  script was tried on Alpine. A container has no systemd. On macOS, the service of
  one instance runs in the real launchd since 2026-12-27. There `disable`,
  `enable`, `stop`, and `start` do what they say.
- On 2026-12-27 `fedor update` moved the running service from release 0.1.0 to
  0.1.1. No session was running. On 2026-12-28 the automatic update to 0.1.2 came
  during a session, which went on and was published.
- Not seen: systemd, a session that lives through a stop and start of the real
  service (an update keeps its process), and the start after a reboot.
- Done instead: the units say that sessions outlive the service, the switch
  keeps the process number, and both managers are tested with stand-ins.
- Needed: `fedor init` on a Linux machine, then `fedor update` during a session.
  On both systems, a restart of the service during a session, and a reboot.

### G16. Nobody followed the documents without knowing the program

- Kind: blocker. State: open.
- [Settings and docs match](plans/20261223-settings-and-docs-match.md) asks that
  a person who did not work on the dispatcher sets up a repository and lands a
  first ticket with the documents alone.
- Done instead: tests compare every call, flag, path, link, setting, and default
  in the documents with the program.
- Needed: one such person, after the first release.

### G17. CI on GitHub had never run on this work

- Kind: blocker. State: closed.
- The first runs failed. One failure was a bug of the product: a machine with
  an x64 processor looked for an archive named `amd64`, which no release has.
  The others were tests that depended on the speed of the machine.
- Since 2026-12-27 the gates and all checks of the model pass on GitHub.
- One rare failure is left without an explanation:
  `TestStopEndsTheWholeGroupAndAttachFindsIt` failed once in about 25 runs on
  the servers of GitHub.

### G18. No connected repository releases on a schedule

- Kind: gap. State: open.
- [Review and landing](plans/20261223-review-and-landing.md) leaves open the
  steps that connect repositories to a release on a schedule. The template is in
  `templates/.github/workflows/release.yml`, and no connected repository uses it.
- Needed: an operator copies it into a repository that wants scheduled releases.

### G19. Two machines were not tried

- Kind: gap. State: open.
- Several instances of one repository were tried as separate checkouts and
  homes on one machine, against one real repository and against stand-ins.
- Not seen: clocks that differ between machines, and a machine that sleeps
  during a transfer.

### G20. The budget of GitHub was never refused for real

- Kind: gap. State: worked around.
- The answer of GitHub to a used-up budget comes from its documentation and is
  tested with a stand-in. `dispatch_graphql_nodes` counts requests, because
  `gh` does not report the cost of each one.

### G21. A claim may come before a free place

- Kind: contradiction. State: worked around.
- The limit of an instance counts tasks, and the limit of the machine counts
  sessions. A ticket may therefore be claimed and then wait for a place on the
  machine. `fedor status` says so.

### G22. A session could start and not be recorded

- Kind: gap. State: closed.
- When the service was killed between the start of a process and the write of its
  number, the next heartbeat could start a second session beside the first.
- Now the session writes its own process number before the harness runs, and the
  dispatcher looks for it before it starts another one.

### G23. A real self-improvement and a real recovery were not seen

- Kind: gap. State: open.
- Both use a session of the harness. Tests run them with a stand-in that writes
  the proposal. No model has read the recovery skill or worked in the clone of
  the dispatcher's repository.
- Needed: one `blocked` task on a test repository, and
  `fedor tune --self-improvement on` for a day.

### G24. Plans were started before what they require was done

- Kind: contradiction. State: closed.
- The rules of this repository start a plan only when everything in `requires`
  is `done`. Stages 8 and 10 wait for checks that cannot be done here, so
  stages 6, 7, and 10 would never have started.
- They were built first, and each plan says so in its progress. The operator
  confirmed this order on 2026-12-28. The rule itself stays as it is.

### G25. A silent instance could take a new ticket without a sign of life

- Kind: gap. State: closed.
- The model found it. An instance that returned from a day of silence could
  claim a ticket although the update of its own record had failed. If it stopped
  again, its silence had been reported already, so nobody heard of the new task.
- Now an instance whose own record is silent or missing takes no ticket until it
  has written the record.

### G26. The rules of a private repository on the free plan stayed unknown

- Kind: gap. State: closed.
- GitHub answers 403 with "Upgrade to GitHub Pro" for the branch rules of such a
  repository. No rule can be in force there, but Fedor treated the rules as
  unknown and merged nothing until `.fedor/process.json` named
  `baseBranchRules.nativeMergeQueue`.
- Now this answer means that there are no rules. Any other 403 stays unknown.

### G28. A source could not be read for the first time through Cursor CLI

- Kind: gap. State: closed.
- Cursor CLI keeps the login of an MCP server for one directory. Fedor made its
  first check in a new temporary directory, so it could never succeed for a
  server that needs a login.
- Now the check and the collectors use the same directory of the instance, and
  the message names the command that logs in there. During `fedor init` this
  directory does not exist yet, so such a source is connected afterwards with
  `fedor tune --sources`.
- Its mode for questions, which Fedor used, refuses every MCP server. Now a
  file in that directory allows the tools of the server that find, get, list,
  query, read, or search, and forbids commands, writing, and web pages. A
  source whose reading tool has another name does not answer yet.
- On 2026-12-27 the check read the errors of a real Sentry project this way.
- With release 0.1.1 the service read the same project and opened an issue for
  each of its 12 errors.

### G29. Collected issues with the same title looked alike

- Kind: gap. State: closed.
- Sentry calls every slow query "N+1 Query". Fedor used that name as the title of
  the issue, so six open issues of one repository could not be told apart.
- Now problems that share a title also name their place in it. Issues that are
  open already keep their old titles.

### G27. An update that is older than the workflow has no checks

- Kind: gap. State: closed.
- A repository gets its first CI workflow during setup, and the open Dependabot
  pull requests have no run of it. Fedor said "Run 0 failed on .", which told
  nobody what to do. `@dependabot rebase` got no answer within ten minutes.
- Now the comment says that the checks did not run and names `Update branch`.

### G32. The nightly release did not start

- Kind: gap. State: open.
- The workflow "Release" has a schedule for 04:17 UTC. On 2026-12-28, its first
  night on `main`, GitHub had started no run by 08:41 UTC. The workflow was
  active and CI of the newest commit was green. The reason is not known. GitHub
  may delay or drop scheduled runs.
- Done instead: the same workflow was started by hand and published 0.1.2.
- Needed: look again after the next nights. Without the schedule no new version
  reaches the machines by itself.

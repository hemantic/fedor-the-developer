# Dispatcher architecture

This document describes how the dispatcher works with each part of
application development, and how that work is configured.

This checkout builds
`dist/fedor`. That program connects a repository with `fedor init`,
changes an instance with `fedor tune`, reports readiness with
`fedor tune check`, shows `fedor status`, `fedor why`, and the local page of
`fedor dashboard`, runs the loop as a login service or with
`fedor daemon run`, controls it with `pause`, `resume`, `start`, `stop`,
`enable`, `disable`, and `remove`, passes a task to a chat and back with
`handoff` and `release`, resets retries with `fedor retry`, and merges
finished work on `fedor land`. The Ingress collectors run as a second
service of an instance (`fedor tune --sources`). The machine follows the
releases by itself (`fedor autoupdate`) or on `fedor update`. `install.sh`
installs a release with one command.

## Parts of the system

### GitHub repository

The repository is the shared board for one application. It holds the git
remote, issues, pull requests, CI runs, commit statuses, labels, and comments.

Dispatchers and human developers coordinate there:

- An issue is the usual unit of requested work.
- Labels mark readiness, phase, and operator decisions (`go`, `plan-required`,
  `approved`, `land`, `1. claimed`, `2. plan`, `3. review`, `needs-input`,
  and `blocked`).
- A pull request carries the implementation and links back with `Fixes #<n>`.
- CI is the gate the dispatcher waits on before review and land.
- Comments carry instructions from people with write access, `/approve`,
  `/land`, `/retry`, and dispatcher status. A command or remark from a
  person without write access has no effect. When GitHub does not answer
  the access check, the command waits.

Several dispatchers may watch the same repository. They share this GitHub
state. Each dispatcher still has its own process, settings, slots, and local
state directory.

The dispatcher talks to GitHub through the configured GitHub adapter, today
the `gh` CLI.

### Project tree

The project tree is the application checkout: source, tests, docs, and the
instructions stored with that code (`AGENTS.md`, project skills, Make targets,
and so on).

The dispatcher does not treat that tree as its own workspace:

- It uses the operator's existing checkout recorded on the instance.
- It creates a slot worktree from that repository.
- It passes issue text, SDLC excerpts, and project instruction paths into the
  harness prompt.
- The harness session reads files, edits files, runs project commands, and
  writes `.dispatch/outcome.json`.

The install command makes shells find `fedor` by its name: it adds
`~/.fedor/bin` to the `PATH` in the shell profile of the person.
It reads the directory from which it was run.
From a GitHub application checkout it installs Fedor and then runs
`fedor init` for that application. From any other directory it only
installs Fedor on the machine. After Fedor is installed, `fedor init`
connects a repository: it checks `gh`, the harness, and the checkout,
warns when dispatchers are already running, takes a ready SDLC
configuration and existing CI when they are present, and lets the person
refuse a new configuration. Changing parameters of an existing instance
is `fedor tune`. Install and `fedor init` do not rewrite the consumer
repository except through the setup pull request. A repository may still
carry an optional `.fedor/` overlay with SDLC and Ingress settings.

### SDLC

SDLC is the repository's working agreement: which tickets to watch, how to
move them, how pull requests transfer work, how CI is named, how conflicts
are handled, and which project commands prepare a worktree.

The dispatcher loads that agreement from `SDLC.md` and the compiled
`.fedor/` files (`process.json`, `project.json`, `ingress.json`).

From those rules it:

- decides which issues are ready to claim
- opens a slot and chooses plan vs implement
- advances phase labels as the pull request and CI move
- starts a fresh side session for a CI failure, prepush failure, or
  conflict, and continues the slot's primary session for everything else
  ([Primary and side sessions in a slot](decisions/20261224-primary-and-side-sessions-in-a-slot.md))
- parks the slot when the operator must answer
- lands through its own merge queue or through an ordinary pull request
  merge ([Review and landing](#review-and-landing)). With CI off, a person
  merges on GitHub.

Default labels, the base branch, and the CI block live in
`defaults/process.json`. A repository writes the names that differ for that
application in `.fedor/process.json`.

### Harness

A harness is the wrapper through which an LLM works with code. Cursor, BB,
Claude Code, Coder, and similar tools are harnesses.

The dispatcher owns adapters, not the harness itself:

| Adapter kind  | Harness                                      |
| ------------- | -------------------------------------------- |
| `cursor-cli`  | Cursor CLI (`agent`)                         |
| `claude-code` | Claude Code (`claude`)                       |
| `codex`       | Codex (`codex`)                              |
| `bb`          | BB, with `--environment` set to the worktree |

The adapter is chosen in the instance `settings/harness.json`. It is not
discovered from files the slot agent edits as product code. `.fedor/`
cannot set the harness, its permissions, program paths, or secrets.

The dispatcher creates the git worktree. The harness attaches to that
directory. For BB, the thread uses `--environment <worktree>` so BB does not
own or delete the worktree.

An adapter says how to start a session, how to go on with one, how to check
the login, how to read the log, and what the harness can do. No other code
looks at the kind of harness. A BB thread lives in the BB server, so its
adapter runs a small watcher whose end is the end of the thread.

Each slot keeps a catalog of its sessions in `.dispatch/sessions.json`: the
number, the role (`primary`, `side`, or `review`), the harness, the model, and
the log. A continued session gets only what is new, and the whole task is in
`.dispatch/task.md`. When the harness lost the session, a new one starts with
the whole task and the state of the worktree. The agent of a slot reads what
was said in another session with `fedor __session <number>`. This is an
internal entry, and help does not list it.

When nobody is logged in to the harness, or its usage limit is reached, all
launches pause. The task keeps its retries, and `fedor status` says why.

A running service keeps one adapter kind. Changing harness means changing
process settings and restarting or reinstalling the service.

### MCP and harness tools

MCP servers and other harness tools are how a session reaches systems outside
the worktree: GitHub, Sentry, Grafana, Aikido, browsers, and project-specific
servers.

Two callers use them:

- The slot agent, inside the harness, while implementing or investigating.
- The session of an Ingress collector. It may use only the MCP servers whose
  name has the name of the source in it.

The dispatcher itself has no MCP client and no token of an outside system.
What a collector returns counts as untrusted input.

### Ingress

Ingress is the set of rules that turn outside signals into work the
dispatcher can claim. Ingress is the companion service that collects those
signals.

Default Ingress is GitHub issues labeled for dispatch. Additional collectors
are enabled per dispatcher:

| Collector     | Typical signal                           | Result                                      |
| ------------- | ---------------------------------------- | ------------------------------------------- |
| GitHub issues | Operator or another tool opened a ticket | Dispatch claims `go`                        |
| Sentry        | Unresolved production errors             | Issue                                       |
| Grafana       | Alerts of this app that fire or fired    | Issue; with `auto`, infra alerts still wait |
| Aikido        | Open findings of the configured levels   | Issue                                       |
| Base branch   | Its CI fails because of a check          | One issue with the failed checks            |
| Dependabot    | Pull requests with updates               | Land by the same rules as other work        |

A plugin Ingress source should end as GitHub work the SDLC already
understands: an issue, a label, or a pull request. The dispatcher then uses
the same slot path.

Collectors that need remote APIs go through a harness session. Scope (Sentry
org and project, Grafana app, Aikido repo name), the start rule, and the noise
patterns come from `.fedor/ingress.json` for that repository, not from
dispatcher source code.

A check goes like this
([Collecting work through the harness](decisions/20261223-collecting-work-through-the-harness.md)):

1. An hour after the last check, a session starts in an empty directory of the
   instance, with a place in the machine's limit, without the project's code
   and keys, and only with reading tools.
2. It returns whether the source answered, and a list. A list without that word
   is a failure, never "no problems".
3. The script checks the form and the links, cleans the titles, applies the
   threshold, the levels, and `noise`, and opens issues up to `maxOpen`.

An issue carries the identifier of its problem. The wish to open one is saved
before GitHub is asked, so an interrupted check looks for the issue instead of
opening a second one. An open issue has one comment that follows the numbers. A
problem closed as not planned gets no second issue. One closed as completed gets
a new one when the source still reports it a week later.

A failure is tried again with the retry kind `source`. After that, one issue
with `needs-input` names the reason, and the source is tried once a day. A
login or limit problem of the harness itself pauses launches and is no failure
of the source.

The source for the base branch needs no session. Runs of pull requests do not
count, because a fork may have a branch with the same name. When CI on the base
branch fails because of a check, one issue names the checks and the run, also above
`maxOpen`. Tasks that wait for the base branch link to it. It closes when the
checks pass again and nobody has started on it.

With `processIssues` in the instance settings, the dispatcher looks at its own
counters once a day and opens one issue about the largest problem of the
project's process, such as lost runners. It starts no session for that, and the
issue starts no work.

### Dispatcher settings

Settings are the unique parameter set for one service. They answer:

- which checkout the instance uses
- which `SDLC.md` and `.fedor/` files describe the repository process
- which harness adapter the instance runs
- which Ingress collectors and their scope
- capacity, models, timeouts, and worktree home

Each setting has one owner:

1. Product defaults in `defaults/` fill what was left unset
2. `<repo>/SDLC.md` and `<repo>/.fedor/` hold the repository process
3. `~/.fedor/<instance>/` holds one service's own parameters

The dispatcher reads no settings and no keys from the environment. An
unknown or misplaced setting is an error: a service that starts with one does
no work and says so, and a running service goes on with the last valid
settings.

### Dispatcher service

The service is a long-lived process. `fedor init` installs it as a launchd
agent on macOS or a systemd user service on Linux. `fedor daemon run` starts
the same loop in the foreground. The service runs a copy of the program kept
under `~/.fedor/app`, so switching the branch of a checkout does not change a
running service.

On heartbeat (`tickIntervalMs`, default 60s for dispatch) it:

1. Takes the process lock, including the process start time.
2. Reads `SDLC.md` and `.fedor/` from the base branch, without an LLM call.
   When the pair changes, the last matched pair stays active, the script
   check runs, and one read-only comparison of meaning starts. The
   heartbeat does not wait for that comparison. A late result for an older
   pair does not activate. When the pair no longer matches, the service
   keeps the last matched pair, names the sentence and the setting, and
   may open a pull request that brings `.fedor/` to the already written
   `SDLC.md`. It never rewrites `SDLC.md`.
3. Stops claiming and phase changes when a configured label is missing,
   and writes the missing names to the instance log. A failed GitHub read
   does not halt the service.
4. Observes GitHub, CI, worktrees, and harness runs.
5. Applies write-access checks to comments, command labels, and issue edits.
   A label change that GitHub refused is tried again on the next heartbeat.
6. Claims free issues that fit this instance while capacity remains, oldest
   first. See [Which work is taken](#which-work-is-taken).
7. Publishes finished work outside the tick, waits for CI when that block
   is on, and parks a slot when a person is needed.

When the same failure of a task comes back (`healStrikes` tries), the service
looks at itself. This is self-heal. One agent session, always with narrow
permissions, reads the failure, the log, and the settings, and writes a
proposal. The service applies only the fields it knows: the run and format
timeouts, the retries, the model, and one note for later sessions. It never
edits the operator's `AGENTS.md`. A cause in the repository becomes an issue
there, without a label. A defect of the dispatcher is shown in
`fedor status`. Each problem of an attempt is looked at once. Earlier files
stay in `history/settings/`, and `fedor tune --undo` takes a change back.

When git cannot read a file of the base branch, the service does not take it for
a missing one. The last valid settings stay in effect.

A task that stopped with `needs-input` or `blocked` for a technical reason
gets another look. This is recovery. A session with the skill
`blocked-recovery` reads the state of the stopped tasks, and proposes for each
one either a cause that is gone, a small fix in the repository, or a question
to a person. The service checks each proposal and carries it out itself. It
never answers for a person: a plan, a review, or a merge that waits for a
decision keeps waiting. An issue about a cause that GitHub does not take is
sent again for one hour, without a new session. `recovery` in the instance settings turns it off, and
`fedor status` shows the last result.

`fedor pause` stops claiming. `fedor resume` starts it again. The service
keeps observing while claiming is paused.

The collectors are a companion service with its own heartbeat and lock, named
`<instance>.ingress`. It exists only while a source is on, reads the process
that the dispatcher made active, and writes `state/ingress.json`. The service
commands handle both. It collects nothing while claiming is paused.

Both services start from the installed dispatcher. They do
not invoke a copy of the dispatcher inside the target repository.

### Which work is taken

An issue is free when a person with write access gave the start signal, nobody
is assigned or the account of `gh` is among the assignees, GitHub shows no open
issue that blocks it, and it fits the instance. Whoever gives the signal need
not be the assignee. A blocking issue that the account cannot read keeps the
issue blocked. Every condition is read again on each heartbeat.

A ready issue that is not taken gets no comment and no label. `fedor status`
and `fedor why` say the reason, such as "assigned to @writer" or "blocked by
#12". The conditions count only at the start: a later assignment or blocker
does not stop a task.

**First pass.** When a person chose the minimal setup, the dispatcher takes the
issues that stood open at that moment without a start signal, once for each
repository. `state/inventory.json` holds these issues and what became of each.
An issue with an assignee, a blocker, a claim, or a linked branch or pull
request is left out. While GitHub does not say what is linked, the issue waits.
Issues that are opened later need the start command.

**A pull request without an issue.** A person with write access comments
`/take`. The task then has the number of the pull request, and its title and
text are the approved ones. The dispatcher answers with a reason when the pull
request comes from a fork, goes to another branch, or already belongs to a
task. The agent starts only when CI, a conflict, or a comment gives it work.
The branch belongs to its author: the dispatcher merges new commits of the
author, never pushes over them, and never deletes the branch. Its own unsent
work goes to a branch with the name of the instance.

**Dependabot.** With CI on, its pull requests go through the dispatcher's own
queue: after `/land` or the `land` label, or by themselves with
`landing.mode: auto` when only dependency files change. They take no place and
no agent works on them. When the checks or the queue fail, the update leaves
the queue with a comment, and `/take` hands it to an agent.

### Slot

A slot is the unit of work for one issue, or for one pull request that was
handed over with `/take`. It usually owns:

- a git worktree and branch `<issue>-<slug>`
- `.dispatch/slot.json` (phase, owner, agent ids)
- a harness session
- inbox, briefing, and `outcome.json` files

### Phases

| Phase       | What goes on                                                        |
| ----------- | ------------------------------------------------------------------- |
| `plan`      | The agent writes a plan, or the plan waits for approval             |
| `implement` | The agent changes the project, and the dispatcher publishes it      |
| `check`     | A separate reader reviews the work, when the repository asks for it |
| `review`    | The work is ready and waits for CI, people, or the merge command    |
| `landing`   | The work is in the merge queue or waits for GitHub to merge         |

A slot occupies a capacity place only while it is running. A task that
waits for a retry, for a person, for a broken base branch, for landing,
for CI, or that a chat holds, does not occupy a place.

The harness session implements. The dispatcher publishes, watches CI, and
moves labels. A person can take the slot in chat (`handoff`) and later
release it back to the harness. While a chat holds the task, the
dispatcher does not give it back after a CI failure or a conflict.

When an issue is claimed, the dispatcher stores the title and text as they
were at the start signal. Prompts use that stored text. An edit by a person
with write access updates it. Any other edit is ignored, also one between the
signal and the claim. The title and the text are judged separately, each by who
changed it last. When GitHub no longer shows the approved text, or does not say
who changed it, the work does not start, and the log says why.

Unfinished work is published as a draft pull request. A missing or invalid
`outcome.json` never marks work ready. Drafts never land. Closing an issue
stops the agent, saves unmerged work to GitHub, and only then removes the
worktree. When somebody else added commits to the branch, they stay, and work
that only the worktree has goes to `<branch>-saved`; a comment names it. A
damaged worktree is moved aside. One failed git command does not prove damage,
and neither does a git that works nowhere on the machine. When GitHub cannot
say whether the branch exists, no worktree is made from the base branch; the
preparation is tried again.

A plan, a question, or the reason of a stop that GitHub did not take is kept
and sent again on the next heartbeats, until the task goes on.

Each claim after an earlier one ended is a new attempt with its own
branch, for example `12-fix-login-2`. The dispatcher looks only at pull
requests of the current attempt.

Retries use one rule: ten by default, a first pause of five minutes, then
doubling up to one day. Each kind of problem has its own count.
`fedor retry` resets the counts of one issue. When the dispatcher loop is
running, the task continues on the next heartbeat. The dispatcher never
deploys, rolls back, or resets the operator's checkout.

Worktrees live under `~/.fedor/<instance>/worktrees/`.

### Several instances

Several dispatchers may serve one repository. They share small records in it,
as git refs outside branches and tags. The refs start no CI and stand in no
list of branches. Reading and writing them costs no request of the GitHub API.

| Ref                           | Holds                                                             |
| ----------------------------- | ----------------------------------------------------------------- |
| `refs/fedor/claims/<issue>`   | The owner of the task, its last safe state, and writes under way  |
| `refs/fedor/instances/<name>` | The labels that the instance takes, and when it was last active   |
| `refs/fedor/roles/<role>`     | The instance that has the role `general`, `landing`, or `ingress` |

Every change is a push that GitHub takes only when the ref still has the
expected value, so one of two instances wins. The records name no path, no
machine, and no secret. When they cannot be read, the heartbeat changes
nothing on GitHub. Each record carries the number of its format. A dispatcher
that meets a newer number changes no record and takes no new ticket until its
machine is updated.

- **Claim.** The record comes first, then the label `1. claimed` and a comment
  with the name of the instance, then the worktree. After a restart an
  instance goes on only with the tasks whose claim names it. The label alone
  gives nothing.
- **Who takes what.** An instance takes the tickets with a label from
  `takeLabels`. The general one takes the rest, and the tickets of a
  specialist that has been silent for a day. An instance that was silent itself
  takes new tickets only after it has renewed its own record.
- **Roles.** The first instance of a repository gets every role. `landing`
  merges for all: an owner checks its task, writes the exact commit to the
  claim, and the landing instance takes it into the one queue. A failure goes
  back to the owner. `general` also repairs `.fedor/`. The collectors of the
  instance with the role `ingress` are the only ones that open issues. A role moves only with
  `fedor init --roles`, `fedor tune --roles`, or `fedor remove`.
- **Silence.** A running instance renews its record every hour, also when it is
  paused. After a day without that, its open tasks get `needs-input` and one
  comment. Nobody else takes them.
- **Transfer.** A person with write access comments `/transfer <instance>` on
  the ticket. The old owner stops its agent, sends unsent work to the
  branch `<branch>-<instance>-<generation>`, and names the new owner in one
  change. The next agent is told about that branch. An owner that was off
  sends the branch when it returns. A write without an answer keeps
  the transfer waiting, and a comment says so. The same command once more
  accepts that this write may still arrive. `/transfer` with the name of the
  owner cancels a transfer that waits.

### Review and landing

A revision that the agent finished is published as a draft when CI or the
separate review is on. The dispatcher makes it ready only after both passed
on that exact head. It never makes a draft ready that a person set, and it
never makes one ready to start CI: a workflow that skips drafts is reported.

The separate review (`review.enabled`) runs in a worktree of its own that is
thrown away. The dispatcher posts the findings on the pull request. Blocking
ones go to the agent of the task, for at most `reviewRounds` rounds. After
that a person decides.

A person with write access asks to merge with `fedor land`, `/land`, or the
`land` label, on the ticket or on its pull request. The request stays through
fixes and new commits. Removing the label or `fedor land <number> --cancel`
takes it back. With `landing.mode: auto` no request is needed, and the path
lists under `ship` say what still waits for a person.

Before a merge the dispatcher checks the exact head: not a draft, the same
base branch, green CI, a clear review, approvals and requested changes, the
other required checks, and green checks of the base branch. When something is
missing, one comment says what, and the merge goes on by itself later. The
rules of the base branch come from the last read of the configuration. When
several rule sets apply, the strictest value counts, and the required checks of
all of them are needed. A check that was skipped or is neutral counts as passed,
as it does on GitHub. Only
GitHub's own merge queue is looked up before each merge, because the
dispatcher does not support it.

- `landing.method: queue` joins up to five waiting tasks on the base branch,
  pushes the result to the branch `merge-queue`, waits for CI there, and
  pushes that tested commit to the base branch. The workflow must run on
  pushes to `merge-queue`. When the base branch moves, the batch is built
  again. When a batch fails, its parts are checked on the same base, so only
  a task that fails alone goes back to its agent.
- `landing.method: pull-request` asks GitHub for an ordinary merge of the
  expected head, and brings the base branch in first when GitHub asks for it.

A merge that GitHub did not confirm is looked up on GitHub before anything
else happens to the task. When a rule or a hook refuses the push, or CI does
not run on `merge-queue`, the tasks get `needs-input`, and the queue goes on
with the others. After the reason is gone, `/land` tries again. The
dispatcher starts no release. `templates/.github/workflows/release.yml` is a
release on a schedule for a repository that wants one.

### Machine

The machine is the host OS and filesystem that runs dispatcher processes.

One machine can run many dispatchers for different repositories. Each needs:

- its own instance directory under `~/.fedor/<instance>/`
- its own service label derived from the instance name
- its own worktree home and state directory
- credentials for GitHub and the chosen harness

The dispatchers of a machine share `~/.fedor/machine/`. There is no service
behind it. Every change takes a short lock and replaces the file as a whole.

- `settings.json` holds the limit of agent sessions, the GitHub reserve, and
  the switch of self-improvement.
- `agents.json` holds the places. An instance reserves a place before it
  starts a session of any kind: work, planning, review, the comparison and
  repair of `.fedor/`, self-heal, or self-improvement. Then the place names the
  process and its start time. Only the confirmed end of the session frees it,
  so a restart of the service frees nothing. A free place goes to the waiting
  instance that got one longest ago. When the file is damaged, it is built
  again from the state of the instances, and no session starts before that.
- `github/<account>.json` holds the remaining requests of one GitHub account,
  apart for REST and GraphQL. Below the reserve no instance takes a new
  ticket. When GitHub refuses, all instances of the account send nothing until
  the reset time, and no retry is spent.
- `improve/` is a clone of the dispatcher's own repository. Self-improvement
  is off by default. Once a day one session reads the metrics of all instances
  and fixes one problem of the dispatcher there. The result is a pull request.
  Without the right to push, it stops and `fedor status` says why. No service
  runs from this clone.

After each tick an instance rewrites `~/.fedor/<instance>/metrics/current.prom`
in Prometheus text format and copies it to
`~/.fedor/machine/metrics/<instance>.prom`. The counters survive a restart. A
failed write is logged and fails no tick. Fedor does not run Prometheus. The
operator collects those files. The names and meanings are on
[metrics](user/metrics.md).

`fedor dashboard` serves one page to this machine while the command runs. The
page shows the machine and its instances: places, health, tasks, the merge
queue, the tickets that wait, the main metrics, and the end of the log. It
reads the files above every two seconds while somebody looks, and sends
nothing to GitHub. So it leaves out what only GitHub knows, such as the roles
and the instances of other machines. It has no request that changes anything.
`fedor dashboard --text` shows the same in the terminal and follows the changes
there. In a pipe it prints once.
The server is in `internal/dashboard`. The snapshot and the text form are in
`internal/cli/dashboard*.go`. The page is in `dashboard/`, and its principles
and gates are in [dashboard/AGENTS.md](../dashboard/AGENTS.md).

Two instances of one repository may use the same checkout or their own. Each
keeps its worktrees in its own directory.

### Versions and updates

A release is one archive for each platform, built and published by
`.github/workflows/release.yml` once a day or by button. It takes the newest
commit of `main` whose checks passed, and releases nothing when no part of a
release has changed. GitHub attests that this workflow built the archive.
`install.sh` and the dispatcher check that attestation through `gh` before they
unpack anything. A release that is marked as a pre-release on GitHub is
withdrawn: a waiting machine skips it, and a machine that runs it takes the next
one without the delay.

Once an hour one service of the machine starts a separate process that looks for
a release. The process moves all services of the machine together:

1. It installs the version beside the present one and asks it whether it can
   read the settings and the state of every instance. A "no" becomes one issue
   with `needs-input` in the repository of that instance, and the machine keeps
   its version.
2. It opens a switch in `machine/update.json`. Every service finishes its short
   jobs, stops writing, and says so. Agent sessions go on. Commands that change
   something refuse until the switch ends.
3. It copies the settings and state files, lets the new version convert them,
   and makes that version the current one.
4. Every service becomes the new version in place, reads its state, and
   answers. Nothing is written to GitHub before all have answered.
5. The switch is committed. If a service reports a problem, starts three times
   without an answer, or needs more than ten minutes, the earlier version and
   the copied files come back, and the failed release is skipped. Worktrees,
   results of sessions, and GitHub are never rolled back.

A switch whose process ended is finished by a service or by the next start of
`fedor`. A stopped, paused, or disabled service stays as it was. A dispatcher
that runs from a checkout holds during a switch and keeps its own program.

A build from a checkout is installed as `dev-<hash>` when it connects a
repository. It follows no release until `fedor update` installs one.

## How a piece of work moves

1. A person creates a GitHub issue, or an Ingress collector does.
2. The issue becomes ready (`go`, or an explicit start).
3. An instance that it fits and that has free capacity claims it and opens a
   slot.
4. The harness session works in the slot worktree.
5. `outcome.json` asks the dispatcher to publish, wait, or park.
6. CI runs when that block is on. The slot receives the run id, failed
   check names, and the failed logs. Green checks and, when that block is
   on, a clear review make the draft ready. The merge waits for a request.
   With CI off, a person merges on GitHub.
7. After a merge, the next heartbeat can finish a closed issue and
   remove the worktree.

The dispatcher keeps this loop running. People still decide product
questions, approve plans when required, and land work when the SDLC asks
for a human.

## Related docs

- [user/README.md](user/README.md) — user documentation for operators and teams
- [configuration.md](configuration.md) — layers, files, and instance paths
- [decisions/](decisions/README.md) — choices that direct later work
- [plans/](plans/README.md) — planned and running changes to the dispatcher
- [../README.md](../README.md) — install and run
- [../AGENTS.md](../AGENTS.md) — instructions for agents changing this dispatcher

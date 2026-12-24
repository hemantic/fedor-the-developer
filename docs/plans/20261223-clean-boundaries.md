---
title: Clean boundaries
summary: The dispatcher works with any stack through the repository's commands and CI, and collects outside problems through the harness.
status: approved
updated: 2026-12-24
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
  - 20261223-no-dead-ends.md
  - 20261223-choosing-work.md
  - 20261223-machine-level.md
  - 20261223-cli-harness-adapters.md
  - 20261223-review-and-landing.md
decisions:
  - 20261223-tools-and-deployment-belong-to-the-repository.md
  - 20261223-collecting-work-through-the-harness.md
  - 20261223-minimal-first-start-without-labels-or-ci.md
  - 20261223-ci-failures-need-evidence.md
  - 20261223-availability-dashboard-is-separate.md
  - 20261224-dev-server-belongs-to-the-application.md
  - 20261224-ingress-noise-filters-and-broken-base-limit.md
---

# Clean boundaries

## Goal

A repository in any language works with the dispatcher without changes to the dispatcher's
code. Problems from outside systems become issues through whatever harness the operator
uses, on macOS and Linux.

## Current state

From the code read on 2026-12-23. Nothing was run.

Tools of one stack, in `packages/dispatch/lib/`:

- `publish.js` and `composer-vendor.js` check and repair Composer packages when
  `composerVendorGate` is on.
- `land.js` looks for Pint and Rector in the queue's worktree, and runs the preparation
  when they are missing. In a project without them this repeats every time.
- `mq-failure.js` recognizes failures by the words Pint, Rector, and `composer audit`, and
  runs `make format` itself.
- Prompts in `agent.js` and messages in `tick.js` name `make format`,
  `make setup-worktree`, and Composer. The review prompt names tracks and a file of one
  project.
- `dev.js` starts a dev server, picks ports 8001 and 5173, writes an App URL into the
  slot and an issue comment, and treats commands that start with `make` differently.
  `cli.js stop-dev` stops it. `cleanup-orphans.js` stops only `php -S` and Vite.

Collectors, in `packages/intake/lib/`:

- `mcp.js` connects to MCP servers itself, with Cursor's files and login.
- `sentry.js` moves its cursor past issues that it skipped for the event threshold or the
  limit of open tickets. They never come back. It drops `chrome-extension` frames and
  `ResizeObserver loop` errors by patterns written in the code.
- `quality.js` runs although it is disabled, counts PHPStan exceptions, and ignores its
  settings. Its issue is opened even when `maxOpen` is reached.
- `issues.js` looks only for open issues, so a problem whose issue was closed gets a new
  one on a later check.
- Tickets from Sentry, Aikido, and `quality.js`, and application alerts from Grafana, get
  `go`.
- `ship-gate.js` has the directories of one Laravel application in its code.
- The service installs only through launchd.

Other:

- `improve.js` can start an agent in the project's main checkout.
- `GitHubPort` in `adapters/github.js` is not used.

## Scope

Included: the points above.

Left out: the deploy train, which [Safety and work retention](20261223-safety-and-work-retention.md)
removes, the release request ([Review and landing](20261223-review-and-landing.md)), and
collectors for other systems.

## Design

### Commands of the repository

`.fedor/project.json` can name commands to prepare a worktree, format, and check before
publishing. All are empty by default, and an empty one is skipped.

- The preparation also runs again after the dispatcher merges the base branch into a
  worktree, because dependencies may have changed. It has to be safe to repeat. This
  replaces the Composer check.
- The dev server
  [belongs to the application](../decisions/20261224-dev-server-belongs-to-the-application.md).
  The dispatcher does not start or stop it, choose ports, or write an App URL. If the
  agent needs a running application, the repository's instructions say how.
- The dispatcher remembers the processes that it started, and stops those. It does not
  search by name.

### Failures in CI

Use the evidence contract from [No dead ends](20261223-no-dead-ends.md#ci)
and the batch diagnosis from [Review and landing](20261223-review-and-landing.md#queue).
This stage removes stack-specific log matching; it does not introduce a
second classifier. Repeated check failures may be inherited, infrastructure,
candidate-specific, or unresolved. Only comparable evidence confirms the
cause. The agent can inspect the logs; the queue runs no stack-specific
tools in its worktree.

### Automatic landing

The lists of paths in the ship gate come only from `.fedor/process.json`: forbidden paths,
paths that count as tests, and dependency files. `landing.mode: auto` without these lists
is a settings error, so that a missing list never means that everything may land.

The ship gate runs in the dispatcher's service, next to the queue. The collectors' service
only reads sources and opens issues.

### A check of a source

1. When the time has come, one hour after the last check by default, the service starts a
   session through the harness adapter. It takes a place in the machine's limit.
2. The session starts in an empty directory of the instance, without the project's code,
   and with the narrowest permissions that still reach the source. The prompt has the
   scope from `.fedor/ingress.json` and asks only for reading.
3. The session returns whether the source answered, and a list: identifier, link, short
   title, place, level, number of events, and the times first and last seen.
4. The script checks the form, and that links belong to the configured system. It cleans
   the titles, as today, and opens issues within the limit of open ones.

A list is accepted only if the session says that the source answered. A failure follows
the common retry rule with its own settings. When the retries are used up, one issue with
`needs-input` reports a source-specific problem, for example an expired
Sentry login when the harness and repository are reachable. Harness and
repository outages are not a source result; dashboard presentation of those
outages is left to a separate plan.

| Source  | Asked for                                                                   |
| ------- | --------------------------------------------------------------------------- |
| Sentry  | Unresolved production issues with events in the last seven days             |
| Grafana | Alerts of this application that fire now or have fired since the last check |
| Aikido  | Open findings of the configured levels                                      |

Repository scope lives in `.fedor/ingress.json`. Defaults that the repository
may leave unset:

| Field                 | Default                         |
| --------------------- | ------------------------------- |
| Sentry `host`         | `https://sentry.io`             |
| Sentry `minEvents`    | `1`                             |
| Aikido `severities`   | `critical`, `high`              |
| `noise` for each source | Empty list of patterns        |
| `start` for each source | `manual`                      |
| Check interval        | One hour after the last check   |
| Instance `maxOpen`    | `20`                            |

`noise` lists patterns that mark a source's problems as noise, such as
`ResizeObserver loop`. The script drops matching problems before it opens
issues. The dispatcher has no built-in patterns, as
[Ingress noise filters](../decisions/20261224-ingress-noise-filters-and-broken-base-limit.md)
requires.

The instance setting `enabled` decides whether that collector runs. A missing
MCP, or a source that stops answering, is a source error, never an empty list.

Sentry's window overlaps between checks, so a skipped issue is seen again while it is
active.

### Starting and repeating

`.fedor/ingress.json` has `start` for each source: `manual` (default) or `auto`. With
`auto`, the issue also gets what the repository's start rule needs. Collected issues no
longer get `ship:auto` or `ship:review`.

Every issue carries the identifier of its problem, and closed issues are searched too:

- **Open issue.** The dispatcher updates its one comment, as today.
- **Closed as not planned.** The problem gets no new issue.
- **Closed as completed.** If the source still reports the problem seven days later, a new
  issue links to the old one. The pause leaves time to release the fix.

### Broken base branch

This source replaces `quality.js`. It needs only GitHub, so it starts no session.
When the configured CI gives evidence of a broken base branch, one issue names
the failed checks and the run. Unknown results and unavailable GitHub are not
proof that the base is broken. Tasks that wait for the base branch link to
that issue. If the checks pass again before anybody has started on the issue,
the dispatcher closes it.

This issue is opened even when `maxOpen` is reached, and does not count toward it.

With CI off, this source is off.

### The service

The collectors' service uses the same code as the dispatcher's to install
under launchd and systemd. It is installed only when a source is enabled.
It registers its instance identity, paused state, pending work, and
worker lifecycle with the same service management as dispatch. Its
harness sessions use the shared machine limit from stage 5.

Stage 6 verifies install, pause, and reboot recovery. It also exposes the
service and its pending issue writes to the updater; stage 10 owns
`fedor update` and verifies the version switch across both services.
An interrupted check cannot treat an uncommitted source cursor as final
or create another issue without looking up its existing problem identifier.

### Improving a project's process

It is off by default. When it is on, the dispatcher reads its metrics once a day. For the largest problem in the
project's process it opens one issue with the numbers, without the start label and without
an agent session. While that issue is open, it opens no other.

## Steps

- [ ] Try a session that reads Sentry, Grafana, and Aikido without a person, in each
      harness that is available. Record what an expired login looks like, and what one
      check costs.
- [ ] Remove Composer, Pint, Rector, and `make` from publishing, the queue, prompts, and
      messages. Run the preparation again after a merge of the base branch.
- [ ] Remove stack-specific matching and consume the shared CI diagnosis.
- [ ] Remove the dev server: `dev.js`, `stop-dev`, ports, the App URL, and
      `devCommand` and `stopDevCommand`. Stop only processes that the dispatcher started.
- [ ] Take the lists of the ship gate from the settings, and move the gate to the
      dispatcher's service.
- [ ] Write the existing commands and lists of connected repositories into their
      `.fedor/`, before the built-in ones are removed.
- [ ] Add a test that fails when code, prompts, or defaults of the dispatcher name a tool.
- [ ] Read sources through harness sessions, and remove `mcp.js`, `cursor-auth.js`, and
      the REST access.
- [ ] Add `start` for each source, and the rules for closed issues.
- [ ] Add `noise` for each source. Write today's Sentry patterns into the
      `.fedor/ingress.json` of connected repositories, then remove them from the code.
- [ ] Replace `quality.js` with the source for the base branch.
- [ ] Install the collectors' service on Linux and register its pending
      writes and pause state for shared service management.
- [ ] Turn improvements of a project's process into issues.
- [ ] Remove `GitHubPort`.
- [ ] Check in setup that the harness reaches each chosen source, and ask about automatic
      start.
- [ ] Update `AGENTS.md`, `README.md`, `docs/architecture.md`, `docs/configuration.md`,
      and `skills/intake-loop`.

## Acceptance

- [ ] A repository without PHP and without a `Makefile` takes a ticket to a landed pull
      request through settings alone.
- [ ] A connected PHP repository works as before, with its tools named only in its own
      files.
- [ ] A shared check failing on multiple candidates is not classified from
      a check name or a stack-specific log phrase.
- [ ] `landing.mode: auto` without lists of paths lands nothing and is reported.
- [ ] Each source works with a harness other than Cursor.
- [ ] A new Sentry issue becomes a GitHub issue that starts nothing. With `start: auto` it
      is taken without a person.
- [ ] With no repository override, Sentry uses `https://sentry.io` and `minEvents` 1,
      Aikido uses `critical` and `high`, each source starts `manual`, and a check
      runs one hour after the last one.
- [ ] A Sentry issue below the threshold gets its GitHub issue after it passes the
      threshold.
- [ ] An expired source login leads to one issue with `needs-input` when the
      harness and GitHub are reachable, and is never taken for an empty list.
- [ ] A problem closed as not planned gets no second issue.
- [ ] Failing CI on the base branch leads to one issue, also when `maxOpen` is
      reached, and no source runs when it is disabled.
- [ ] A Sentry problem that matches a `noise` pattern gets no issue. With an empty
      list, nothing is dropped.
- [ ] The dispatcher starts no dev server, holds no ports, and writes no App URL.
- [ ] Both services install, pause and restart after a reboot on Linux and
      macOS. With the machine quota full, a collector cannot start another
      session. A collector with a pending write can be identified for
      reconciliation at restart without opening a second issue.
- [ ] No session of the dispatcher works in the operator's checkout.

## Progress

- 2026-12-23: Draft written after the operator settled tools, deployment, and collectors.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Replaced the local CI heuristics with the shared evidence
  contract; left availability dashboard design outside this stage.
- 2026-12-23: Made the shared machine limit a prerequisite and assigned
  cross-service update acceptance to stage 10.
- 2026-12-23: User documentation now has the Sentry path: harness login,
  repository scope, instance collector, CI, automatic landing with path
  lists, and merge to the base branch. Deploy after merge stays with CI.
- 2026-12-23: User documentation states collector defaults: hourly checks,
  `start: manual`, Sentry `minEvents` 1, and process-improvement issues off.
  This plan now lists those values.
- 2026-12-24: The operator settled that the dev server belongs to the
  application, that noise patterns are repository Ingress settings, and that
  the broken base branch issue ignores `maxOpen`. The plan stays approved.

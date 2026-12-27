---
title: Machine level
summary: Dispatchers on one machine share an agent limit and a GitHub budget, and appear in one status.
status: done
updated: 2026-12-27
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
  - 20261223-no-dead-ends.md
decisions:
  - 20261223-dispatchers-on-one-machine.md
  - 20261223-instance-identity-and-limits.md
  - 20261224-dev-server-belongs-to-the-application.md
---

# Machine level

## Goal

An operator can add dispatchers for more repositories without overloading the machine or
the GitHub account, and sees all of them in one place.

## Current state

From the code read on 2026-12-23. Nothing was run.

- `maxSlots` is read by each service for itself. Three services can start 15
  agents.
- A used-up GitHub budget is stored in the registry of one service (`noteRateLimit` in
  registry). The others find out by their own failed requests. Nobody slows down
  before the budget ends.
- `choosePort` checks that nobody listens on a port. Two tasks that start at
  the same moment can choose the same one. The dev server
  [belongs to the application](../decisions/20261224-dev-server-belongs-to-the-application.md),
  so this stage does not fix that; [Clean boundaries](20261223-clean-boundaries.md)
  removes it.
- Each project has a daily improvement service. For a problem in the dispatcher it starts
  an agent directly in the dispatcher's checkout and tells it to create a branch there
  (improve). All services run from that checkout.
- Status shows one project.

## Scope

Included: the points above.

Left out: installing from a version (stage 0), updates
([Distribution and updates](20261223-distribution-and-updates.md)), instances of one repository
([Owned claims](20261223-owned-claims.md)), and improvements of a project's own process
(stage 6). Dependencies between repositories need nothing here, because
[Choosing work](20261223-choosing-work.md) reads them from GitHub.

## Design

### Shared files

```text
~/.fedor/machine/
  settings.json     agent limit, GitHub reserve, self-improvement on or off
  agents.json       running sessions, and instances that wait for a place
  github/           budget for each account
  metrics/          one Prometheus text file per instance
```

The `metrics/` files are copies of each instance's Prometheus text. They
are not part of the locked machine state below. See
[Prometheus metrics](20261224-prometheus-metrics.md).

Every change takes a short lock, the one repaired in [No dead ends](20261223-no-dead-ends.md),
and replaces the file as a whole. A reserved place names the instance and launch;
once the session starts, the entry identifies the actual session. A local
runner's process identity includes its start time. A service PID identifies the
service, not the session, and its disappearance does not free the place.

If a file is damaged, it is rebuilt from the state of the instances and the running
sessions. Until then no new session starts, and running ones continue.

### Agent limit

The machine limit is five by default. Setup offers to change it. Each instance
still has its own task limit, five by default, and that limit works inside the
machine limit. The machine limit counts running sessions of all kinds: work, planning, review, repair of the
queue, self-heal, and self-improvement. A task that waits for CI or a person uses no
place. Sessions that people run in a chat are not counted.

An instance that needs a place takes a free one, or registers and waits. A freed place
goes to the waiting instance that got one longest ago. Within an instance, started tasks
come before new tickets.

After a service restart, reconcile reserved places against the saved runs before
releasing them. An ended session frees its place. An unknown session keeps its
place until its outcome can be checked; the status says what is unresolved.
This keeps the machine limit valid across the service restarts required by
[Distribution and updates](20261223-distribution-and-updates.md).

Lowering the limit stops no session. New ones wait until the number falls below it.

### GitHub budget

After each request the instance stores what GitHub reports as remaining, and when it
resets. This includes what agents and the operator spend under the same account. The two
kinds of requests that the dispatcher uses, GraphQL and REST, have separate budgets.

- **Below the reserve**, 20% by default, no new tickets are taken.
- **Used up**, or refused for too many requests at once, all instances of the account wait
  until the time GitHub gives. This uses no retries.

### Status

`fedor status` without an instance shows every instance on the machine: repository, state,
tasks, skipped tickets with the reason they were not taken, and what waits for a
person. It also shows whether each service is running, whether claiming is on,
whether the services start at login, which agent sessions are running, the used
places, the GitHub budget, and the installed version. Fleet pause, stop, and
disable are in [Fleet commands](20261224-fleet-commands.md). With `--instance` it shows one in detail, including whether each
collector is enabled and running, which specialization file is connected, and
what was declined during setup.

### Self-improvement

One timer per machine replaces the ones per project. When it is on, it reads the metrics
of all instances, chooses one problem of the dispatcher, and works in its own clone under
`~/.fedor/machine/`. The result is a pull request in the dispatcher's repository. Metrics
of projects are not copied there, as today.

If the account may not push there, the run stops and the status says why.

## Model

Quint module: `spec/quint/machine.qnt`. Prefix: `ML`. Bounds: one machine,
three instances, machine limit 2, instance limit 2, four tasks, one
account.

### State

| Variable              | Meaning                                                                                  | Owner        |
| --------------------- | ---------------------------------------------------------------------------------------- | ------------ |
| `limit`               | Machine limit; can be lowered at any time                                                | Machine file |
| `places`              | Entries: instance, launch, kind, and `reserved` or a session with its pid and start time | Machine file |
| `waiting`             | Instances waiting for a place, with the time each last got one                           | Machine file |
| `fileState`           | `ok`, `damaged`, or `rebuilding`                                                         | Machine file |
| `service[i]`          | Up or down                                                                               | Environment  |
| `session[s]`          | Live or ended; a chat session is not in `places`                                         | Session      |
| `budget[a][api]`      | Last known remaining and reset time, per account and for GraphQL and REST                | Machine file |
| `ghRemaining[a][api]` | The real remaining, which people and agents also spend                                   | GitHub       |

### Actions

- `requestPlace(i, kind, launch)`: under AS3. Takes a free place, or joins
  `waiting`. Started tasks of `i` go before its new tickets.
- `startSession(i, launch)`: turns a reserved place into a session entry.
- `endSession(s)`: the session ends.
- `freePlace(s)`: only for a session confirmed ended. The place goes to the
  waiting instance that got one longest ago.
- `takeTurn(i)`: a waiting instance takes a free place itself when it is the
  one that got a place longest ago. A freed place is never given to an
  instance that is down or silent.
- `expireWait(i)`: the wish of an instance that no longer renews it ends, so it
  does not hold up the others.
- `serviceCrash(i)`, `serviceRestart(i)`: a restart reconciles its places
  against saved runs before freeing any.
- `damageFile`, `rebuild`: rebuild from instance state and live sessions.
- `lowerLimit(n)`: stops no session.
- `ghRequest(i, api)`: records the remaining and reset time GitHub reports.
- `rateLimited(i, api)`: records exhaustion for the account until reset.

### Environment

FM1, FM4, FM5, FM7, AS3. People and agents spend the account's budget.

### Invariants

- **ML-I1 `machineLimit`.** No new place is given while the number of
  places is at or above `limit`.
- **ML-I2 `instanceLimit`.** An instance never holds more places than its
  own limit.
- **ML-I3 `placeFollowsSession`.** A place is freed only when its session
  is confirmed ended. A service crash or restart frees nothing by itself.
- **ML-I4 `oldestWaiterFirst`.** A freed place goes to the waiting instance
  that got one longest ago.
- **ML-I5 `damagedFileBlocksStarts`.** While the file is damaged or being
  rebuilt, no session starts and none is stopped.
- **ML-I6 `reserveStopsClaims`.** Below the reserve, no ticket is claimed;
  started tasks continue.
- **ML-I7 `exhaustionIsShared`.** After any instance records exhaustion for
  an account and API, no instance of that account sends a request on that
  API before the reset time.
- **ML-I8.** Removed: ports belong to the application, as
  [the decision](../decisions/20261224-dev-server-belongs-to-the-application.md)
  says.
- **ML-I9 `chatNotCounted`.** Chat sessions take no place.
- **ML-I10 `everyKindCounts`.** Work, planning, review, queue repair,
  self-heal, and self-improvement sessions each take a place.

### Liveness

- **ML-L1 `noStarvation`** (F1, F3, F4). An instance that waits for a place
  eventually gets one, or its wish ends because it stopped renewing it.
- **ML-L2 `fileRebuilt`** (F1). A damaged file is eventually rebuilt.

### Witnesses

- **ML-W1 `allInstancesServed`.** Each of three instances runs a session.

### Scenarios

| ID    | Acceptance item                                                            | Checked by                  |
| ----- | -------------------------------------------------------------------------- | --------------------------- |
| ML-S1 | Three instances with many tickets never exceed the limit; each gets places | ML-I1, ML-L1, ML-W1         |
| ML-S2 | After a forced stop a live session still counts; ended ones free places    | Test; ML-I3                 |
| ML-S3 | Below the reserve nothing is claimed; started tasks finish                 | Test; ML-I6                 |
| ML-S4 | One instance meets exhaustion; the others send nothing until reset         | ML-I7                       |
| ML-S5 | Removed with ML-I8                                                         | —                           |
| ML-S6 | With no override, five per machine and per instance                        | Test with default constants |

### Not modeled

Switching the branch of a dispatcher checkout, the self-improvement clone,
the status output, and the Prometheus files.

## Steps

- [x] Add the shared files with their lock and rebuilding.
- [x] Count sessions of all kinds, and add the machine's limit with turns.
- [x] Share the GitHub budget, with the reserve.
- [x] Add the status of the whole machine.
- [x] Replace the improvement services of projects with one per machine, off by default.
      When an existing installation has one, ask the operator.
- [x] Ask for the machine's limit in the setup skill, and update the docs.

## Acceptance

- [x] Three instances with ten ready tickets each never run more than five sessions, and
      each of them gets places.
- [x] After a forced service stop, a surviving session still counts and can be
      recovered. Sessions confirmed ended free their places, and other instances
      can use the freed places.
- [x] With the budget below the reserve, no ticket is taken, and started tasks finish.
- [x] When one instance meets a used-up budget, the others of that account send no
      requests until the reset.
- [x] Switching the branch in a checkout of this repository changes nothing for running
      services.
- [x] Self-improvement never changes files that a service runs from.
- [x] One command shows all instances.
- [x] With no override, the machine and each instance allow five concurrent
      tasks or sessions, and status names a skipped ticket with its reason.

## Progress

- 2026-12-23: Draft written after the operator settled how instances share a machine.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Updates moved to
  [Distribution and updates](20261223-distribution-and-updates.md). The plan stays approved.
- 2026-12-23: Distinguished the life of a service process from the life of a
  session for quota recovery.
- 2026-12-23: User documentation states the machine session limit of five and
  that a skipped ticket is visible in `fedor status`. This plan now states
  those defaults and status fields.
- 2026-12-24: Status also shows whether each service is running, whether
  claiming is on, login start, and running sessions. Fleet pause, stop,
  and disable are in [Fleet commands](20261224-fleet-commands.md). The
  plan stays approved.
- 2026-12-24: The machine directory also holds one Prometheus text file
  per instance. The plan stays approved.
- 2026-12-24: The operator settled that the dev server belongs to the
  application. Ports, `ports.json`, and their step and acceptance are
  removed. The plan stays approved.
- 2026-12-24: Added the Model section for the Quint model. Goal and scope
  are unchanged. Ports left the model with the dev server: ML-I8 and ML-S5
  are removed and their IDs are not reused. The plan stays approved.
- 2026-12-26: Built. The shared places, the GitHub budget with its reserve, the
  status of the machine, and self-improvement work, with tests on real git
  repositories, live processes, and a stand-in for GitHub.
  - Three instances with ten tickets each stay within five sessions, and each
    gets places.
  - A session that started right before the service was killed is found by its
    place, so it does not start twice.
  - Self-improvement was tried with a stand-in for the agent and for the
    dispatcher's repository. No session has worked on the real one.
  - No released installation has an improvement service per project, so there
    is nothing to ask the operator about. The settings `improveHour` and
    `improveIntervalMs` of an instance are gone: the run is once a day.
  - The status shows collectors when they exist, with
    [Clean boundaries](20261223-clean-boundaries.md).
  - A place that was reserved by a service which was then killed and never
    started again stays taken. The status names it as a session that is not
    known, and `fedor remove` frees it.

  Services still run from `dist/fedor` or wherever the program was installed.
  That they never run from a checkout comes with
  [Distribution and updates](20261223-distribution-and-updates.md), so that
  acceptance item stays open.
- 2026-12-27: Services start `~/.fedor/bin/fedor`, which runs a copy under
  `~/.fedor/app/`. A build from a checkout is copied there when it connects a
  repository, so switching the branch of that checkout changes nothing for
  running services. That was the last open item.

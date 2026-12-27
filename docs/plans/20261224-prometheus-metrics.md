---
title: Prometheus metrics
summary: Each instance writes a Prometheus text file of its agent work, the machine keeps one directory of those files, and the operator collects them.
status: done
updated: 2026-12-26
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
decisions:
  - 20261223-one-command-and-strict-settings.md
  - 20261223-availability-dashboard-is-separate.md
---

# Prometheus metrics

## Goal

An operator can point a Prometheus textfile collector at one directory and
read every instance's agent work. Every metric in that file has a documented
name, type, labels, and meaning. Fedor does not run Prometheus or ship a
dashboard.

## Current state

Checked on 2026-12-24 by reading the metrics modules and the documents.
No command was run.

- The dispatcher already writes a Prometheus text file. The names start
  with `dispatch_`. There is no `instance` label.
- The file lives under the worktree home of the current checkout, not
  under `~/.fedor/<repo>-<hash>/`.
- The same directory holds counters, a task journal, a run journal, a
  health snapshot, and an observation snapshot. Those files are for the
  service. Prometheus needs only the text file.
- Ingress does not write these metrics. Grafana collection reads
  Grafana's own alert API. That is a different path.
- There is no HTTP `/metrics` endpoint and no bundled Prometheus,
  node_exporter, or dashboard.
- [One command and strict settings](../decisions/20261223-one-command-and-strict-settings.md)
  says the Prometheus file stays and is documented, and that collecting
  it and dashboards are left to the operator.
- [Availability dashboard is planned separately](../decisions/20261223-availability-dashboard-is-separate.md)
  keeps harness and repository outage dashboards out of the current
  stages.
- The user page is [metrics](../user/metrics.md). It names the paths and
  the groups. The full catalog is in this plan and on that page.

## Scope

Included: the instance file, the machine directory of copies, the
`instance` label, the catalog of metric names and meanings, the user
page, and the operator's collector.

Left out: running Prometheus, shipping dashboards or alert rules, an HTTP
exporter, renaming `dispatch_*`, and treating Grafana Ingress as this
export. How the file is written, locked, or copied is left to the
implementation.

## Design

The accepted metrics rule is point 6 of
[One command and strict settings](../decisions/20261223-one-command-and-strict-settings.md).

### Files

Each instance rewrites `~/.fedor/<instance>/metrics/current.prom` on a
tick. The same text is copied to
`~/.fedor/machine/metrics/<instance>.prom`, so one collector directory
covers the machine. A stopped service leaves the last file in place:
`dispatch_metrics_generated_unixtime` then stops moving.

The file is Prometheus text exposition. Each metric has `# HELP` and
`# TYPE`. Gauge values are the current snapshot. Counter values only
grow, and they survive a restart of the service.

Every series carries `instance="<name>"`. Secrets, ticket titles, ticket
bodies, and agent transcripts are not written. Issue numbers may appear
as labels. A failure to write metrics does not fail the tick.

Prometheus does not read the files itself. The documented collector is
the node_exporter textfile collector, or Grafana Alloy, pointed at
`~/.fedor/machine/metrics`. Dashboards stay with the operator.

`fedor status --json` remains the agent view of the same state. The file
is for the operator's monitoring system.

### Shared labels

| Label      | Meaning                                                                                                                                                                                     |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `instance` | Name of the dispatcher instance, `<repo>-<hash>`                                                                                                                                            |
| `issue`    | GitHub issue number of the task                                                                                                                                                             |
| `phase`    | Slot phase: `provisioning`, `plan`, `awaiting_approve`, `implement`, `publishing`, `awaiting_ci`, `review`, `landing`, `needs_input`, `awaiting_series`, `blocked`, `cleanup`, or `unknown` |
| `owner`    | Who holds the slot: `sdk` when the dispatcher holds it, `chat` when the task was handed to a person                                                                                         |
| `gate`     | Last observed CI gate of the slot: `absent`, `pending`, `failed`, `green`, or `unknown`                                                                                                     |
| `class`    | CI failure class: `own`, `inherited`, `infra`, or `none` when the slot is waiting and no class is known                                                                                     |
| `prompt`   | Kind of harness session: `plan`, `plan-revision`, `implement`, `review`, `resume`, `follow-up`, `fix-ci`, `fix-conflict`, `conflict`, `fix-prepush`, `release`, or `unknown`                |
| `stage`    | Stage of a finished harness session, usually the same kind as `prompt`                                                                                                                      |
| `model`    | Model name reported for that session, or `unknown`                                                                                                                                          |
| `kind`     | For tokens: `input` or `output`. For self-heal launches: `agent` or `playbook`                                                                                                              |
| `result`   | Outcome of a tick, a publish, or a self-heal launch. Values are listed with the metric                                                                                                      |
| `step`     | Tick step that failed. Values are listed with the metric                                                                                                                                    |
| `status`   | For tasks: a work bucket. For the merge queue: an item status. Values are listed with the metric                                                                                            |
| `verdict`  | Health verdict: `progressing`, `idle_done`, `paused`, or `degraded`                                                                                                                         |

A counter series appears after the first recorded event of that label
set. A gauge is always present, except `dispatch_healthy` before the
first health check and `dispatch_graphql_nodes` when the last tick has
no estimate.

### Service life

| Metric                                | Type    | Labels                | Meaning                                                                                                                                      |
| ------------------------------------- | ------- | --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| `dispatch_up`                         | gauge   | `instance`            | `1` when the instance service process is alive, otherwise `0`                                                                                |
| `dispatch_metrics_generated_unixtime` | gauge   | `instance`            | Unix time when this file was last rewritten. Stops moving when the service stops                                                             |
| `dispatch_last_tick_unixtime`         | gauge   | `instance`            | Unix time of the last completed tick. `0` when no tick has completed                                                                         |
| `dispatch_tick_age_seconds`           | gauge   | `instance`            | Seconds since the last completed tick. `0` when no tick has completed                                                                        |
| `dispatch_tick_duration_seconds`      | gauge   | `instance`            | Duration of the last tick, in seconds                                                                                                        |
| `dispatch_ticks_total`                | counter | `instance`, `result`  | Completed ticks. `result` is `ok`, `error`, `lock_skip`, or `rate_limited`                                                                   |
| `dispatch_tick_errors_total`          | counter | `instance`, `step`    | Tick step failures. `step` is `fetch`, `reconcile`, `service`, `merge-queue`, `gc`, `status-comment`, `block`, `claim`, `tick`, or `unknown` |
| `dispatch_healthy`                    | gauge   | `instance`            | `1` when the last health verdict is not `degraded`, `0` when it is. Absent until the first health check                                      |
| `dispatch_health_checks_total`        | counter | `instance`, `verdict` | Health checks by verdict                                                                                                                     |

### Pauses and GitHub

| Metric                   | Type  | Labels     | Meaning                                                                                                        |
| ------------------------ | ----- | ---------- | -------------------------------------------------------------------------------------------------------------- |
| `dispatch_rate_limited`  | gauge | `instance` | `1` while a GitHub rate limit pauses ticks, otherwise `0`                                                      |
| `dispatch_sdk_paused`    | gauge | `instance` | `1` while new harness starts are paused after repeated infrastructure failures, otherwise `0`. The name stays  |
| `dispatch_main_guard`    | gauge | `instance` | `1` while the merge queue waits for the checks of the base branch, otherwise `0`                               |
| `dispatch_graphql_nodes` | gauge | `instance` | Estimated GitHub GraphQL cost of the last tick: the number of requests, each of which costs at least one point |

### Work in the instance

| Metric                       | Type  | Labels                       | Meaning                                                                                                                                                                                                                    |
| ---------------------------- | ----- | ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `dispatch_slots`             | gauge | `instance`, `phase`, `owner` | Number of slots in that phase and owner                                                                                                                                                                                    |
| `dispatch_tasks`             | gauge | `instance`, `status`         | Tasks by work bucket. `status` is `claimable`, `in_flight`, `awaiting_ci`, `needs_operator`, or `landing`                                                                                                                  |
| `dispatch_in_flight`         | gauge | `instance`                   | Slots that occupy a place of this instance                                                                                                                                                                                 |
| `dispatch_in_flight_max`     | gauge | `instance`                   | Place limit of this instance                                                                                                                                                                                               |
| `dispatch_claimable`         | gauge | `instance`                   | Open tasks that are ready to take and not yet claimed                                                                                                                                                                      |
| `dispatch_stall_slots`       | gauge | `instance`                   | Slots that occupy a place and have not progressed for the stall interval                                                                                                                                                   |
| `dispatch_gate_slots`        | gauge | `instance`, `gate`           | Slots by last observed CI gate                                                                                                                                                                                             |
| `dispatch_false_needs_input` | gauge | `instance`                   | Slots marked as waiting for a person whose CI gate is green and whose wait is a stale CI or retry-budget message. A real wait, such as a question, a series dependency, or a conflict with the base branch, is not counted |
| `dispatch_run_stale`         | gauge | `instance`                   | Harness sessions whose heartbeat is stale                                                                                                                                                                                  |
| `dispatch_outcome_invalid`   | gauge | `instance`                   | Slot result files that exist and cannot be read                                                                                                                                                                            |
| `dispatch_git_bare`          | gauge | `instance`                   | `1` when the instance checkout or the merge-queue worktree is a bare repository, otherwise `0`                                                                                                                             |

`needs_operator` counts slots in `awaiting_approve`, `needs_input`,
`awaiting_series`, `review`, and `blocked`. `in_flight` counts slots that
occupy a place: `provisioning`, `plan`, `implement`, `publishing`, and
`awaiting_ci`, except a slot handed to a person.

### CI

| Metric                         | Type    | Labels                               | Meaning                                                                                                                                                            |
| ------------------------------ | ------- | ------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `dispatch_awaiting_ci_seconds` | gauge   | `instance`, `issue`, `gate`, `class` | Seconds the slot of that issue has been waiting on CI                                                                                                              |
| `dispatch_ci_class_total`      | counter | `instance`, `class`                  | CI failures by class: `own` when the change itself failed, `inherited` when the base branch already failed the same way, `infra` when the check environment failed |
| `dispatch_ci_watchdog_total`   | counter | `instance`                           | Times the instance started CI again because it stayed silent past the watchdog interval                                                                            |

### Merge queue

| Metric                           | Type  | Labels               | Meaning                                                                                                  |
| -------------------------------- | ----- | -------------------- | -------------------------------------------------------------------------------------------------------- |
| `dispatch_mq_items`              | gauge | `instance`, `status` | Merge-queue items by status: `queued`, `building`, `testing`, `conflict`, `failed`, `done`, or `unknown` |
| `dispatch_mq_depth`              | gauge | `instance`           | Items still waiting in the queue, status `queued`                                                        |
| `dispatch_mq_oldest_age_seconds` | gauge | `instance`           | Age in seconds of the oldest unfinished queue item, or of the item now being landed                      |

### Agent work

| Metric                              | Type    | Labels                                        | Meaning                                                                                                                                                                                         |
| ----------------------------------- | ------- | --------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `dispatch_launches_total`           | counter | `instance`, `prompt`                          | Harness sessions started, by session kind                                                                                                                                                       |
| `dispatch_rework_total`             | counter | `instance`, `issue`, `prompt`                 | Sessions that return a task to work. `prompt` is `fix-ci`, `fix-conflict`, `resume`, `follow-up`, or `plan-revision`                                                                            |
| `dispatch_run_active_seconds_total` | counter | `instance`, `stage`, `model`                  | Seconds of finished harness sessions, by stage and model                                                                                                                                        |
| `dispatch_tokens_total`             | counter | `instance`, `issue`, `stage`, `model`, `kind` | Model tokens reported by the harness. `kind` is `input` or `output`                                                                                                                             |
| `dispatch_tokens_available`         | gauge   | `instance`                                    | `1` when any token count has been recorded, otherwise `0`. Distinguishes a harness that reports tokens from one that does not                                                                   |
| `dispatch_publish_total`            | counter | `instance`, `result`                          | Publish attempts. `result` is `ok`, `format-failed`, `prepush-failed`, `push-failed`, `pr-failed`, `vendor-infra-failed`, or `unknown`                                                          |
| `dispatch_heal_launches_total`      | counter | `instance`, `kind`, `result`                  | Self-heal attempts. `kind` is `playbook` or `agent`. `result` is `ok` for a playbook that fixed the finding, `spawned` when a heal session started, `skipped` when it did not start, or `error` |

`dispatch_awaiting_ci_seconds`, `dispatch_rework_total`, and
`dispatch_tokens_total` carry an issue number. They grow with the number
of tasks the instance has seen. The other metrics stay at instance level.

## Steps

- [x] Write the Prometheus file under the instance directory, with the
      catalog above and the `instance` label on every series.
- [x] Copy the same text to the machine metrics directory.
- [x] Keep a metrics write failure from failing a tick.
- [x] Keep `docs/user/metrics.md` equal to this catalog.
- [x] Check that two instances produce two files and that each series
      names its instance.

## Acceptance

- [x] An instance writes `~/.fedor/<instance>/metrics/current.prom`.
- [x] `~/.fedor/machine/metrics/<instance>.prom` has the same text.
- [x] Every series has an `instance` label.
- [x] The file contains every metric in the catalog, with the documented
      type, labels, and meaning.
- [x] `docs/user/metrics.md` names the paths, the collector, and the same
      catalog.
- [x] The page says Fedor does not run Prometheus or ship a dashboard.
- [x] A metrics write failure does not fail the tick.
- [x] Grafana Ingress still reads alerts and does not write this file.
- [x] Secrets and ticket text are absent from the file.

## Progress

- 2026-12-24: Draft written after comparing the metrics modules with
  `docs/user/` and the plans. The user page was added. Work on the file
  location has not started. The plan stays `draft` until the operator
  approves it.
- 2026-12-24: The operator asked for a detailed development plan with
  every metric and its meaning, without implementation details. The
  catalog above is that list. The user page now carries the same
  catalog. The plan stays `draft`.
- 2026-12-24: The operator approved the plan. Work has not started.
  [Settings layers and setup](20261222-settings-layers-and-setup.md) is
  not `done` yet.
- 2026-12-26: [Settings layers and setup](20261222-settings-layers-and-setup.md)
  is `done`, so work on this plan may start. It has not started.
- 2026-12-26: Built and `done`. The file and its copy are written after every
  tick, also after a failed one. A test compares the catalog of the program
  with the user page, names, types, and labels. Two instances of one machine
  write two files, and a write that fails is only logged.

  Four meanings changed with the dispatcher that this describes. The guard of
  the base branch holds the merge queue, not claiming. Silent CI is started
  again, not pushed again. The GraphQL cost is a count of requests. A separate
  review session is the kind `review`; while it runs, its task counts as in
  flight. Some label values never appear, because the new dispatcher has no
  such state: `awaiting_series`, `playbook`, `conflict`, `release`,
  `vendor-infra-failed`, and the steps `status-comment` and `block`.

  Token counts were read from the documented fields of the harnesses, not
  from a paid run of each.

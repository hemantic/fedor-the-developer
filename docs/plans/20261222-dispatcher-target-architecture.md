---
title: Dispatcher target architecture
summary: Umbrella plan that brings the dispatcher from one hardcoded workflow to its stated purpose, in twelve stages.
status: in_progress
updated: 2026-12-28
requires: []
decisions:
  - 20261222-dispatcher-purpose.md
---

# Dispatcher target architecture

## Goal

Bring the dispatcher in line with its
[purpose](../decisions/20261222-dispatcher-purpose.md): continuous autonomous
work around GitHub, any practical form of GitHub Flow, and several copies on
one machine that coordinate.

This is an umbrella plan in broad strokes. Each stage gets its own plan before
its work starts.

## Current state

The documents and the previous implementation were compared on 2026-12-22. Items
marked (run) were confirmed by calling the functions. The rest come from
reading the code. Metrics, status, and BB runner modules were not reviewed.

The path of one issue in one repository mostly works: issue, worktree, pull
request, CI, `main`. Three things keep it from the purpose:

- One workflow is written into the code instead of being configured.
- Several states have no way out, or can lose work.
- Nothing exists at machine level, and a claimed issue has no owner.

Worth keeping: the pure `decide()` function, the split of CI failures into
own, inherited, and infrastructure, separate retry budgets, and one worktree
per issue. The plan builds on these and does not rewrite the core.

## Target

Each concern has one level that owns it.

| Level              | Owns                                                                                 |
| ------------------ | ------------------------------------------------------------------------------------ |
| GitHub             | Work state, who holds a claim, review state, merge result                            |
| SDLC profile       | Base branch, CI gate, merge method, review rules, labels, project commands           |
| Harness adapter    | Running agents, including the reviewer                                               |
| Dispatcher service | One repository: observe, decide, act. No knowledge of a language or framework        |
| Machine            | List of dispatchers, shared agent limit, GitHub API budget, upkeep of the dispatcher |
| Outside            | Releases (the repository's CI), deployment                                           |

## Constraints

- Develop each stage in a separate worktree, and update the main checkout as a
  deliberate step. The old `lampa-classes` services that ran from the main
  checkout were stopped on 2026-12-26.
- Changing how a repository is identified moves labels, state, and worktrees.
  Existing installations need a migration that keeps active slots.
- Every stage must leave the dispatcher working, so it can be released alone.

## Out of scope

- [GitHub's native merge queue](../decisions/20261223-native-merge-queue-out-of-scope.md).
  The supported automated paths are the dispatcher's own queue and an ordinary
  GitHub PR merge. A repository that requires the native queue can still use
  the dispatcher for issue work and merge on GitHub itself.
- The [dashboard for harness and repository outages](../decisions/20261223-availability-dashboard-is-separate.md).
  It will have a separate plan. The current roadmap keeps runtime recovery but
  does not specify how the dashboard presents outages.

## Stages

| Stage | Plan title                                                                 | Requires                 | Decisions needed |
| ----- | -------------------------------------------------------------------------- | ------------------------ | ---------------- |
| 0     | [Settings layers and service setup](20261222-settings-layers-and-setup.md) | None                     | None             |
| 1     | [Safety and work retention](20261223-safety-and-work-retention.md)         | None                     | None             |
| 2     | [No dead ends](20261223-no-dead-ends.md)                                   | None                     | None             |
| 3     | [Owned claims](20261223-owned-claims.md)                                   | 0, 1, 2, 9               | None             |
| 4     | [Choosing work](20261223-choosing-work.md)                                 | 0, 1, 2, 3, 9            | None             |
| 5     | [Machine level](20261223-machine-level.md)                                 | 0, 2                     | None             |
| 6     | [Clean boundaries](20261223-clean-boundaries.md)                           | 0, 2, 4, 5, 8, 9         | None             |
| 7     | [Settings and docs match](20261223-settings-and-docs-match.md)             | 3, 4, 5, 6, 8, 9, 10, 11 | None             |
| 8     | [CLI harness adapters](20261223-cli-harness-adapters.md)                   | 0                        | None             |
| 9     | [Review and landing](20261223-review-and-landing.md)                       | 0, 1, 2                  | None             |
| 10    | [Distribution and updates](20261223-distribution-and-updates.md)           | 0, 3, 5, 6, 8, 9         | None             |
| 11    | [Blocked recovery skill](20261223-blocked-recovery-skill.md)               | 2                        | None             |

Stages 0, 1, and 2 can run in parallel, though they touch the same files, such as
tick.

### 0. Settings layers and service setup

Every setting has one home, and `fedor init` takes a repository to a running
instance. The [stage plan](20261222-settings-layers-and-setup.md) has the details.
Connecting a repository after Fedor is installed is detailed in
[fedor init](20261224-fedor-init.md).
It also gives an instance its own name, separates it from the checkout directory,
makes the configured labels, base branch, and CI take effect, lets CI be turned
off, and limits self-heal to the instance. It records an explicit choice of
minimal setup and adopts validated SDLC changes for new work or at the next
phase boundary.

### 1. Safety and work retention

Any repository writer can start and direct work. Work is preserved, and work
that is not ready to ship can be published only as a draft pull request.
The [stage plan](20261223-safety-and-work-retention.md) has the details.

### 2. No dead ends

Task waits have an explicit next action or reason. The
[stage plan](20261223-no-dead-ends.md) owns retries and diagnosis from exact
CI evidence. Batch failures and dead ends in the queue belong to stage 9.

### 3. Owned claims

Every claim names the instance that holds it, and several dispatchers can serve one
repository. Any repository writer can request transfer; only the current claim
owner executes task instructions. Transfer changes the owner atomically on
the existing claim. The [stage plan](20261223-owned-claims.md) has the details.

### 4. Choosing work

The dispatcher takes only tickets that are free to take, and people can hand it a pull
request. Explicit minimal setup permits one pass over eligible open issues
without linked branches or PRs. The [stage plan](20261223-choosing-work.md) has
the details.

### 5. Machine level

Copies on one machine share an agent limit and a GitHub budget. The dev
server and its ports
[belong to the application](../decisions/20261224-dev-server-belongs-to-the-application.md). The [stage plan](20261223-machine-level.md) has the details.

### 6. Clean boundaries

The core knows no language, framework, or single harness, and problems from outside
systems become issues through the harness. The
[stage plan](20261223-clean-boundaries.md) has the details. Deployment leaves the
dispatcher in stage 1.

### 7. Settings and docs match

Every documented setting works, every command acts on the right repository, and tests keep
the documents true, including the user pages in `docs/user/`. The
[stage plan](20261223-settings-and-docs-match.md) has the details and the
released command list. It comes last and closes what the other stages leave.
CLI flags for every command choice, help that lists commands and
parameters, a JSON result for an agent, and interactive prompts for a
person, are detailed in
[CLI flags and help](20261224-cli-flags-and-help.md).
Commands that show the fleet and turn claiming, services, and login
start on or off are detailed in
[Fleet commands](20261224-fleet-commands.md).
The Prometheus text file, the operator's collector, and the catalog of
metric names and meanings are detailed in
[Prometheus metrics](20261224-prometheus-metrics.md).

### 8. CLI harness adapters

Every harness runs through one real interface, and Claude Code and Codex work
without BB. The [stage plan](20261223-cli-harness-adapters.md) has the details. It
also moves the reviewer, fixed to the Codex CLI today, behind an adapter.

### 9. Review and landing

A finished pull request reaches the base branch through one of the supported
methods, with the dispatcher's own merge queue as the default. The
[stage plan](20261223-review-and-landing.md) has the details.

### 10. Distribution and updates

The dispatcher reaches machines without its source code, and keeps itself up to date there
without a person. A release is self-contained: it carries its own bundled runtime,
and a new user does not install a runtime or use a package runner. First install is one
command. From an application checkout that command installs Fedor and
then runs `fedor init`. The
[stage plan](20261223-distribution-and-updates.md) covers restarting services
without cancelling live sessions, and rolling back versions without rolling
back task progress. The first-run command, directory detection, `gh` and
harness checks, and the agent install page are detailed in
[One-command install](20261224-one-command-install.md).

### 11. Blocked recovery skill

After retries are spent, or when `needs-input` sits unanswered, Fedor runs a
recovery skill that is on by default. The
[stage plan](20261223-blocked-recovery-skill.md) has the details. Stage 2
still owns the retry rule and the `blocked` mark.

## Cross-stage handoffs

- **Setup → backlog.** Stage 0 ships the initial `fedor` entry point,
  records explicit minimal setup, and keeps command-based starts working.
  Stages 3 and 4 add a shared claim and a resumable initial backlog pass.
  Stage 7 owns the final CLI migration and verification of the documented
  paths; it is not a prerequisite for setup.
- **Phase → transfer → recovery.** Stage 0 owns the validated policy and
  its identity at phase entry. Stage 3 preserves the same attempt, phase,
  policy version, and remote checkpoint across ownership change. Stage 10
  preserves them when the service version changes. Neither handoff is a
  reason to start a new phase or adopt a new policy.
- **Publish → CI → landing.** Stage 1 guarantees draft publication and
  blocks drafts on legacy landing paths. Stage 0 reads the base branch rules
  from GitHub and `SDLC.md`. Stage 2 supplies the run evidence.
  Stage 9 uses that evidence for promotion and landing, including batch
  diagnosis and refusal of the native queue. Stage 3 binds shared landing
  work to the claim generation.
- **Machine → Ingress → update.** Stage 5 owns the shared session limit,
  stage 6 runs collectors under it and verifies service recovery on both
  operating systems, and stage 10 verifies switching versions with both
  services enabled. The stage 7 rename keeps their identities and state.

## Acceptance

- [ ] Every stage plan is `done`.
- [x] Two repositories with the same directory name run side by side on one
      machine, within one shared agent limit.
- [x] A repository with another base branch, another CI workflow name, and
      ordinary pull request merges works through configuration alone.
- [x] A person merging a pull request does not stop the dispatcher.
- [x] A repository that mandates GitHub's native queue still gets PRs, but
      the dispatcher does not attempt automated landing there.
- [x] An unfinished diff can be shared as a draft and neither landing method
      can land it while it is a draft.
- [x] Task-specific automatic retries are bounded, and tasks that wait for a
      person have a reason visible through the configured labels or status.
- [x] After retries are spent, the recovery skill tries to continue the task
      and calls a person only when it cannot proceed.
- [x] An explicit minimal first run starts eligible, unlinked open issues
      without creating labels or CI; manual merge completes a published task.
- [x] Competing transfers of the same claim leave exactly one owner able to
      advance the task.
- [x] New work uses the active SDLC version, and already-running work changes
      rules only on entering its next phase.
- [ ] A machine without the source code, and without a separate runtime, is set
      up once with the one install command and then follows the releases by
      itself. From an application checkout the same command starts setup for
      that repository.
- [x] An upgrade or rollback with a live session preserves its work and
      reconciles its result without starting a duplicate session.
- [ ] The [documented end-to-end scenarios](20261223-settings-and-docs-match.md#end-to-end-verification)
      pass for an operator using the released entry points.
- [ ] The capabilities, commands, artifacts, and defaults in `docs/user/`
      match the released product.
- [x] `docs/architecture.md` describes the system as it works.

## Progress

- 2026-12-22: Draft written from the comparison of documents and code.
- 2026-12-22: Added stage 0 for settings layers and setup. It took over the
  repository identity, `.env`, and service settings items from stages 1, 3, 4,
  and 7.
- 2026-12-23: Q5 and Q8 were answered by the decisions on
  [settings layers](../decisions/20261222-settings-layers.md) and
  [instance limits](../decisions/20261223-instance-identity-and-limits.md). Added
  stage 8 for harness adapters.
- 2026-12-23: Q1, Q2, and Q4 were answered by the decisions on
  [review and landing](../decisions/20261223-review-and-landing.md) and
  [commands](../decisions/20261223-commands-need-repository-access.md). Added stage 9,
  which took over the reviewer, queue, and landing items from stages 1, 2, and 4.
- 2026-12-23: Stage 1 got its own plan, which took over the list of its problems.
- 2026-12-23: Stage 2 got its own plan, which took over the list of its problems.
- 2026-12-23: Q3 was answered by the decision on
  [several dispatchers](../decisions/20261223-several-dispatchers-per-repository.md).
  Stage 3 got its own plan.
- 2026-12-23: Stage 4 got its own plan and a new title. Priorities, pause and cancel
  commands, stacked pull requests, and other base branches are left out for now.
- 2026-12-23: Q6 was answered by the decision on
  [dispatchers on one machine](../decisions/20261223-dispatchers-on-one-machine.md).
  Stage 5 got its own plan.
- 2026-12-23: Q7 was answered by the decision on
  [tools and deployment](../decisions/20261223-tools-and-deployment-belong-to-the-repository.md).
  Stage 6 got its own plan. No open questions remain.
- 2026-12-23: Stage 7 got its own plan. Added stage 10, because the operator wants to use
  the dispatcher on several machines, also without its source code, and have it update
  itself.
- 2026-12-23: Stage 10 got its own plan and took over updates from stage 5. Every stage has
  a plan now.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Recorded write access for starting and directing work, draft
  publication for unfinished work, and the proposed restart and rollback contract.
  Updated prerequisites for the affected stages.
- 2026-12-23: Accepted the restart and rollback contract. Recorded the native
  queue and dashboard exclusions, atomic transfer, CI diagnosis, minimal
  first run, and SDLC phase boundaries.
- 2026-12-23: Defined the handoffs and acceptance across stages. Aligned the
  dependency table with machine capacity for collectors and version switching
  across both services.
- 2026-12-23: Recorded the decision to ship a self-contained runtime.
  Stage 10 owns the released install.
- 2026-12-23: The operator approved
  [Blocked recovery skill](20261223-blocked-recovery-skill.md) as stage 11.
  It requires stage 2. Stage 7 now waits for it as well. The umbrella stays
  approved. Work has not started.
- 2026-12-23: Compared `docs/user/` with the stage plans. Gaps in commands,
  default labels, default values, start without labels, and remarks on a
  pull request were written into the owning stage plans. The umbrella stays
  approved. Work has not started.
- 2026-12-23: The operator accepted
  [Released command names](../decisions/20261223-released-command-names.md).
  User pages now list those commands.
- 2026-12-24: The operator required one-command install, directory
  detection, `gh` and harness checks, and an agent-followable install page.
  That work is detailed in
  [One-command install](20261224-one-command-install.md). The operator
  approved that plan. The umbrella stays approved. Work has not started.
- 2026-12-24: The operator required `fedor init` for connecting a
  repository after Fedor is installed. That work is detailed in
  [fedor init](20261224-fedor-init.md), which stays `draft` until the
  operator approves it. The umbrella stays approved.
- 2026-12-24: The operator required a CLI flag for every command choice
  and help that lists commands and parameters. That work is detailed in
  [CLI flags and help](20261224-cli-flags-and-help.md), which stays
  `draft` until the operator approves it. The umbrella stays approved.
- 2026-12-24: The operator required that every command be convenient for
  an agent that sets parameters and reads results, and still convenient
  for a person in interactive mode. The rule is
  [CLI for agents and people](../decisions/20261224-cli-for-agents-and-people.md).
  The same draft plan now carries those mechanics. The umbrella stays
  approved.
- 2026-12-24: The operator asked for commands to manage the fleet and
  turn instances on and off. That work is detailed in
  [Fleet commands](20261224-fleet-commands.md), which stays `draft`.
  The command names stay in a `proposed` decision until the operator
  accepts them. The umbrella stays approved.
- 2026-12-24: The operator asked to check metrics, exporters, and
  Prometheus. The user pages had none. The file already exists in code
  and in the strict-settings decision. The missing page and the file
  location are in [Prometheus metrics](20261224-prometheus-metrics.md),
  which stays `draft`. The umbrella stays approved.
- 2026-12-24: The operator asked for a detailed metrics plan with every
  metric and its meaning, without implementation details. That catalog
  is now in [Prometheus metrics](20261224-prometheus-metrics.md) and on
  the user page. The plan stays `draft`. The umbrella stays approved.
- 2026-12-24: The operator approved
  [Prometheus metrics](20261224-prometheus-metrics.md). Work has not
  started. The umbrella stays approved.
- 2026-12-24: The operator chose Quint for a formal model of the algorithm
  and made the plans its specification, recorded in
  [Plans are the specification](../decisions/20261224-plans-are-the-specification-for-quint.md).
  Stages 0, 1, 2, 3, 4, 5, 9, 10, and 11 got a Model section. The shared
  part and the cross-stage properties are in
  [Formal model](20261224-formal-model.md), which stays `draft`. The
  umbrella stays approved.
- 2026-12-24: The operator approved every current plan. That includes
  [fedor init](20261224-fedor-init.md),
  [CLI flags and help](20261224-cli-flags-and-help.md), and
  [Fleet commands](20261224-fleet-commands.md). The fleet command names
  are accepted in
  [Fleet commands](../decisions/20261224-fleet-commands.md).
  [Formal model](20261224-formal-model.md) stays `in_progress`. The
  umbrella stays approved.
- 2026-12-25: Stages 1 and 2 are `done`. Their plans list what was checked
  only with stand-ins for GitHub and the harness.
- 2026-12-26: Stages 0 and 9 are `done`. Their plans list what was left out.
- 2026-12-26: Status of the whole work. The umbrella is `in_progress`; it had
  stayed `approved` although stages were being built.

  | Stage                       | State                                                               |
  | --------------------------- | ------------------------------------------------------------------- |
  | 0, 1, 2                     | `done`                                                              |
  | 9 Review and landing        | `done`, with the two steps about releases left out                  |
  | 3 Owned claims              | `in_progress`: built and tried live, waits for the operator's close |
  | 4 Choosing work             | Not started, waits only for stage 3                                 |
  | 5 Machine level             | Not started, nothing blocks it                                      |
  | 8 CLI harness adapters      | Not started, nothing blocks it                                      |
  | 11 Blocked recovery skill   | Not started, nothing blocks it                                      |
  | 6 Clean boundaries          | Not started, waits for 4, 5, and 8                                  |
  | 10 Distribution and updates | Not started, waits for 3, 5, 6, and 8                               |
  | 7 Settings and docs match   | Not started, comes last                                             |

  Of the detailed plans, [CLI flags and help](20261224-cli-flags-and-help.md),
  [fedor init](20261224-fedor-init.md), and
  [Fleet commands](20261224-fleet-commands.md) are `in_progress`.
  [Prometheus metrics](20261224-prometheus-metrics.md) may start.
  [One-command install](20261224-one-command-install.md) waits for stages 8
  and 10.

  The program connects a repository, takes tickets to a merge, and shares a
  repository between instances. It has no installer, updates, collectors,
  shared machine limit, metrics, or recovery skill yet.

  The local checks pass at 100% statement coverage. Nothing of this work is
  committed: it is in the linked worktree of the branch `dispatcher-binary`, and
  CI on GitHub has not run on it. No instance is installed on a real
  machine, and `lampa-classes` is out of scope for now.
- 2026-12-27: Every stage is built. This entry replaces the table of 2026-12-26.

  | Stage or plan                                      | State                                                       |
  | -------------------------------------------------- | ----------------------------------------------------------- |
  | 0, 1, 2, 3, 4, 5, 6, 9, 11                         | `done`                                                      |
  | 7 Settings and docs match                          | Built. Open: a reader who does not know the program         |
  | 8 CLI harness adapters                             | Built. Open: Codex with a login, BB                         |
  | 10 Distribution and updates                        | Built. Open: a real release, Linux, a real service manager  |
  | Prometheus metrics, CLI flags and help, fedor init | `done`                                                      |
  | One-command install                                | Built. Open: a real release                                 |
  | Fleet commands                                     | Built. Open: the start at login with a real service manager |
  | Repository quality gates                           | Built. Open: CI on GitHub, which needs a commit             |
  | Formal model                                       | Written. Open: longer checks of invariants, and liveness    |

  The ticked acceptance items were checked by tests with stand-ins for GitHub,
  the harness, and the service manager, and partly on one real repository. What
  is missing, and what each open item needs, is in [gaps](../gaps.md). Nothing
  of this work is committed yet: it is in the linked worktree of the branch
  `dispatcher-binary`.
- 2026-12-27: A review of the whole change found 17 problems, and all of them are
  repaired with tests. They were about approved text, runs of forks, work saved
  at the end of a task, settings that git could not read, undo, several rule
  sets, and sessions after a crash. The open items of the table did not change.
- 2026-12-28: The operator confirmed that stages 6, 7, and 10 were built before
  the plans that they require were `done`, because those wait for checks that
  could not be done here. The operator also accepted one unchecked property of
  the formal model as a known limit, so that plan is `done`.

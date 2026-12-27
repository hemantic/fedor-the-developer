---
title: Blocked recovery skill
summary: Give Fedor a skill that diagnoses piled-up blocked and unanswered needs-input tasks, fixes what it is allowed to fix, comments /retry when the cause is solved, and calls a person only when it cannot proceed.
status: done
updated: 2026-12-27
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261223-no-dead-ends.md
decisions:
  - 20261223-recover-blocked-work.md
  - 20261223-instance-identity-and-limits.md
  - 20261223-dispatchers-on-one-machine.md
  - 20261223-tools-and-deployment-belong-to-the-repository.md
  - 20261223-commands-need-repository-access.md
  - 20261222-settings-layers.md
---

# Blocked recovery skill

## Goal

When tasks stall in `blocked` or sit unanswered in `needs-input` and do not
become ready on their own, Fedor diagnoses the stop, repairs what it is
allowed to repair, and continues the work. The operator is not the first
person who has to read every blocked comment and type `/retry`.

A person is still called when the skill needs a product decision, write
access it does not have, or a change the dispatcher must not make.

## Current state

Checked on 2026-12-23 by reading the code and by running
the previous CLI help.

- A spent retry budget parks the slot as `blocked`. The issue comment tells
  the operator to comment `/retry`.
- `/retry` from a person resets the budget and continues the task.
  The CLI help has no `retry` subcommand.
- The previous `why` command explained one task. `status` and `health` showed parks.
- Self-heal ran on a cadence. Its
  prompt says operator waits, including blocked resume budgets, are often
  healthy and should use `no_change`. The digest hint for a blocked slot is
  `operator /retry may be required`.
- Self-heal today may still touch the dispatcher checkout. The accepted
  instance rule limits later self-heal to the instance directory.
- Daily improve proposes dispatcher or process changes. In the target it is
  off by default and is not a per-task recovery path.
- `skills/issue-worker` is for a person taking a worktree in chat. It does
  not recover a blocked queue. There is no recovery skill in `skills/`.
- The approved [No dead ends](20261223-no-dead-ends.md) plan ends a spent
  retry budget with `blocked` and a comment. An agent may reset retries after
  solving a cause.
- User documentation describes the target recovery path in
  `docs/user/faq.md` and `docs/user/daily-work.md`.

## Scope

Included:

- A dispatcher skill that recovers tasks stopped in `blocked`.
- The same skill for a pile of unanswered `needs-input`, without answering a
  product question.
- Diagnosis of one task and of several tasks that share one cause.
- Distinguishing `blocked` from `needs-input`, a wait for landing or manual
  merge, a GitHub "blocked by" dependency, a missing configured label, a
  silent instance, and an unavailable harness.
- Commenting `/retry` after the skill has solved the cause.
- Calling a person when the skill cannot proceed.
- User documentation, operator skills, and architecture notes for that path.

Left out:

- Changing the retry counts and pauses owned by
  [No dead ends](20261223-no-dead-ends.md).
- Taking a task back from a chat.
- Answering a product question that belongs in `needs-input`.
- Recreating missing labels, deploying, or rewriting `SDLC.md`.
- The availability dashboard.
- Self-improvement of the dispatcher repository, which stays off by default.

## Design

The recovery skill is a dispatcher skill, not a slot skill and not the chat
`issue-worker` skill. It is on by default. The dispatcher starts it when a
task enters `blocked`, when several blocked tasks share one visible cause,
and when several `needs-input` tasks wait without an answer. The queue does
not wait for that session: other tasks keep moving.

The skill reads:

- the blocked or needs-input comment and `fedor why` for the task;
- `fedor status` and instance health;
- CI evidence already required by
  [CI failures need evidence](../decisions/20261223-ci-failures-need-evidence.md);
- whether the same cause is on other stopped tasks.

It then does one of these:

1. The cause is already gone, for example CI is green or the harness launch
   works again. Comment `/retry` and continue.
2. The cause is in the instance, and self-heal may change it. Repair that
   setting or note, then comment `/retry`.
3. The cause is in the repository or in the dispatcher. Open an issue. If
   the fix is clear and safe, also open a pull request through a harness
   session. Do not edit the operator checkout as a substitute for that
   session.
4. The stop is really a landing wait or a dependency. Leave the correct wait
   in place.
5. The stop is a product question. Leave `needs-input` and wait for a person.
6. The skill cannot proceed. Leave `blocked` or `needs-input`, say what is
   missing, and call the person.

If the same failure returns after the skill's `/retry`, the count continues.
The skill must not comment `/retry` on the same task in a loop.

The skill uses the same harness and permission limits as other unattended
sessions. It writes as the logged-in `gh` account.

## Model

Quint module: `spec/quint/recovery.qnt`. Prefix: `BR`. The skill's
reasoning is not modeled: its diagnosis is a choice by the environment
among the six results above, limited by what is true. Bounds: three tasks,
two causes.

### State

| Variable          | Meaning                                                                              | Owner            |
| ----------------- | ------------------------------------------------------------------------------------ | ---------------- |
| `stop[t]`         | `blocked(cause)`, `needsInput(question or cause)`, or another wait from the ND model | Instance durable |
| `cause[c]`        | Present or gone; where it lives: instance, repository, dispatcher, product question  | Environment      |
| `recovery`        | Recovery sessions: the tasks and the cause each covers                               | Session          |
| `skillRetried[t]` | The fingerprints for which the skill already commented `/retry`                      | GitHub           |
| `openedIssues`    | Issues and PRs the skill opened, by cause                                            | GitHub           |

### Actions

- `trigger`: a task enters `blocked`, several blocked tasks share a cause,
  or several `needs-input` tasks wait without an answer. Starts one
  recovery session per cause; it takes a machine place (ML-I10).
- `diagnose(x)`: picks one of the six results. The result "cause gone" is
  possible only when the cause is gone.
- `repairInstance(c)`: only for a cause in the instance.
- `commentRetry(t)`: only after evidence that the cause is gone, and only
  for a fingerprint not in `skillRetried[t]`. Acts as an agent reset (ND
  `agentRetry`).
- `openIssue(c)`: for a cause in the repository or the dispatcher, once per
  cause.
- `callPerson(t, missing)`.

### Environment

FM1, FM5. Causes appear and go away at any step.

### Invariants

- **BR-I1 `retryNeedsEvidence`.** The skill comments `/retry` only when the
  cause is gone.
- **BR-I2 `noRetryLoop`.** The skill comments `/retry` at most once per task
  and fingerprint. A returning failure continues the count (ND-I7).
- **BR-I3 `productQuestionWaits`.** A `needs-input` with a product question
  leaves `needs-input` only by a person.
- **BR-I4 `noForbiddenRepair`.** The skill never creates a label, never
  edits `SDLC.md` or the operator's `AGENTS.md`, and never edits the
  operator's checkout.
- **BR-I5 `otherWaitsKept`.** A landing wait, a chat-held task, a GitHub
  dependency, a missing label, and a silent instance stay in their wait.
- **BR-I6 `oneSessionPerCause`.** Tasks with one shared cause get one
  recovery session and at most one opened issue.

### Liveness

- **BR-L1 `blockedStartsRecovery`** (F1, F3). A task that enters `blocked`
  eventually has a recovery session, without an operator comment, unless it
  leaves `blocked` before that.
- **BR-L2 `goneCauseResumes`** (F1, F3). A blocked task whose cause is gone
  eventually runs again.

### Witnesses

- **BR-W1 `sharedCauseRepairedOnce`.** Two tasks blocked by one harness
  failure run again after one recovery.

### Scenarios

| ID    | Acceptance item                                                                  | Checked by   |
| ----- | -------------------------------------------------------------------------------- | ------------ |
| BR-S1 | A task entering `blocked` starts recovery without a comment                      | BR-L1        |
| BR-S2 | A pile of `needs-input` starts recovery; a product question waits                | Test; BR-I3  |
| BR-S3 | A gone cause gives `/retry` and the task continues                               | BR-L2        |
| BR-S4 | Several tasks with one cause are diagnosed as one                                | BR-I6, BR-W1 |
| BR-S5 | A repository cause opens an issue                                                | Test         |
| BR-S6 | A missing label is not recovered by creating it                                  | BR-I4, BR-I5 |
| BR-S7 | The skill edits neither `SDLC.md` nor `AGENTS.md`                                | BR-I4        |
| BR-S8 | A failure returning after the skill's `/retry` continues the count, with no loop | BR-I2        |

### Not modeled

Whether a fix is "clear and safe", the content of opened issues and PRs,
and the user documentation.

## Steps

- [x] Accept
      [Recover blocked work with a skill](../decisions/20261223-recover-blocked-work.md).
- [x] Add the recovery skill and the dispatcher trigger for a task that
      enters `blocked`, and for a pile of unanswered `needs-input`.
- [x] Teach the skill to group stopped tasks that share one cause and to
      repair that cause once.
- [x] Let the skill comment `/retry` only after it has evidence that the
      cause is gone, using the existing agent-reset rule.
- [x] Keep landing waits, chat-held tasks, missing labels, a silent
      instance, and a real product question on their current paths.
- [x] Record each recovery attempt in status and in the issue comment.
- [x] Update `docs/architecture.md` and the operator skills. Keep the user
      pages true if the implementation changes a detail.
- [x] Add tests for a solved cause, a shared cause, a remaining product
      question, a repository cause that opens an issue, and a repeated
      failure after the skill's `/retry`.

## Acceptance

- [x] A task that becomes `blocked` starts the recovery skill without an
      operator comment.
- [x] A pile of unanswered `needs-input` starts the same skill, and a
      product question still waits for a person.
- [x] When the skill finds that the cause is gone, it comments `/retry` and
      the task continues.
- [x] Several tasks blocked by one harness, CI, or worktree-preparation
      failure are diagnosed as one cause.
- [x] A repository cause opens an issue, and a pull request when the fix is
      clear and safe.
- [x] A missing configured label still stops claiming and is not "recovered"
      by recreating the label.
- [x] The skill does not edit `SDLC.md` or the operator's `AGENTS.md`.
- [x] If the same failure returns after the skill's `/retry`, the retry
      count continues and the skill does not loop.
- [x] User documentation says Fedor tries recovery first, and what still
      waits for a person.

## Progress

- 2026-12-23: Draft written after the operator asked for a skill that lets
  Fedor work out piled-up `blocked` tasks himself.
- 2026-12-23: The operator confirmed the plan, accepted
  [Recover blocked work with a skill](../decisions/20261223-recover-blocked-work.md),
  and answered the open questions: recovery is on by default, the skill
  comments `/retry`, a repository cause gets an issue and a pull request
  when the fix is clear and safe, unanswered `needs-input` is in scope, and
  this plan is stage 11 of the umbrella. The plan is `approved`. Work has
  not started: [No dead ends](20261223-no-dead-ends.md) is not `done`.
- 2026-12-23: User documentation already describes this recovery path. The
  skill now reads `fedor why` and `fedor status`.
- 2026-12-24: Added the Model section for the Quint model. Goal and scope
  are unchanged. The plan stays approved.
- 2026-12-25: [No dead ends](20261223-no-dead-ends.md) is `done`, so work on
  this plan may start. It has not started.
- 2026-12-26: Built and `done`. The skill is
  [blocked-recovery](../../skills/blocked-recovery/SKILL.md), and the program
  carries it. The session changes nothing. It writes one proposal, and the
  dispatcher checks it, comments, continues the tasks, and opens the issue. So
  the limits do not depend on what the agent decides.

  Choices that the plan left open:
  - A pile is three `needs-input` tasks without an answer for an hour.
  - One session runs at a time for each instance and looks at up to ten tasks.
  - For the same failure of a task the dispatcher accepts "continue" once.
  - A stop that a person has to end is looked at again after a day, except a
    product question and a right wait.
  - A repair of the repository is refused when it changes `SDLC.md`, `.fedor/`,
    or an instruction file. A person merges its pull request.
  - `recovery` in the settings of the instance turns it off.

  The tests use a stand-in for the agent. No real model has read the skill
  yet.

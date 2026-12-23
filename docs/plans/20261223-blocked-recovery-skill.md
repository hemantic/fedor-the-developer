---
title: Blocked recovery skill
summary: Give Fedor a skill that diagnoses piled-up blocked and unanswered needs-input tasks, fixes what it is allowed to fix, comments /retry when the cause is solved, and calls a person only when it cannot proceed.
status: approved
updated: 2026-12-23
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
`node packages/dispatch/cli.js --help`.

- A spent retry budget parks the slot as `blocked`. The issue comment tells
  the operator to comment `/retry` (`packages/dispatch/lib/tick.js`,
  `park-reason.js`, `status.js`).
- `/retry` from a person resets the budget and continues the task
  (`packages/dispatch/lib/decide.js`, `comments.js`). The CLI help has no
  `retry` subcommand.
- `cli.js why <issue>` explains one task. `status` and `health` show parks.
- Self-heal runs on a cadence from `packages/dispatch/lib/heal.js`. Its
  prompt says operator waits, including blocked resume budgets, are often
  healthy and should use `no_change`. The digest hint for a blocked slot is
  `operator /retry may be required` (`heal-digest.js`).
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

## Steps

- [x] Accept
      [Recover blocked work with a skill](../decisions/20261223-recover-blocked-work.md).
- [ ] Add the recovery skill and the dispatcher trigger for a task that
      enters `blocked`, and for a pile of unanswered `needs-input`.
- [ ] Teach the skill to group stopped tasks that share one cause and to
      repair that cause once.
- [ ] Let the skill comment `/retry` only after it has evidence that the
      cause is gone, using the existing agent-reset rule.
- [ ] Keep landing waits, chat-held tasks, missing labels, a silent
      instance, and a real product question on their current paths.
- [ ] Record each recovery attempt in status and in the issue comment.
- [ ] Update `docs/architecture.md` and the operator skills. Keep the user
      pages true if the implementation changes a detail.
- [ ] Add tests for a solved cause, a shared cause, a remaining product
      question, a repository cause that opens an issue, and a repeated
      failure after the skill's `/retry`.

## Acceptance

- [ ] A task that becomes `blocked` starts the recovery skill without an
      operator comment.
- [ ] A pile of unanswered `needs-input` starts the same skill, and a
      product question still waits for a person.
- [ ] When the skill finds that the cause is gone, it comments `/retry` and
      the task continues.
- [ ] Several tasks blocked by one harness, CI, or worktree-preparation
      failure are diagnosed as one cause.
- [ ] A repository cause opens an issue, and a pull request when the fix is
      clear and safe.
- [ ] A missing configured label still stops claiming and is not "recovered"
      by recreating the label.
- [ ] The skill does not edit `SDLC.md` or the operator's `AGENTS.md`.
- [ ] If the same failure returns after the skill's `/retry`, the retry
      count continues and the skill does not loop.
- [ ] User documentation says Fedor tries recovery first, and what still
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

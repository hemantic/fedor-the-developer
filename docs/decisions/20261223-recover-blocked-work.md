---
title: Recover blocked work with a skill
summary: After automatic retries are spent, Fedor runs a recovery skill that is on by default, comments /retry when the cause is solved, and calls a person only when it cannot proceed without a decision, access, or a change the dispatcher must not make.
status: accepted
kind: product
updated: 2026-12-23
supersedes: 20261223-waiting-and-retries.md
---

# Recover blocked work with a skill

## Context

[Waiting and retries](20261223-waiting-and-retries.md) called the operator as
soon as automatic retries were used up. The ticket got `blocked`, and a person
had to find the cause and comment `/retry`.

On 2026-12-23 the operator asked for a skill that lets Fedor work this out
himself, confirmed the plan, accepted this decision, and answered the open
questions: recovery is on by default; the skill comments `/retry`; a
repository cause gets an issue, and a pull request when the fix is clear and
safe; a pile of unanswered `needs-input` also starts the skill, while a
product question still waits for a person.

## Decision

1. **Calling the operator.** Labels on the ticket are enough. No other channel
   is required. A person is called when recovery cannot continue without a
   decision, access, or a change the dispatcher must not make.
2. **Waiting for a person.** There is no time limit, and the dispatcher closes
   nothing by itself.
3. **Retries.** CI follows the same rule as agent work: a limited number of
   retries, with a pause between them that grows exponentially up to one day.
   The default is ten retries, and each kind of problem has its own settings.
4. **After retries.** When the retries of a task are used up, the ticket still
   gets `blocked` and a comment that says what was tried. Recovery is on by
   default. Fedor then runs a recovery skill for that stop, for a pile of such
   stops that share one cause, and for a pile of unanswered `needs-input`. The
   skill reads the comment, status, CI evidence, and instance health, and
   separates `blocked` from `needs-input`, a wait for landing, and a GitHub
   dependency.
5. **Reset.** When the skill has solved the cause, it comments `/retry` as the
   logged-in `gh` account. If the same failure returns after that reset, the
   count continues from where it was. `/retry` from a person always starts
   from zero.
6. **What recovery may change.** It may use the instance settings and notes
   that [self-heal](20261223-instance-identity-and-limits.md) already allows.
   A cause in the repository or in the dispatcher becomes an issue. If the
   fix is clear and safe, the skill may also open a pull request through a
   harness session. It never edits `SDLC.md` or the operator's instructions,
   never deploys, and never treats a product question as solved.
7. **Broken base branch.** A task whose checks fail because of the base branch
   says so once, gives up its place, and continues by itself after the base
   branch is repaired.
8. **Nothing to change.** The agent's explanation is posted in the issue, and
   the task waits for a person.
9. **Task held by a chat.** The dispatcher never takes it back. The existing
   command hands it to the agent.

## Alternatives

- Keep calling the operator as soon as retries are spent, and leave recovery
  to the person.
- Let self-heal unstick `blocked` tasks. The current heal prompt treats a
  spent resume budget as a healthy wait, and self-heal is limited to the
  instance.
- Run recovery only when the operator asks, or leave it off by default.
- Reset retries only as an internal dispatcher action, without `/retry`.

## Consequences

- [Waiting and retries](20261223-waiting-and-retries.md) is superseded.
- [No dead ends](../plans/20261223-no-dead-ends.md) still owns the retry rule.
  Recovery starts after that rule has already marked `blocked`.
- User documentation says Fedor tries recovery first, and what still waits
  for a person.
- The work is planned in
  [Blocked recovery skill](../plans/20261223-blocked-recovery-skill.md).

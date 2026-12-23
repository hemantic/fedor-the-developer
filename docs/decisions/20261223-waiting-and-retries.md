---
title: Waiting and retries
summary: Retry everything automatic by one rule with a limited count and exponential backoff of at most a day, let a solved problem reset it, wait for people without a limit, call them through ticket labels, and never take a task back from a chat.
status: superseded
kind: product
updated: 2026-12-23
superseded_by: 20261223-recover-blocked-work.md
---

# Waiting and retries

## Context

Several states wait forever without telling anyone, or repeat an action that cannot
help. The operator settled how the dispatcher waits and retries on 2026-12-23.

## Decision

1. **Calling the operator.** Labels on the ticket are enough, as today. No other
   channel is required.
2. **Waiting for a person.** There is no time limit, and the dispatcher closes nothing
   by itself.
3. **Retries.** CI follows the same rule as agent work: a limited number of retries,
   with a pause between them that grows exponentially up to one day. The default is ten
   retries, and each kind of problem has its own settings. When the retries are used
   up, the operator is called.
4. **Reset.** Retries can be reset automatically when the problem is solved. An
   instruction in the skill for working on tasks makes the agent responsible for this.
5. **Broken base branch.** A task whose checks fail because of the base branch says so
   once, gives up its place, and continues by itself after the base branch is repaired.
6. **Nothing to change.** The agent's explanation is posted in the issue, and the task
   waits for a person.
7. **Task held by a chat.** The dispatcher never takes it back. The existing command
   hands it to the agent.

## Alternatives

- A system notification or a messenger chosen during setup, and a daily reminder.
- One restart of CI, and then calling the operator.
- Taking a task back from a chat when CI fails or a conflict appears, as today.

## Consequences

- The dispatcher usually writes under the operator's own account, and GitHub does not
  notify people of their own actions by default. The operator finds waiting tasks by
  their labels.
- The number of retries and the pauses belong to the instance, as
  [settings layers](20261222-settings-layers.md) require.
- `applyCiWatchdog` and `resumeOrAsk` with its callers, `decideFailedGate`, and
  `decideChatImplement` in `packages/dispatch/lib/` do not follow this yet.

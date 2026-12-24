# Plans

A plan is a self-contained document for one body of work on the dispatcher. A
new session must be able to continue it without the chat that produced it.

The rules for using plans are in [AGENTS.md](../../AGENTS.md#plans-and-decisions).
This file defines the format.

## File name

`<yyyymmdd>-<plan-title>.md`: the creation date, then the title in lowercase
English words joined by hyphens. The name does not change afterwards, because
other documents refer to it.

## Header

```yaml
---
title: Claim ownership
summary: One line that says what changes when this plan is done.
status: draft
updated: 2026-12-22
part_of: 20261222-parent-plan.md
requires:
  - 20261222-another-plan.md
decisions:
  - 20261222-some-decision.md
---
```

| Field           | Meaning                                                                        |
| --------------- | ------------------------------------------------------------------------------ |
| `status`        | One of the statuses below                                                      |
| `updated`       | Date of the last change to the status or the content                           |
| `part_of`       | Umbrella plan this one details. Omit when there is none                        |
| `requires`      | Plans that must be `done` before this one starts. `[]` when there are none     |
| `decisions`     | Decisions that must be `accepted` before this one starts. `[]` when none apply |
| `superseded_by` | Replacement plan. Only for a `dropped` plan that has one                       |

`requires` must not form a cycle. An umbrella plan is linked with `part_of`,
not `requires`.

## Status

| Status        | Meaning                                                                   | Who sets it                      |
| ------------- | ------------------------------------------------------------------------- | -------------------------------- |
| `draft`       | Being prepared. Has open questions or has not been approved. Do not start | Author                           |
| `approved`    | The operator agreed to it. Work may start once its prerequisites are met  | Operator, or agent on their word |
| `in_progress` | Work has started                                                          | Whoever starts the work          |
| `done`        | Every acceptance criterion was checked                                    | Whoever finishes the work        |
| `dropped`     | Will not be done, or was replaced. The document says why                  | Operator, or agent on their word |

A plan waiting for its prerequisites stays `approved`. There is no separate
blocked status: it follows from `requires` and `decisions`.

## Sections

```markdown
# <Title>

## Goal

What will be true when this is done, and why it matters.

## Current state

What happens today, with file paths. Say what was checked by running it.

## Scope

What is included, and what is deliberately left out.

## Steps

- [ ] Steps in order, each small enough for one pull request.

## Acceptance

- [ ] Checks that show the goal was reached.

## Open questions

Whatever must be answered before approval. Remove the section when empty.

## Progress

- 2026-12-22: Dated notes, with links to issues and pull requests.
```

An umbrella plan lists stages in place of steps. Each stage gets its own plan
before its work starts.

## Model section

A plan that describes dispatcher behavior adds `## Model` after its design,
as [Plans are the specification](../decisions/20261224-plans-are-the-specification-for-quint.md)
requires. The shared terms, failure model (`FM`), atomicity assumptions
(`AS`), and fairness (`F`) are in
[Formal model](20261224-formal-model.md#design); a Model section only
refers to them.

```markdown
## Model

Quint module: `spec/quint/<name>.qnt`. Prefix: `XX`.

### State

| Variable | Meaning | Owner |

### Actions

- `name(args)`: who does it, the guard, and the effect.

### Environment

Which of FM1 to FM7 and AS1 to AS6 apply, and anything this plan adds.

### Invariants

- **XX-I1 `quintName`.** The property in one or two sentences.

### Liveness

- **XX-L1 `quintName`** (F1, F2). The property.

### Witnesses

- **XX-W1 `quintName`.** A good state the model must reach.

### Scenarios

| ID | Acceptance item | Checked by |

### Not modeled

What the acceptance list checks only by integration tests.
```

Owner is one of GitHub, instance durable, instance volatile, machine file,
or session. A guard names only state the actor can read. IDs never change
meaning; a removed property keeps its ID unused.

## List all plans

```bash
grep -E '^(title|summary|status):' docs/plans/2*.md
```

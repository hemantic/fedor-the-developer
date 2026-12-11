# Cleanup plan file (review-changes overflow)

Read this only when `/review-changes` has more than 16 findings and the
parent is about to write files under `docs/plans/cleanup/`.

Folder rules (`docs/plans/cleanup/README.md`): one file = one standalone
plan; delete the file after it ships; do not index new files in the
README; skip anything listed in `retracted.md`.

## Filename

`{prefix}-{nn}-{kebab-slug}.md`

| Track         | Prefix     |
| ------------- | ---------- |
| Backend       | `backend`  |
| Frontend      | `frontend` |
| ACL           | `acl`      |
| Tests         | `tests`    |
| Duplication   | `dup`      |
| Database      | `db`       |
| Documentation | `docs`     |

`nn` is two digits, unique per prefix. Start after the highest number
already present for that prefix. Never overwrite an existing file.

## File body

Keep it executable for a later subagent that does not have the review
chat. Expand the one-line finding with enough code context to act.

```markdown
# <Short title>

## Status

Ready to start. From `/review-changes` on <YYYY-MM-DD>, `SCOPE=<scope>`.
Severity: <Critical|High|Medium|Low>. Track: <Track>.

## Context

<What is wrong, where (`path:line`), why it matters.>

## Ownership (exclusive)

| Path           | Notes             |
| -------------- | ----------------- |
| `path/to/file` | what changes here |

**Avoid:** <paths or behaviors this plan must not touch>.

## Work

### Step 1 — <name>

<Concrete work. Do not annotate the step with a skill name.>

## Verification

- <Done-when criterion>
- Parent runs `ci-gate` after the wave (not per subagent; no local `make test`). When the wave changes UI, the parent runs the browser check in root `AGENTS.md` before that gate.

## Out of scope

- <What this file does not own>
```

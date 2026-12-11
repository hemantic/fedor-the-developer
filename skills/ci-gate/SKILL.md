---
name: ci-gate
description: >-
  Runs the Zetique CRM quality gate on GitHub Actions (Quality workflow
  conclusion) instead of a local full suite. Formats, commits on the feature
  branch, pushes, opens a PR if needed, waits for green CI, and fixes from CI
  logs. Use before presenting verified work, inside merge-worktree / land,
  after review-changes waves, after update-libraries batches, or whenever the
  agent must prove the branch is green without make test / make check locally.
---

# CI Gate

The authoritative quality gate is GitHub Actions workflow **Quality**
succeeding for the current `HEAD` SHA (workflow run conclusion). There is
**no** aggregate `check` job and no `Quality / check` status context. See
`docs/architecture/ci.md` in the target checkout.

Quality is four parallel leaf jobs plus a cheap `detect` job:

- `detect` — Markdown-only skip for heavy test jobs
- `static` — preflight, secrets, docs/release-notes, lint, jscpd (diff), audit
- `analyse-php` — Larastan
- `tests-php` — Pest under PCOV + soft coverage gate
- `js` — build, Vitest coverage, `test-dispatch-js`, soft coverage gate

A failed leaf fails the workflow run. Other leaves keep running. Read the
failed job log (or `static`'s summary). A run conclusion of `cancelled` means
a newer push or a manual stop, not a failed step.

Coverage on pull requests fails only when scoped source changed and the drop
is larger than 0.1 percentage points versus the newest baseline artifact on
the base branch.

Do **not** present an iteration as verified until **Quality** is green for
the current `HEAD` SHA.

## Dispatch slots vs chat handoff

In a **dispatch SDK slot**, prefer writing `.dispatch/outcome.json` and
letting the dispatcher publish (format / prepush / push / PR / await CI). Do
not poll CI yourself every turn.

In **chat handoff** or any non-dispatch presentation of verified work, follow
this skill end-to-end.

## When to run

- Before presenting completed work, after the `review-changes` self-review
  and its fixes (see `AGENTS.md` → Feature Completion)
- When `/merge-worktree` needs a green SHA before enqueueing land
- After each `review-changes` wave of fixes
- After each mutating `update-libraries` batch

One active gate per worktree at a time. Do not start a second wait loop while
another is in progress for the same branch.

## Local allowlist / denylist

**Allowed locally**

- `make format` — machine-side only when not using git commit (Rector is not
  in CI). Prefer `.githooks/pre-commit` (Pint/Prettier on staged files). In a
  dispatch slot, do not run formatters; the dispatcher publish path formats.
- `make prepush` / `bash scripts/prepush.sh` — cheap format-sensitive checks
  before push (also wired via `.githooks/pre-push`)
- `make lint-release-notes` — validate the fragment before pushing
- Single-test debug: `./vendor/bin/pest --filter=...` or one Vitest file
- `make test-profile-php` / timing runs only when following `test-optimizer`
- `make typecheck-js` / `make test-dispatch-js` — offline, seconds; required
  when changing `scripts/dispatch`
- `make dev` in the worktree and a browser check of the changed flow —
  required before the finishing push when the change touches UI

**Forbidden locally as a gate or “just to double-check”**

`make test`, `make test-php`, `make test-js`, `make test-slow`,
`make test-slow-php`, `make lint`, `make lint-php`, `make lint-js`,
`make lint-docs`, `make analyse`, `make analyse-php`, `make build`,
`make build-js`, `make check`, `make check-code`, `make audit`,
`make audit-php`, `make audit-js`, `make secrets`, `make preflight`,
`make coverage`, `make coverage-php`, `make coverage-js`

Fix red CI from failed-job logs. Do not re-run the full suite on the laptop.

## Cross-chat resume

State lives on the branch and PR, not in chat history. At the start of a gate
(or when continuing work in a worktree):

```bash
git status --porcelain
git rev-parse HEAD
gh pr view --json number,url,state,statusCheckRollup,headRefOid 2>/dev/null || true
```

- Dirty tree or `HEAD` without a successful Quality run → run the full
  procedure below.
- Clean tree, open PR, and Quality already `success` on this SHA → gate is
  done; do not push an empty commit.

## UI check before the finishing push

When this gate hands UI work to review, follow **Browser check before
review** in [AGENTS.md](../../../AGENTS.md) first.

## Procedure

Run from the feature worktree (`.git` is a file). Never commit on `main`.

### 1. Format

Prefer committing so `.githooks/pre-commit` runs Pint/Prettier on staged
files. Use `make format` only when you need a full-tree pass including
Rector (chat handoff / non-dispatch). Skip with `FORMAT=0` on the commit
when format already ran. In a dispatch SDK slot, skip formatters entirely.

### 2. Commit (when there are changes)

When the branch changes shipping code, add a release-note fragment under
`docs/release-notes/notes/`. Format:
[docs/release-notes/README.md](../../../docs/release-notes/README.md).

When `.dispatch/slot.json` exists, every commit subject must start with
`#<issue> `. Include `Fixes #<issue>` in the PR body.

### 3. Prepush (recommended before push)

```bash
make prepush
# or: bash scripts/prepush.sh
```

### 4. Push

```bash
git push -u origin HEAD
```

### 5. Ensure a pull request

```bash
gh pr view --json number,url,state 2>/dev/null || \
  gh pr create --base main --head "$(git rev-parse --abbrev-ref HEAD)" \
    --title "$(git log -1 --format=%s)" \
    --body "$(cat <<'EOF'
## Summary
Agent-driven worktree branch. Quality gate runs on this PR.

Fixes #<issue>   # when .dispatch/slot.json is present; substitute the number

## Test plan
- [x] Quality workflow green on HEAD
EOF
)"
```

### 6. Wait for Quality on this SHA

```bash
SHA=$(git rev-parse HEAD)
# Prefer: gh pr checks --watch
# Or:     gh run list --branch "$(git rev-parse --abbrev-ref HEAD)" --workflow Quality --limit 5
#         then gh run watch <run-id>
```

Requirements:

- Match the run to **this** `HEAD` SHA.
- Wait for workflow name `Quality` **conclusion** `success`. Do not look for
  a job named `check`.
- Concurrency cancels superseded runs; wait for the run that matches `HEAD`.

### 7. On failure — fix from CI logs

```bash
gh run view <run-id> --log-failed
```

1. Open the failed leaf (`static`, `analyse-php`, `tests-php`, or `js`).
2. Soft coverage: log line `line coverage dropped`.
3. Fix (or a single local pest/vitest filter). Do not run a forbidden full
   local gate.
4. Return to format → commit → prepush → push → wait.

### 8. On success

Present results only after Quality is green for current `HEAD`.

## merge-worktree / land integration

After integrating the target branch and getting Quality green, **enqueue
land** when `.dispatch/slot.json` exists:

```bash
ROOT="$(git rev-parse --path-format=absolute --git-common-dir | xargs dirname)"
node "$ROOT/packages/dispatch/cli.js" land
```

Do not `gh pr merge` from the agent in a dispatch slot. Outside dispatch,
`gh pr merge --merge --delete-branch` is still allowed after green Quality.
Never pass `--admin`.

## Failure handling

Stop and report when `gh` is unauthenticated, push is rejected
inappropriately, the same CI failure repeats after a good-faith fix, or merge
/ land is blocked for a non-check reason.

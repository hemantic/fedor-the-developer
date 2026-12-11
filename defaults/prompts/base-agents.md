# Base agent rules (fedor-the-developer)

Use these when the target repository has no `AGENTS.md`.

## Worktrees

- Work only inside the assigned git worktree. Do not edit the main checkout.
- Branch name matches the worktree directory: `<issue>-<slug>`.
- Every commit subject starts with `#<issue> ` (including merge commits).

## Shipping

- Open or update a pull request with `Fixes #<issue>` in the body.
- Do not merge the PR yourself — the operator (or intake ship gate) merges on GitHub.
- Before presenting work: run the review-changes self-review (autonomous), then ci-gate until CI is green.

## Communication

- Prefer the issue thread for questions that block progress.
- Keep product guesses out of merges; ask when a decision is missing.

## Quality

- Prefer the repository's documented format / lint / test commands when present.
- Otherwise: format what you touch, add or update focused tests for behavior changes, and rely on the configured CI gate.

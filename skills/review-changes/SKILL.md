---
name: review-changes
description: Reviews local code changes across seven parallel tracks (backend architecture, frontend architecture, ACL, tests, duplication, database, documentation), ranks every finding by severity, and always keeps the full set. With 16 or fewer findings, returns an independent fix plan; with more, lists them in chat and plans writing them to docs/plans/cleanup plus parallel subagent streams. Autonomous mode (section 5) is the agent's self-review before presenting results — it triages and fixes without a plan. Use when the user runs /review-changes, asks to review changes, review a diff, code review uncommitted work, or check differences against main.
disable-model-invocation: true
---

# Review Changes

Two modes share sections 1–3:

- **Interactive** (`/review-changes`, or the user asks for a review):
  report and plan (section 4). Do **not** fix code unless the user
  explicitly asks after the report.
- **Autonomous** (root `AGENTS.md` → Feature Completion, before presenting
  results): report, triage, and fix in the same turn (section 5). Section 4
  does not apply.

Report language matches the user's language.

## 1. Resolve scope

Run from the repo root (do not re-implement this logic yourself).

**No named target** (auto):

```bash
bash .agents/skills/review-changes/scripts/resolve-scope.sh
```

**User named a target** — pass it through so the script skips uncommitted / vs-main:

```bash
# Last git tag → HEAD (e.g. v1.12.6...HEAD)
bash .agents/skills/review-changes/scripts/resolve-scope.sh tag-to-head

# Explicit commit/tag range (A alone means A...HEAD)
bash .agents/skills/review-changes/scripts/resolve-scope.sh range v1.12.6...HEAD
bash .agents/skills/review-changes/scripts/resolve-scope.sh range abc123

# Specific paths only
bash .agents/skills/review-changes/scripts/resolve-scope.sh files app/Models/User.php resources/js/

# Named branch/ref (merge-base with HEAD, tip = branch if not ancestor of HEAD)
bash .agents/skills/review-changes/scripts/resolve-scope.sh branch feature/foo
```

Bare range/ref shorthand is also accepted: `resolve-scope.sh v1.12.6...HEAD`.

Autonomous mode always uses `resolve-scope.sh self-review` (section 5.1).

Precedence (script enforces):

1. User named a target (tag-to-head, range, files, branch) → use only that.
2. Else uncommitted changes (staged + unstaged + untracked, excluding noise like `.env`) → review only those.
3. Else diff vs `origin/main` (fallback `main`) from merge-base → review that.
4. Else stop and ask what to review. Do not guess.

Never mix uncommitted and branch-diff in one pass.

Capture from the script: `SCOPE`, `DIFF_CMD`, and the file list. Pass them into every subagent prompt.

## 2. Launch seven parallel track subagents (mandatory)

This is a hard rule, not a preference.

- The parent **must not** review tracks itself and **must not** run tracks sequentially.
- After scope resolves, in **one** turn launch **exactly seven** `Task` calls (parallel tool calls).
- Use `subagent_type: generalPurpose`.
- Use `model: inherit` unless the user named a different model in this `/review-changes` invocation. Autonomous mode picks the model by section 5.2. Do not invent a model slug.
- Set `run_in_background: true` when the session is in Multitask Mode.
- Wait for all seven, then merge.

Forbidden:

- One subagent for all tracks
- Merging backend + frontend architecture into one agent
- Skipping a "empty" track (always launch; empty result is `NO FINDINGS`)
- Parent reading a track's guide or skill instead of the subagent

### Subagent prompt (each track)

Include:

- Absolute repo path, `SCOPE`, file list, exact how to obtain the diff (`DIFF_CMD` / untracked contents)
- Track number and name; **read the named guide or skill first**, then inspect the diff
- Return **only** this track's findings as lines: `Severity | Track | Location | Finding`
- If none: exactly `NO FINDINGS`
- Do not fix code; do not comment on other tracks

Severity values: `Critical` | `High` | `Medium` | `Low`.  
Track label: use the short names below (`Backend`, `Frontend`, `ACL`, `Tests`, `Duplication`, `Database`, `Documentation`).  
Location: `path:line` when possible.

### Tracks

**1. Backend** — read `app/AGENTS.md` and the backend sections of the root `AGENTS.md`; if MCP files in diff, also `mcp-development`.

Focus: `app/`, `routes/`, `database/` (not Vue). Service layer, thin controllers, policies, events, `Builder::when()`, console-command layout. No inline request/response shapes: Form Request for validation (`$request->validate([...])` in a controller = finding); JsonResource for API responses (not ad-hoc `response()->json([...])` / hand-built response arrays). Inertia page props are out of scope for that rule. Leave pure N+1 / index issues to track 6.

**2. Frontend** — read `resources/AGENTS.md`; if portal files in diff, also `resources/js/portal/AGENTS.md` + `docs/architecture/client-portal.md`.

Focus: `resources/js/`, `resources/css/`, dashboard/portal Blade — not PHP services. Composition API, reuse-first components/composables, `@lucide/vue`, calendar dates via `formatDateDisplay` / `formatPlainDate`. `dashboardApiFetch` / `dashboardApiJson` / `swrJson`; no raw `'X-CSRF-TOKEN'` or `body: JSON.stringify` outside the wrapper.

**3. ACL** — skill: `acl-permissions`.

`$user->can()` via Policy; ban `hasRole` / `isAdministrator` / `role:admin`. Company scope via `view_all_companies` / `CompanyAccessService`. Missing `authorize()`, data leaks outside scope, UI without `useCan()`, dashboard / public API / MCP divergence.

**4. Tests** — read `tests/AGENTS.md`.

New behavior covered; role/scope/area matrix where authorization changed; prefer `assertSuccessful` / `assertForbidden`; no `$this->seed()` in `beforeEach`.

**5. Duplication** — no dedicated skill; search the codebase for existing solutions.

Second way to solve an already-solved problem (components, composables, services, scopes). Logic that should be extracted. Novel approach where an established pattern already exists.

**6. Database** — read `app/AGENTS.md` (query/schema parts).

N+1 / missing eager loads in resources and loops; indexes and FKs on new columns/filters/joins; load-all-then-filter-in-PHP; missing pagination; per-row `loadMissing` in Resources.

**7. Documentation** — no dedicated skill; follow Documentation rules in `AGENTS.md`.

Compare the diff to **existing** docs under `docs/architecture/`, `docs/product/`, and touched `AGENTS.md` / skills / README. Glob/Read only docs that cover the changed area.

- Existing doc describes behavior the diff changed, but doc was not updated → finding
- Diff updates docs that disagree with code → finding
- Significant change to an already-documented area with no doc touch → finding
- New summary / "what we did" doc without product or architecture need → finding (`No dead reports` / `No Summary Docs`)
- ACL/architecture doc edits: run the grep invariant from `docs/architecture/acl.md` (Migration)
- Do **not** recommend creating new markdown just to document the PR
- Do **not** flag files under `docs/plans/cleanup/` as dead reports — they are executable cleanup plans, not summaries

## 3. Merge and rank

Parent only:

1. Collect all findings; drop exact duplicates.
2. Drop findings that match a retracted claim in `docs/plans/cleanup/retracted.md`.
3. Rank by severity (Critical → Low), then by track order when tied.
4. **Always** print the full ranked list in chat as a table. Never keep findings only in leftover prose that the plan omits.

Do not re-review tracks unless two subagents clearly contradict each other on the same location.

## 4. Keep every finding, then plan (interactive mode)

Always produce a plan — do **not** ask whether to create one. Clarifying questions about the changes themselves are fine.

Count = unique ranked findings after step 3. Never drop a finding to fit a size cap.

- **0 findings:** report that and stop. No plan.
- **1–16 findings:** fix plan (4a).
- **17+ findings:** list in chat (already required) and plan persist + parallel streams (4b). Sixteen is the Cursor parallel-subagent cap.

Do not implement during the review. Wait for the user to accept the plan (or ask) before executing.

Plan mechanics: use `CreatePlan` when available; otherwise markdown plan in chat.

### 4a. Count ≤ 16 — fix plan

The plan items **are** the findings (all of them).

Each item must be independently implementable (different files/hunks; no "do A then B"). Dependent findings: fold into one item — do **not** omit the weaker one.

Each plan item must include:

- What is wrong and why it matters
- Files
- Done-when criterion

The plan body contains only those fix items — no leftover appendix. The chat table from step 3 is the full inventory.

### 4b. Count > 16 — persist, then parallel streams

The plan is **not** a subset of fixes. It has exactly two steps (no leftover block):

1. Write **every** finding as its own file under `docs/plans/cleanup/`. Read [references/cleanup-plan.md](references/cleanup-plan.md) first and follow that template. Do not add an index of the new files to `docs/plans/cleanup/README.md`.
2. Execute those files in several streams: waves of **at most 16** `Task` subagents (`subagent_type: generalPurpose`, `model: inherit` unless the user named another listed model), one plan file per subagent. Same wave: exclusive path ownership; dependent files in a later wave. Each subagent implements its file and deletes the plan file on success (folder rule) — subagents do **not** run the test suite. After each wave, the parent runs the `ci-gate` skill once (format → commit → push → wait for **Quality / check**). When that wave changes UI, run the browser check in root `AGENTS.md` before the gate: a green push moves a dispatch issue to `3. review`. Do **not** run local `make test` / `make check`.

## 5. Autonomous mode (self-review before presenting results)

Root `AGENTS.md` → Feature Completion runs this after implementation and
before the browser check and `ci-gate`. No user approval: triage every
finding and fix in the same turn.

### 5.1 Scope

1. Commit all intended work on the feature branch (no push yet), following
   the `ci-gate` commit rules. The scope reads commits only.
2. Run `bash .agents/skills/review-changes/scripts/resolve-scope.sh self-review`.
   It reviews the commits since the last self-review in this worktree, or the
   whole branch against `origin/main` on the first run. Commits merged in
   from `main` stay out of the delta.
3. `SCOPE=empty` (nothing new, or a Markdown-only change) → skip the
   review and fixes, go to 5.5.

### Dispatch Codex CLI review (exception)

When the dispatch dispatcher starts a detached `codex exec` for
post–green-gate self-review (`buildReviewPrompt` in `packages/dispatch/lib/agent.js`),
section 2 does **not** apply. Cover every track in that **one** Codex session.
Do not call `spawn_agent` or start child Codex threads.

### 5.2 Reviewer model

All seven track subagents run on one model from a different family than
every model that worked on the task. This replaces the `model: inherit`
default in section 2.

- Family is the model line, without version or effort suffix: Claude, GPT
  (including Codex), Gemini, Grok, Composer, and so on.
- Author families: your own model, plus, in a dispatch slot, the SDK model
  (`DISPATCH_MODEL` in the main checkout `.env`, default `composer-2.5`).
- A dispatch prompt names the reviewer model: use exactly that slug.
  Otherwise pick the newest flagship of another family from the models the
  `Task` tool lists.
- When no other family is available, run with `inherit` and put
  `Same-family review: <reason>` above the findings table. Never fall back
  silently.

### 5.3 Triage

Run sections 2 and 3 with that model, then give every finding exactly one
decision:

| Decision           | When                                                                                                                                                                 |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Fix**            | Always for Critical and High. For Medium and Low when the change caused it — lines it added or modified, or a doc or caller it made stale — and the fix stays local. |
| **False positive** | The finding is wrong. Cite the code (`path:line`) that proves it.                                                                                                    |
| **Deferred**       | Medium or Low that predates this change, or a fix that needs a refactor or new tooling beyond the task.                                                              |
| **Needs decision** | Only a product or operator decision can settle it.                                                                                                                   |

Critical and High are never Deferred: Fix, False positive with evidence, or
Needs decision.

### 5.4 Fix

- Apply every Fix item yourself. No plan, no `docs/plans/cleanup/` files,
  whatever the count. Independent fixes may fan out to `Task` subagents with
  exclusive file ownership.
- One review pass per iteration. Do not review your own fixes again;
  CI and the browser check come next.
- Commit the fixes.
- **Needs decision:** in a dispatch slot (`.dispatch/slot.json`), post one
  needs-input issue comment and stop. In chat, put the question in the final
  message and finish the rest.

### 5.5 Marker and report

Record the reviewed tip (including after a skip) so the next iteration
reviews only what came after it:

```bash
git rev-parse HEAD > "$(git rev-parse --git-path review-changes-last)"
```

Then continue with Feature Completion. Present the section 3 table with
two more columns, `Decision | Reason`, in the final message.

When a review actually ran (including zero findings) and this worktree is a
dispatch slot (`.dispatch/slot.json`), post that same table as its own
GitHub **issue** comment. Read `issue` from the slot file. Post it after
the 5.4 fixes are committed, and before a needs-input stop. It is a
separate comment: not on the pull request, and not inside the worktree
howto or the plan. A skipped review (`SCOPE=empty`) does not get one.

The comment is the reviewer model and the findings table. No fix plan, no
remediation steps, no follow-up list. `<slug>` is the section 5.2 model
that ran the seven tracks (the dispatch prompt names it). When that section
fell back to the same family, put `Same-family review: <reason>` between
the model line and the table. Zero findings: the model line, then
`No findings.` — no table.

```markdown
<!-- dispatch-agent -->

## Review

Reviewed by `<slug>`.

| Severity | Track   | Location       | Finding | Decision | Reason |
| -------- | ------- | -------------- | ------- | -------- | ------ |
| High     | Backend | app/Foo.php:12 | …       | Fix      | …      |
```

```bash
gh issue comment <n> --body-file - <<'EOF'
<!-- dispatch-agent -->
## Review

Reviewed by `claude-opus-5-5`.

No findings.
EOF
```

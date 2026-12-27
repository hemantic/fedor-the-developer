---
title: Review and landing
summary: Make the path from a finished pull request to the base branch configurable, safe, and free of dead ends, with the merge queue as the default.
status: done
updated: 2026-12-27
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
  - 20261223-safety-and-work-retention.md
  - 20261223-no-dead-ends.md
decisions:
  - 20261223-review-and-landing.md
  - 20261223-commands-need-repository-access.md
  - 20261223-draft-publication-and-work-retention.md
  - 20261223-minimal-first-start-without-labels-or-ci.md
  - 20261223-landing-needs-ci-and-release-belongs-to-ci.md
  - 20261223-tools-and-deployment-belong-to-the-repository.md
  - 20261223-native-merge-queue-out-of-scope.md
  - 20261223-ci-failures-need-evidence.md
  - 20261223-sdlc-changes-at-phase-boundaries.md
  - 20261224-sdlc-overrides-github-repository-settings.md
  - 20261224-repository-rules-read-when-configuring.md
  - 20261224-call-a-person-with-label-and-comment.md
  - 20261224-land-accepts-ticket-or-pull-request.md
---

# Review and landing

## Goal

A finished pull request reaches the base branch the way its repository wants. The
merge queue can be trusted as the default: it never gets stuck silently, never lands
something that was not checked, and works alongside people who merge by hand.

## Current state

From the comparison on 2026-12-22 and the code read on 2026-12-23. Items marked (run)
were confirmed by calling the functions.

Queue:

- It merges the requested branches into `merge-queue`, waits for CI on the result, and
  pushes that exact commit to `main`. If `main` moved meanwhile, the push is refused
  and the batch is built again. This part is sound.
- It takes whatever is on the branch when the batch is built, not the commit that
  passed CI and review.
- Any outside change to `main` pauses claiming. The pause does not end if there is no
  `Quality` run (run). It is not needed for safety, because the batch is rebuilt.
- After a single pull request fails in the queue, its slot stays in `review` with no
  action (run), and the request to land is lost.
- If the supervisor cannot repair a batch, the batch stays active and blocks the queue.
- Waiting for CI on `merge-queue` has no limit.
- A pull request still open right after the push is closed, although GitHub may be
  about to mark it as merged.
- A release is requested after landing, with no way to turn it off.

Review:

- The prompt asks the reviewer to fix findings and commit them. Those commits are
  never published (run).
- The review counts as done when it starts. Its result does not affect landing.
- It needs a review script in the target repository, and is skipped without one.

Around both:

- Required approvals, requested changes, CODEOWNERS, and drafts are not read (run).
- The `ship:auto` label lands work automatically without a repository setting.

## Scope

Included: review, commands to land, automatic landing, the queue, merging through
GitHub, removing the release request, and reacting to merges by people.

Left out: checking who may give commands (stage 1), running the reviewer through a
harness adapter ([CLI harness adapters](20261223-cli-harness-adapters.md)), several
instances landing in one repository (stage 3), GitHub's native merge queue,
and deployment, which
[belongs to the repository](../decisions/20261223-tools-and-deployment-belong-to-the-repository.md).

## Design

### Settings

In `.fedor/process.json`:

```json
{
  "review": { "enabled": false },
  "landing": { "method": "queue", "mode": "command" }
}
```

The snippet above is the default. Turning review on sets `review.enabled` to
`true`.

- `landing.method`: `queue` (the dispatcher's own queue, default) or
  `pull-request` (an ordinary GitHub PR merge with an allowed style).
- `landing.mode`: `command` (default) or `auto`. In `auto`, the existing ship gate
  limits what may land without a person.
- For `auto`, `process.json` must name three path lists: paths that must not
  land without a person, paths that count as tests, and dependency files. An
  empty list does not mean that everything may land. Missing lists are a
  settings error.
- `review.enabled`: default `false`. When on, the dispatcher runs a separate
  review, and landing waits for it. When off, `SDLC.md` may still tell the
  agent to review its own work.

A person asks to land with `fedor land <issue>`, the comment `/land` on the
issue or pull request, or the `land` label. All three need write access and
stay in force until the task lands or a person withdraws them. A person with
write access withdraws the request by removing the `land` label or with
`fedor land <issue> --cancel`. After merge, the `land` label is removed.

Both landing methods need CI. With CI off, the dispatcher lands nothing, and a person
merges by hand. `auto` with CI off is reported as a settings error.

Landing uses the effective base branch rules that stage 0 reads from GitHub
and `SDLC.md` while the configuration is prepared
([Base branch rules](20261222-settings-layers-and-setup.md#base-branch-rules)).
It does not read them again before each landing:

- `requiredChecks`, `requiredApprovals`, `codeOwnerReview`: wait until they
  are met for the exact head.
- `pushRestricted`: the queue does not push the base branch; setup offers
  the `pull-request` method.
- `linearHistory` and `mergeMethods`: choose the merge method.
- `pushEnvironment`: set exactly these variables when pushing the base
  branch or `merge-queue`, and nothing else. This replaces the hardcoded
  `ALLOW_MAIN_PUSH` in landing and queue-failure handling.

When GitHub refuses a write because of a rule the saved result did not
have, or one that `SDLC.md` allowed, the task gets `needs-input` and a
comment that names the rule, as
[Call a person](../decisions/20261224-call-a-person-with-label-and-comment.md)
requires, and the operator is told to run `fedor tune check`.

If the target branch requires GitHub's native merge queue, or that rule is
unknown, setup reports that dispatcher landing is unsupported, and both
methods refuse it. This one rule is rechecked before the write, including
when a repository changes it after setup, as the
[native queue decision](../decisions/20261223-native-merge-queue-out-of-scope.md)
requires: one request to `rules/branches/{base}`.
Do not silently enqueue through the native queue or bypass the rule. People
can still merge on GitHub through the repository's own path.

Time limits, the number of review rounds, and the reviewer's model belong to the
instance.

### Path of a task

1. The dispatcher can publish a draft before the agent finishes. An explicit
   successful outcome and successful publication checks mark the revision as
   finished by the agent, not as landable.
2. CI runs on that revision, if it is on.
3. The separate review runs on that revision, if it is on. The reviewer can read
   but not write. It returns a list of findings, each marked as blocking or not,
   and the dispatcher posts them on the pull request.
4. Blocking findings go to the agent that did the task. Its fixes go back to step 1.
   When the rounds are used up, the operator decides.
5. Promote a dispatcher-managed draft only with evidence for the current
   revision: finished outcome, enabled CI green, and enabled separate review
   clear. Request any remaining GitHub approvals after promotion.
6. The task waits for the command, or continues by itself in `auto` mode.
   Recheck that the pull request is not a draft, the head still matches,
   and GitHub's requirements are met, including approvals and requested changes.
   Explain what is missing and wait if any check fails. Remarks from a person
   with write access continue the same attempt, as
   [Safety and work retention](20261223-safety-and-work-retention.md) requires.
   Requested changes hold the merge until the work is fixed.
7. The task lands by the chosen method. What happens next, such as a release, is up to
   the repository's CI.

The checks used for promotion must be able to run on drafts. Setup checks
this for the configured CI gate and reports a workflow that skips drafts;
the dispatcher does not promote an unverified draft just to trigger CI.
An unfinished revision must be published as a draft even when there is already
a `/land` request. Neither that request nor `landing.mode: auto` overrides
draft status or a failed check.

With CI off, the path ends after the review: the dispatcher reports that the pull
request is ready to be merged by hand, and completes the task once it is merged. A
`/land` comment gets an answer that explains this.

A command to land stays in force until the task lands or a person withdraws it. New
commits pass CI and review again, but do not need a second command. Landing always
takes the exact commit that passed.

Each phase uses its saved SDLC version. On entry to a new phase, use the
active version and revalidate evidence for the same head against its
requirements. For example, a review completed under the previous policy may
need another check before entering landing. Do not silently retarget an
existing PR to a new base or carry an incompatible queue item forward.

### Ordinary PR merge

Use an ordinary merge operation that cannot fall back to enqueueing or
enabling GitHub auto-merge. Pass the approved PR head as an expected
revision and let GitHub enforce its live branch rules. An expected head
does not check the base. Where the selected gate requires validation
against the current base, only land if that property can be enforced at
merge time; otherwise leave the PR open with the reason. Use the
dispatcher's own queue or the repository's manual path when ordinary merge
cannot enforce the configured gate.

An accepted request is not enough to mark the task done. If a merge result
is missing or uncertain, read GitHub's PR and base state before retrying,
closing the issue, or removing its worktree.

### Queue

- **Record what was tested.** Store the base SHA, member head SHAs, candidate
  SHA, policy versions, and exact CI evidence. If the base or members change
  or a new phase requires a different gate, rebuild or revalidate before landing.
- **Failure of one task.** Return the task to its agent with precise evidence
  only if the failure is isolated to that task. Confirmed infrastructure and
  base failures use the [shared CI diagnosis](20261223-no-dead-ends.md#ci).
  Conflicts go to the owners of the conflicting changes. Attempts are limited.
- **Failure of a batch.** Compare against the tested base and split the batch
  into candidates built on that same base. A check failing in every subset
  is not evidence that the base is broken. If the full batch fails and
  individual candidates pass, record a possible interaction and narrow the
  combination within the retry budget. Do not return or blame every task.
  Leave an unresolved combination out of landing with an explanation, while
  independently passing candidates can continue if they pass on the current
  base. Never push a failing candidate.
- **A batch that cannot be repaired.** It is dissolved, the tasks return to the queue
  or to the operator, and the operator is told. The queue continues.
- **No CI on `merge-queue`.** After a time limit the batch is dissolved, and the
  operator is told what to check.
- **After a stop.** When a person has to look, because a push was refused, CI
  does not run on `merge-queue`, or attempts are used up, the request stays
  recorded, but the task does not enter landing again by itself. `/land`,
  `/retry`, or a new run of the agent lets it go on. A merge that only waits for
  a condition, such as an approval, goes on without a command.
- **After landing.** The dispatcher waits for GitHub to mark the pull request as
  merged. If the result is uncertain, reconcile the candidate and the PR
  state. Any fallback close requires proof that this attempt landed; a
  timeout on its own does not complete the task.
- **Repository rules that forbid a direct push.** Setup finds this in advance and
  offers the ordinary `pull-request` method when repository rules support it.

### Changes by people

A merge or push by a person never pauses claiming. An unfinished batch is built again
on the new base. Pull requests that now conflict go to their agents. If CI on the base
branch is red, landing waits and the operator is told, while other work continues. A
task whose pull request was merged by a person is complete.

## Model

Quint module: `spec/quint/landing.qnt`. Prefix: `RL`. Bounds: three tasks,
batch size up to three, two review rounds, attempts in the queue 2.

### State

| Variable         | Meaning                                                                                     | Owner                                   |
| ---------------- | ------------------------------------------------------------------------------------------- | --------------------------------------- |
| `settings`       | `ciEnabled`, `reviewEnabled`, `method` (`queue`, `pullRequest`), `mode` (`command`, `auto`) | Instance durable, from the phase policy |
| `rules`          | `nativeQueueRequired`, `directPushAllowed`, approvals required; can change at any time      | GitHub                                  |
| `pr[t]`          | Head sha, draft, state (`open`, `closed`, `merged`), approvals met, changes requested       | GitHub                                  |
| `finished[t]`    | The sha marked finished by an explicit success and publication checks, or none              | Instance durable                        |
| `ci[sha]`        | Evidence on that sha: base sha, result                                                      | GitHub                                  |
| `review[t][sha]` | `none`, `clear`, or `blocking`; rounds used                                                 | Instance durable                        |
| `landRequest[t]` | In force or not, and the writer who gave it                                                 | GitHub                                  |
| `gateAllows[t]`  | The `auto` ship gate's answer, chosen by the environment                                    | Instance volatile                       |
| `base`           | Head of the base branch                                                                     | GitHub                                  |
| `queue`          | Entries: task, sha, policy; the batch: base, member heads, candidate, evidence, state       | Instance durable                        |
| `mergeSent[t]`   | A merge or push was sent and its answer is not known                                        | Instance durable                        |
| `done[t]`        | The task is complete                                                                        | Instance durable                        |
| `landedBy`       | History: each sha on the base with who put it there                                         | Model only                              |

### Actions

- `publishDraft(t, sha)`: sets the head of a draft PR.
- `markFinished(t, sha)`: an explicit successful outcome and publication
  checks for `sha`.
- `ciReport(sha, base, result)`: the environment.
- `runReview(t, sha)`: reads only; sets `review[t][sha]`. Blocking findings
  return the task to its agent until the rounds are used up, then to the
  operator.
- `promote(t)`: the head equals `finished[t]`, CI is green on it when
  enabled, and the review is clear when enabled. Sets draft to false.
- `requestLand(u, t)`: `u` has write access; the command, the comment, and
  the label are one action. A request that names the ticket or its pull
  request is the same request for task `t`, as
  [the decision](../decisions/20261224-land-accepts-ticket-or-pull-request.md)
  says.
- `withdrawLand(u, t)`: `u` has write access; removing the `land` label and
  `fedor land <issue> --cancel` are one action.
- `personPush(t)`, `personToggleDraft(t)`, `personMerge(t)`,
  `personPushBase`, `changeRules`: the environment.
- `admit(t)`: CI on, PR not draft, head equals `finished[t]`, evidence for
  the head, review clear when on, approvals met, no requested changes, no
  native queue rule, and a land request in `command` mode or
  `gateAllows[t]` in `auto` mode.
- `buildBatch`, `batchCiReport`, `splitBatch`, `dissolveBatch`,
  `ciTimeout`: the queue. A split returns the tasks that failed alone, and
  the ones that passed alone wait in the queue again.
- `returnUnfit(t)`: a task that waits to land and no longer meets the
  admission leaves the queue and returns to its owner. The rest of its batch
  is built again.
- `refusedPush`: GitHub does not take the push of a candidate, and the base
  did not move. The operator is told, and the queue goes on.
- `pushCandidate`: rechecks admission for every member, then pushes the
  candidate to the base (AS5).
- `prMerge(t)`: rechecks admission, then merges with the expected head
  (AS4).
- `resolveUnmerged(t)`: GitHub shows that a merge with no clear answer did
  not happen, so it may be tried again.
- `observeMerged(t)`: reads GitHub and sets `done[t]` when the PR is merged
  or the candidate is on the base.

### Environment

FM1, FM2, FM3, FM4, FM6, AS4, AS5. In the composition the queue belongs to
the holder of `landing` (OC-I10).

### Invariants

- **RL-I1 `landsOnlyCheckedCommit`.** Every sha the dispatcher puts on the
  base has green evidence on that exact sha; for the queue the candidate was
  built on the base it is pushed onto.
- **RL-I2 `noDraftLands`.** No PR is admitted, or merged or pushed by the
  dispatcher, while it is draft.
- **RL-I3 `noCiNoLanding`.** With CI off, the dispatcher sends no merge and
  no push to the base.
- **RL-I4 `commandModeNeedsRequest`.** In `command` mode every dispatcher
  landing of `t` happens while a land request from a writer is in force.
- **RL-I5 `nativeQueueRefused`.** No merge or enqueue write is sent while
  the base requires the native queue at that moment.
- **RL-I6 `reviewerDoesNotWrite`.** A review never changes a head or a
  branch.
- **RL-I7 `blockingReviewBlocks`.** With review on, a head whose latest
  review is blocking does not land.
- **RL-I8 `newHeadNeedsNewEvidence`.** A landing of sha `s` uses evidence
  and review for `s` only.
- **RL-I9 `noSecondMerge`.** While `mergeSent[t]` is unknown, no second
  merge or push is sent for `t`, and its worktree and issue are not cleaned
  up.
- **RL-I10 `doneNeedsProof`.** `done[t]` only when GitHub shows the PR
  merged, by anyone, or the candidate on the base.
- **RL-I11 `failingCandidateNotPushed`.** A candidate with failing evidence
  is never pushed.
- **RL-I12 `interactionNotBlamed`.** When a full batch fails and its
  members pass alone on the same base, no member alone is returned to its
  agent, and the base is not called broken while its run is green.
- **RL-I13 `requestSurvivesFixes`.** A new commit does not end a land
  request; only landing or a withdrawal does.
- **RL-I14 `requirementsChecked`.** Nothing lands with approvals missing or
  changes requested.
- **RL-I15 `baseMoveDoesNotPauseClaiming`.** A push or merge by a person to
  the base never pauses claiming.
- **RL-I16 `policyAtEntry`.** Landing uses the policy chosen at entry to
  the landing phase, and evidence revalidated against it (SL-I6).

### Liveness

- **RL-L1 `queueNeverStuck`** (F1, F2, F4). Every admitted entry eventually
  lands, returns to its owner, or is reported to the operator, and the
  queue goes on to the next entry. While the checks of the base branch
  fail, nothing lands.
- **RL-L2 `personMergeCompletes`** (F1, F2). A PR that a person merged
  eventually makes its task done.
- **RL-L3 `uncertainMergeResolves`** (F1, F2). An unknown merge answer is
  eventually resolved by reading GitHub.

### Witnesses

- **RL-W1 `landsByQueue`.** A task lands through the queue after `/land`.
- **RL-W2 `landsByPullRequest`.** A task lands through the PR method in a
  repository that forbids direct pushes.
- **RL-W3 `rebuiltAfterPersonMerge`.** A batch is rebuilt after a person
  merges and then lands.

### Scenarios

| ID     | Acceptance item                                                                                     | Checked by     |
| ------ | --------------------------------------------------------------------------------------------------- | -------------- |
| RL-S1  | Default settings: nothing lands without a command                                                   | RL-I4          |
| RL-S2  | `fedor land`, `/land`, and the label are one request; `land` goes after merge                       | Test           |
| RL-S3  | A draft never lands, even with `/land` or `auto`; a PR switched to draft in the queue does not land | RL-I2          |
| RL-S4  | A draft runs CI and review and is promoted for the same head; approvals are checked                 | Test; RL-I14   |
| RL-S5  | A person merges during a batch; it is rebuilt, claiming goes on, all finish                         | RL-W3, RL-I15  |
| RL-S6  | A commit after the checks does not land without them                                                | RL-I8          |
| RL-S7  | The base changes during PR landing; a lost answer to a merge                                        | Test; RL-I9    |
| RL-S8  | A queue failure ends with a landing or a notice                                                     | RL-L1          |
| RL-S9  | Native queue required, also after setup: no merge or enqueue; a manual merge completes              | RL-I5, RL-L2   |
| RL-S10 | Green base and red subsets; a failing combination of passing members                                | RL-I12, RL-I11 |
| RL-S11 | A new SDLC requirement at landing entry forces revalidation                                         | RL-I16         |
| RL-S12 | No CI on `merge-queue` gives a notice and the queue goes on                                         | Test; RL-L1    |
| RL-S13 | A review leaves no commits; a blocking finding prevents landing                                     | RL-I6, RL-I7   |
| RL-S14 | Review off: no review, no wait for one                                                              | Test           |
| RL-S15 | CI off: `/land` merges nothing; a person's merge completes the task                                 | RL-I3, RL-L2   |
| RL-S16 | A PR without a required approval does not land                                                      | RL-I14         |
| RL-S17 | The PR method works where direct pushes are forbidden                                               | RL-W2          |

### Not modeled

The release workflow template and its schedule, setup warnings, the
contents of the three path lists (`gateAllows` stands for the ship gate),
and which GitHub requirements make up "approvals met". Landing starts no
release because the model has no release action.

## Steps

- [x] Add the settings with their defaults, the three path lists for `auto`,
      and describe the path in the default `SDLC.md`.
- [x] Accept `fedor land`, `/land`, and the `land` label as the same request,
      and remove `land` after merge.
- [x] Stop pausing claiming after an outside change to the base branch.
- [x] Land the exact checked commit, and keep the command to land after a fix.
- [x] Promote drafts only from readiness evidence for the current head.
      Reject drafts at queue admission and again before landing by either method.
- [x] Return failed and conflicting tasks to their agents, with a limit on attempts.
- [x] Add time limits, and dissolve batches that cannot be repaired.
- [x] Land by the base branch rules saved in stage 0. Recheck only the
      native queue rule before the write, and refuse it in both methods.
      Replace `ALLOW_MAIN_PUSH` with `pushEnvironment`.
- [x] Classify a GitHub refusal caused by a branch rule, set `needs-input`,
      and comment with the rule and its source.
- [x] Record and compare batch evidence, including same-cause base failures,
      failed subsets with a green base, and failures that need a combination.
- [x] Make the reviewer read-only, with a structured result, rounds, and a notice when
      the review could not run.
- [x] Make landing wait for the review when it is on.
- [x] Add the `pull-request` method with an expected head, explicit native
      queue refusal, and recovery of an uncertain merge result.
- [x] Connect automatic landing to `landing.mode`, and move the ship gate settings
      into use.
- [x] Land nothing when CI is off, and answer `/land` with the reason.
- [ ] Add a template of a release workflow that starts on a schedule and does not overlap,
      as [the decision](../decisions/20261223-tools-and-deployment-belong-to-the-repository.md)
      describes. Offer it to connected repositories that rely on the release request.
- [ ] Remove the release request and its state from the queue. First check that each
      connected repository starts its release by itself.
- [x] Have setup warn when the base branch requires an approval that the `gh` account
      cannot give to its own pull requests.
- [x] Add the queue and rule checks to `fedor tune check`, and update the docs.

## Acceptance

- [x] With default settings and CI on, nothing lands without a command.
      `review.enabled` is off, `landing.method` is `queue`, and `landing.mode`
      is `command`.
- [x] `fedor land 12`, `/land`, and the `land` label from a person with write
      access are the same request. After merge, `land` is gone.
- [x] A draft never enters or advances through either landing method, even
      with `/land` or `auto`. A queued PR switched to draft does not land.
- [x] A draft can run enabled CI and review and be promoted for the same head.
      A repository whose workflow skips drafts gets an explanation, not an
      automatic promotion. Required approvals are still checked before landing.
- [x] A person merges a pull request while a batch is running. The batch is rebuilt,
      claiming continues, and all tasks finish.
- [x] A commit pushed after the checks does not land without passing them.
- [x] If the target base changes during ordinary PR landing and the selected
      gate requires the current base, stale validation does not permit the
      merge. Losing the response to a successful merge does not cause a
      second attempt or premature cleanup.
- [x] A failure in the queue ends with a landed task or a notice to the operator.
- [x] On a repository that requires GitHub's native queue, neither method
      writes a merge or enqueue request, including if the rule changes after
      setup. A manual GitHub merge still completes the task.
- [x] A green base with red subsets is not classified as broken base.
      A failing combination with passing singletons is reported as such,
      and the red candidate does not land.
- [x] A new SDLC requirement at the entry to landing forces revalidation
      rather than reusing incompatible checks or silently changing the base.
- [x] Stopping CI on `merge-queue` produces a notice, and the queue is not stuck.
- [x] A review leaves no commits, and a blocking finding prevents landing.
- [x] With review off, no separate review starts and landing does not wait for one.
- [x] With CI off, `/land` merges nothing and says why, and a merge by a person
      completes the task.
- [x] Landing starts no release workflow by itself.
- [ ] With the template, ten landings within an hour lead to at most one release per
      scheduled time, releases never overlap, and each takes the newest green commit.
- [x] A pull request without a required approval does not land, and says why.
- [x] The same task lands through `pull-request` in a repository that forbids direct
      pushes.
- [x] When `SDLC.md` allows a direct push that GitHub restricts, GitHub
      refuses it, and the task gets `needs-input` and a comment naming the rule.
- [x] A repository whose hook needs `ALLOW_MAIN_PUSH` lands only after
      `SDLC.md` names it, and the dispatcher code no longer contains that name.

## Progress

- 2026-12-23: Draft written after the operator settled review, landing, and commands.
- 2026-12-23: The operator answered L1 to L4, recorded in
  [landing needs CI](../decisions/20261223-landing-needs-ci-and-release-belongs-to-ci.md). No open questions remain.
- 2026-12-23: The operator approved the plan. Work has not started.
- 2026-12-23: Added the release workflow template, because the operator leaves releases to
  CI only without overlap. The plan stays approved.
- 2026-12-23: Separated draft publication, promotion, and eligibility to land.
  Draft publication and access checks come from stage 1.
- 2026-12-23: Explicitly excluded GitHub's native queue. Added evidence-based
  batch diagnosis and validation at the SDLC phase boundary.
- 2026-12-23: Defined what ordinary PR landing must enforce and how both
  landing paths recover after an uncertain GitHub result.
- 2026-12-23: User documentation names `fedor land`, `/land`, and the `land`
  label, keeps review off by default, and requires path lists for automatic
  landing. This plan now states those defaults and commands.
- 2026-12-24: Landing uses the base branch rules that stage 0 reads while
  the configuration is prepared, with `SDLC.md` winning over GitHub. Only
  the native queue rule is rechecked before a write. `pushEnvironment`
  replaces `ALLOW_MAIN_PUSH`. The plan stays approved.
- 2026-12-24: Added the Model section for the Quint model. Goal and scope
  are unchanged. The operator settled how a request is withdrawn: by
  removing the `land` label or with `fedor land <issue> --cancel`. The plan
  stays approved.
- 2026-12-26: Built the plan except the two release steps left open above. The requirements were checked on real git
  repositories with a stand-in for GitHub: every scenario RL-S1 to RL-S17 has a
  test, and one runs the built program from a ticket to a merge with
  `fedor land`. The loop reads the review texts of people too; before, only
  comments reached the agent.
  Choices made on the way:
  - `reviewRounds` is a setting of the instance, three by default. The queue
    joins up to five tasks, takes apart three failed batches in a row, starts
    lost CI again twice, and sends one task back at most three times.
  - `ship.requireShipAutoLabel` is gone. Collected issues get no `ship:auto`
    label, and `auto` needs no command. A `process.json` that still has the key
    is now a settings error. `ship.testPathPrefixes` and `ship.dependencyFiles`
    are new.
  - A pull request without a task, such as one of Dependabot, a person, or a
    fork, is refused by `fedor land` with an explanation, and `/land` on it is
    not read. Taking such pull requests belongs to
    [Choosing work](20261223-choosing-work.md).
  - The release template is written, and this program has no release request.
    Open in those two steps: offering the template to connected repositories,
    and checking how each of them starts its release.
    Defects of earlier stages that this work found and fixed: required checks of
    a ruleset were read in a wrong form, which lost every rule of that ruleset; a
    rule against force pushes counted as a ban on pushes; the rules were combined
    with the previous `process.json`, and a failed read was not repeated; a green
    run whose job was skipped counted as green.
    Not checked: the release template in a repository. The behavior of the Model section did not change: the stop after a
    refusal is a case of `dissolveBatch`, which tells the operator.
- 2026-12-26: Landed three tasks on GitHub in a private trial repository with a
  real agent and real CI. Through the queue: the first task was tested on
  `merge-queue`, and the tested commit became `main`. The second one then
  conflicted, its agent resolved the conflict, the checks ran again, and it
  landed without a new command. Both changes are on `main`. Through
  `pull-request`: one task, after the repository changed its process. The
  requests were `fedor land`, `/land` in a pull request, and the `land` label.
  GitHub showed each pull request as merged, and the labels were gone.
  Three defects showed up and are fixed: `fedor init` did not say why it could
  not use the configuration that a repository has, `3. review` stayed on a task
  during the pause before its agent got it back, and `fedor remove` left the
  worktree of the queue registered in the checkout.
  Not tried on GitHub: a batch of several tasks, a failed batch, the separate
  review, automatic landing, and a refusal by a branch rule. The repository has
  no branch rules.
- 2026-12-26: The operator closed this plan with exceptions. Left out, and
  unchecked above: offering the release template to connected repositories,
  checking how each of them starts its release, and proving the template with
  ten landings in an hour. Checked only with a stand-in for GitHub: a batch of
  several tasks, a failed batch, the separate review, automatic landing, and a
  refusal by a branch rule.
